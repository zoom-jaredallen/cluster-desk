"""Qualify a digest-pinned release with Flux source CRDs in a fresh namespace."""

import argparse
import hashlib
import http.client
import json
import re
import ssl
import subprocess
import tempfile
import uuid
from pathlib import Path

from sandbox import Sandbox

ROOT = Path(__file__).resolve().parents[2]
PUBLIC = ROOT / "internal/catalog/viewers/public.pem"
GROUP = "source.toolkit.fluxcd.io"


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def credentials(box, ns, folder, openssl):
    for name in ("server", "client"):
        cert, key = folder / (name + ".crt"), folder / (name + ".key")
        subprocess.run(
            [
                openssl,
                "req",
                "-x509",
                "-newkey",
                "ec",
                "-pkeyopt",
                "ec_paramgen_curve:P-256",
                "-nodes",
                "-days",
                "1",
                "-subj",
                "/CN=" + name,
                "-addext",
                "subjectAltName=IP:127.0.0.1",
                "-keyout",
                key,
                "-out",
                cert,
            ],
            check=True,
        )
        if name == "server":
            box.kube(
                "-n",
                ns,
                "create",
                "secret",
                "tls",
                name,
                "--cert",
                str(cert),
                "--key",
                str(key),
            )
        else:
            box.kube(
                "-n",
                ns,
                "create",
                "secret",
                "generic",
                name,
                "--from-file=tls.crt=" + str(cert),
            )
    ctx = ssl.create_default_context(cafile=str(folder / "server.crt"))
    ctx.load_cert_chain(folder / "client.crt", folder / "client.key")
    return ctx


def request(box, ctx, path, body=None, user="admin", status=200):
    conn = http.client.HTTPSConnection("127.0.0.1", box.port, context=ctx, timeout=35)
    try:
        conn.request(
            "GET" if body is None else "POST",
            "/api/v1/" + path,
            None if body is None else json.dumps(body),
            {
                "Host": "trial.invalid",
                "Content-Type": "application/json",
                "X-ClusterDesk-Request": "1",
                "X-ClusterDesk-User": user,
            },
        )
        response = conn.getresponse()
        require(
            response.status == status,
            f"{path} expected {status}, received {response.status}",
        )
        return json.loads(response.read())
    finally:
        conn.close()


def fixtures(box, ns):
    box.kube("-n", ns, "create", "configmap", "trust", "--from-file=" + str(PUBLIC))
    box.kube(
        "-n",
        ns,
        "create",
        "role",
        "read-sources",
        "--verb=list",
        "--resource=gitrepositories." + GROUP + ",ocirepositories." + GROUP,
    )
    box.kube(
        "-n",
        ns,
        "create",
        "rolebinding",
        "read-sources",
        "--role=read-sources",
        "--serviceaccount=" + ns + ":cluster-desk",
    )
    for kind, url in [
        ("GitRepository", "https://example.invalid/repo.git"),
        ("OCIRepository", "oci://example.invalid/repo"),
    ]:
        box.create(
            {
                "apiVersion": GROUP + "/v1",
                "kind": kind,
                "metadata": {"name": "retained"},
                "spec": {"suspend": True, "interval": "5m", "url": url},
            },
            ns,
        )
    box.create(
        {
            "apiVersion": "v1",
            "kind": "ConfigMap",
            "metadata": {"name": "user-data"},
            "data": {"content": uuid.uuid4().hex},
        },
        ns,
    )


def fingerprint(box, ns):
    retained = []
    for kind in ("gitrepositories." + GROUP, "ocirepositories." + GROUP, "configmap"):
        name = "user-data" if kind == "configmap" else "retained"
        obj = json.loads(box.kube("-n", ns, "get", kind, name, "-o", "json"))
        retained.append((obj["metadata"]["uid"], obj.get("spec", obj.get("data"))))
    return hashlib.sha256(json.dumps(retained, sort_keys=True).encode()).hexdigest()


def chart_values(args, ns):
    repo, digest = args.image.split("@")
    values = {
        "image": {"repository": repo, "digest": digest},
        "nodeSelector": {"kubernetes.io/arch": args.arch},
        "allowWrites": True,
        "moduleTrustConfigMap": "trust",
        "tls": {"secretName": "server"},
        "managed": {
            "enabled": True,
            "clientCertificateSecret": "client",
            "roles": {"admin": "administrator", "reader": "viewer"},
        },
        "networkPolicy": {
            "enabled": True,
            "allowedPeers": [
                {
                    "namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": ns}},
                    "podSelector": {"matchLabels": {"trial": "absent"}},
                }
            ],
        },
        "env": [{"name": "CLUSTERDESK_PUBLIC_URL", "value": "https://trial.invalid"}],
    }
    if args.tolerate:
        key, value = args.tolerate.split("=", 1)
        values["tolerations"] = [
            {"key": key, "operator": "Equal", "value": value, "effect": "NoSchedule"}
        ]
    return values


def check_rollout(box, ns, args, original):
    box.kube("-n", ns, "rollout", "status", "deployment/cluster-desk", "--timeout=180s")
    pods = json.loads(
        box.kube(
            "-n",
            ns,
            "get",
            "pod",
            "-l",
            "app.kubernetes.io/name=cluster-desk",
            "-o",
            "json",
        )
    )
    (pod,) = [p for p in pods["items"] if not p["metadata"].get("deletionTimestamp")]
    node = pod["spec"]["nodeName"]
    require(
        box.kube("get", "node", node, "-o", "jsonpath={.status.nodeInfo.architecture}")
        == args.arch,
        "wrong architecture",
    )
    require(
        pod["spec"]["containers"][0]["image"] == args.image
        and pod["status"]["containerStatuses"][0]["restartCount"] == 0,
        "image or restart mismatch",
    )
    require(
        fingerprint(box, ns) == original,
        "source identity, desired spec or independent data changed",
    )
    runtime = pod["status"]["containerStatuses"][0]["imageID"].split("@")[-1]
    require(runtime in (args.image.split("@")[1], args.platform_digest), "unexpected running image")
    require(pod["spec"]["serviceAccountName"] == "cluster-desk", "wrong service account")
    identities = []
    for kind, name in [
        ("serviceaccount", "cluster-desk"),
        ("role", "read-sources"),
        ("rolebinding", "read-sources"),
    ]:
        identities.append(box.kube("-n", ns, "get", kind, name, "-o", "jsonpath={.metadata.uid}"))
    print("Running", runtime, "with service account, role and binding", *identities, flush=True)
    return node


def check_inventory(box, ctx, ns, version, target):
    inv = request(box, ctx, "extensions")
    require(
        inv["canReview"] and (target is None or inv["revision"] == target),
        "revision mismatch",
    )
    require(
        [i["version"] for i in inv["items"] if i["verified"] and i["enabled"]]
        == ([version] if version else []),
        "loaded versions",
    )
    path = "modules/flux-sources?namespace=" + ns
    if version:
        request(box, ctx, "modules/flux-sources?namespace=default", user="reader", status=403)
        rows = request(box, ctx, path, user="reader")
        kinds = ["GitRepository"] + (["OCIRepository"] if version == "1.1.0" else [])
        require(
            not rows["warnings"]
            and sorted(i["kind"] for i in rows["items"]) == kinds
            and all(
                i["name"] == "retained" and i["namespace"] == ns and i["fields"]["Interval"] == "5m"
                for i in rows["items"]
            ),
            "projection mismatch",
        )
    else:
        request(box, ctx, path, status=404)
    return inv


def review_change(box, ctx, inv, previous, action, desired):
    review = "extensions/review"
    if previous:
        request(box, ctx, review, previous, status=409)
    if desired:
        offer = next(i for i in inv["offers"] if i["version"] == desired)
        body = {
            "action": "review",
            "revision": inv["revision"],
            "manifest": offer["manifest"],
            "signature": offer["signature"],
        }
        if action == "install":
            request(box, ctx, review, body, user="reader", status=403)
            request(
                box,
                ctx,
                review,
                dict(body, manifest=body["manifest"] + " "),
                status=422,
            )
    else:
        body = {"action": "remove", "revision": inv["revision"], "name": "flux-sources"}
    plan = request(box, ctx, review, body)
    require(plan["action"] == action, "wrong lifecycle direction")
    require(
        len(plan["added"] if action in ("install", "upgrade") else plan["removed"]) == 1,
        "wrong permission delta",
    )
    entries = request(box, ctx, "activity")["items"]
    require(
        entries[0]["extension"]["targetRevision"] == plan["revision"]
        and entries[0]["actor"] == "admin",
        "missing audit",
    )
    if desired:
        require(
            any("denies listing" in warning for warning in plan["warnings"]),
            "missing all-namespace access warning",
        )
    return body, plan


def exercise(box, args, ns, folder):
    ctx = credentials(box, ns, folder, args.openssl)
    fixtures(box, ns)
    original = fingerprint(box, ns)
    values = chart_values(args, ns)
    helm = ["helm", "--kubeconfig", str(args.kubeconfig), "-n", ns]
    first_export = None
    target = previous = None
    stages = [
        ("bootstrap", None),
        ("install", "1.0.0"),
        ("upgrade", "1.1.0"),
        ("rollback", "1.0.0"),
        ("remove", None),
    ]
    for index, (step, version) in enumerate(stages):
        if step == "rollback":
            # Revision 2 mounted the first package set. Its expected digest
            # must also match the independently reviewed rollback export.
            subprocess.run(helm + ["rollback", "cluster-desk", "2", "--wait"], check=True)
        else:
            subprocess.run(
                helm
                + [
                    "upgrade",
                    "--install",
                    "cluster-desk",
                    args.chart,
                    "--wait",
                    "--timeout",
                    "4m",
                    "-f",
                    "-",
                ],
                input=json.dumps(values),
                text=True,
                check=True,
                stdout=subprocess.DEVNULL,
            )
        node = check_rollout(box, ns, args, original)
        with box.forward():
            inv = check_inventory(box, ctx, ns, version, target)
            print(args.arch, node, step, inv["revision"], original, flush=True)
            if index + 1 == len(stages):
                return
            action, desired = stages[index + 1]
            previous, plan = review_change(box, ctx, inv, previous, action, desired)
            target = plan["revision"]
            values.update(json.loads(plan["values"]))
            export = (plan["configMap"], plan["values"], target)
            if action == "install":
                first_export = export
            if action == "rollback":
                require(
                    export == first_export, "rollback export differs from the first installed set"
                )
            if plan["configMap"] and action != "rollback":
                obj = json.loads(plan["configMap"])
                require(
                    obj["kind"] == "ConfigMap"
                    and obj["immutable"]
                    and obj["metadata"]["name"] == values["modulesConfigMap"],
                    "invalid export",
                )
                box.create(obj, ns)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--kubeconfig", required=True, type=Path)
    cli.add_argument("--arch", required=True, choices=["amd64", "arm64"])
    cli.add_argument("--image", required=True)
    cli.add_argument(
        "--platform-digest", required=True, help="Verified digest for the selected architecture"
    )
    cli.add_argument("--chart", required=True, type=Path)
    cli.add_argument("--openssl", default="openssl", help="OpenSSL 3 executable")
    cli.add_argument(
        "--tolerate",
        metavar="KEY=VALUE",
        help="One exact NoSchedule taint for the selected host pool",
    )
    args = cli.parse_args()
    if args.tolerate and not re.fullmatch(r"[^= ]+=[^= ]+", args.tolerate):
        cli.error("provide an exact key=value taint")
    if not re.fullmatch(r"[^@ ]+@sha256:[0-9a-f]{64}", args.image):
        cli.error("pin the image by digest")
    args.release = "cluster-desk"
    ns = args.app_namespace = "desk-viewers-" + uuid.uuid4().hex[:12]
    box = Sandbox(args)
    uid = box.kube("create", "namespace", ns, "-o", "jsonpath={.metadata.uid}")
    print("Created", ns, flush=True)
    try:
        with tempfile.TemporaryDirectory() as tmp:
            exercise(box, args, ns, Path(tmp))
    finally:
        box.delete_owned("/api/v1/namespaces/" + ns, uid)
        box.kube("wait", "--for=delete", "namespace/" + ns, "--timeout=180s")
        print("Removed", ns, flush=True)


if __name__ == "__main__":
    main()
