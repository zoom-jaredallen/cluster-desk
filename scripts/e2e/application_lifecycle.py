"""Disposable M7 acceptance. Only Docker, with private K3s, OCI images and TLS."""

import argparse
import hashlib
import io
import json
import secrets
import subprocess
import tarfile
import tempfile
import time
from contextlib import ExitStack
from pathlib import Path

from resilience import BUSY, Lab, docker, require, until

HOST = "127.0.0.1:5443"
REPO = "fixture/notes"
IMAGE = HOST + "/" + REPO
NGINX = "nginxinc/nginx-unprivileged:1.29-alpine"
OCI = "application/vnd.oci.image."


def encode(value):
    return json.dumps(value, separators=(",", ":")).encode()


def registry(lab, worker, namespaces=None):
    """Import two tiny versioned HTTP fixtures directly into the worker.

    Only metadata is served to the console. The registry has no layer route.
    """
    folder = Path(lab.stack.enter_context(tempfile.TemporaryDirectory()))
    profiles = folder / "profiles"
    profiles.mkdir()
    subprocess.run(
        [
            "openssl",
            "req",
            "-x509",
            "-newkey",
            "rsa:2048",
            "-nodes",
            "-days",
            "1",
            "-subj",
            "/CN=localhost",
            "-addext",
            "subjectAltName=IP:127.0.0.1",
            "-keyout",
            folder / "key.pem",
            "-out",
            profiles / "ca.pem",
        ],
        check=True,
        stderr=subprocess.DEVNULL,
    )
    (profiles / "profiles.json").write_bytes(
        encode(
            [
                {
                    "id": "fixture",
                    "host": HOST,
                    "caFile": "ca.pem",
                    "repositories": [REPO],
                    "namespaces": namespaces or [lab.ns],
                }
            ]
        )
    )
    docker("cp", str(profiles), lab.server + ":/profiles")
    tags = ["1.7.9", "1.7.10"]
    (folder / "tags").write_bytes(encode({"name": REPO, "tags": sorted(tags)}))
    routes = [f"location = /v2/{REPO}/tags/list {{ alias /fixture/tags; }}"]
    subprocess.run(["docker", "save", "-o", folder / "busy.tar", BUSY], check=True)
    with tarfile.open(folder / "busy.tar") as src:
        manifest = json.load(src.extractfile("manifest.json"))[0]
        config = json.load(src.extractfile(manifest["Config"]))
        layers = [src.extractfile(path).read() for path in manifest["Layers"]]
    (folder / "busy.tar").unlink()
    require(config["architecture"] == lab.args.arch, "Wrong local BusyBox architecture")
    blobs, manifests, digests = {}, [], {}

    def blob(body, kind):
        digest = "sha256:" + hashlib.sha256(body).hexdigest()
        blobs["blobs/" + digest.replace(":", "/")] = body
        return {"mediaType": OCI + kind, "size": len(body), "digest": digest}

    def serve(body, desc, *paths):
        dest = desc["digest"].split(":")[1]
        (folder / dest).write_bytes(body)
        for path in paths:
            routes.append(
                f"location = /v2/{REPO}/{path} {{ default_type {desc['mediaType']}; "
                f"add_header Docker-Content-Digest {desc['digest']}; alias /fixture/{dest}; }}"
            )

    for tag in tags:
        config["config"]["Cmd"] = [
            "sh",
            "-ec",
            f"mkdir -p /tmp/www; echo {tag} >/tmp/www/index.html; exec httpd -f -p 8080 -h /tmp/www",
        ]
        cfg = blob(encode(config), "config.v1+json")
        serve(encode(config), cfg, "blobs/" + cfg["digest"])
        raw = encode(
            {
                "schemaVersion": 2,
                "mediaType": OCI + "manifest.v1+json",
                "config": cfg,
                "layers": [
                    blob(
                        layer,
                        "layer.v1.tar" + ("+gzip" if layer[:2] == b"\x1f\x8b" else ""),
                    )
                    for layer in layers
                ],
            }
        )
        desc = blob(raw, "manifest.v1+json")
        digests[tag] = desc["digest"]
        serve(raw, desc, "manifests/" + tag, "manifests/" + desc["digest"])
        manifests.append(
            {**desc, "annotations": {"io.containerd.image.name": IMAGE + ":" + tag}}
        )
    blobs["index.json"] = encode({"schemaVersion": 2, "manifests": manifests})
    blobs["oci-layout"] = encode({"imageLayoutVersion": "1.0.0"})
    with tarfile.open(folder / "app.tar", "w") as archive:
        for name, data in blobs.items():
            info = tarfile.TarInfo(name)
            info.size = len(data)
            archive.addfile(info, io.BytesIO(data))
    docker("cp", str(folder / "app.tar"), worker + ":/tmp/app.tar")
    docker("exec", worker, "ctr", "images", "import", "--digests", "/tmp/app.tar")
    (folder / "app.tar").unlink()
    for tag, digest in digests.items():
        docker(
            "exec",
            worker,
            "ctr",
            "images",
            "tag",
            IMAGE + ":" + tag,
            IMAGE + "@" + digest,
        )
        docker("exec", worker, "crictl", "inspecti", IMAGE + "@" + digest)
    (folder / "nginx.conf").write_text(
        """
pid /tmp/registry.pid;
events {}
http { server {
  listen 127.0.0.1:5443 ssl;
  ssl_certificate /fixture/profiles/ca.pem;
  ssl_certificate_key /fixture/key.pem;
"""
        + "\n".join(routes)
        + "\n} }"
    )
    folder.chmod(0o755)
    cid = docker(
        "create",
        "--user",
        "0",
        "--network",
        "container:" + lab.server,
        "--entrypoint",
        "nginx",
        NGINX,
        "-g",
        "daemon off;",
        "-c",
        "/fixture/nginx.conf",
    ).stdout.strip()
    lab.stack.callback(docker, "rm", "-fv", cid)
    docker("cp", str(folder), cid + ":/fixture")
    docker("start", cid)
    return digests


def console(lab):
    docker(
        "exec",
        "-d",
        "-e",
        "CLUSTERDESK_DATABASE=/tmp/fixture.db",
        "-e",
        "CLUSTERDESK_APPLICATION_STACKS=true",
        "-e",
        "CLUSTERDESK_IMAGE_UPDATES=true",
        "-e",
        "CLUSTERDESK_IMAGE_REGISTRY_DIR=/profiles",
        lab.server,
        "/desk",
        "-mode=local",
        "-kubeconfig=/etc/rancher/k3s/k3s.yaml",
        "-allow-writes",
    )
    until("Console ready", lambda: lab.api("session", check=False), 45)


def admission(lab):
    """Reject actual API writes after their dry-run, only on the disposable server."""
    base = {
        "apiVersion": "admissionregistration.k8s.io/v1",
        "metadata": {"name": lab.ns},
    }
    lab.k(
        "create",
        "-f",
        "-",
        obj={
            **base,
            "kind": "ValidatingAdmissionPolicy",
            "spec": {
                "failurePolicy": "Fail",
                "matchConstraints": {
                    "resourceRules": [
                        {
                            "apiGroups": ["apps"],
                            "apiVersions": ["v1"],
                            "operations": ["CREATE", "UPDATE"],
                            "resources": ["deployments"],
                        }
                    ]
                },
                "validations": [
                    {
                        "expression": "request.dryRun == true || object.metadata.name != 'api'"
                    }
                ],
            },
        },
    )
    lab.k(
        "create",
        "-f",
        "-",
        obj={
            **base,
            "kind": "ValidatingAdmissionPolicyBinding",
            "spec": {
                "policyName": lab.ns,
                "validationActions": ["Deny"],
                "matchResources": {
                    "namespaceSelector": {
                        "matchLabels": {"kubernetes.io/metadata.name": lab.ns}
                    }
                },
            },
        },
    )


def allow(lab):
    for kind in ("validatingadmissionpolicybinding", "validatingadmissionpolicy"):
        lab.k("delete", kind, lab.ns)
    # The admission controller observes binding deletion via an informer.
    time.sleep(5)


def api(lab, path, body=None):
    return lab.api(f"namespaces/{lab.ns}/{path}", body)


def submit(lab, feature, intent):
    review = api(lab, feature + "/review", intent)
    require(
        review["phase"] == "reviewed",
        str(review.get("blockers") or review.get("message")),
    )
    request = {
        **intent,
        "reviewId": review["reviewId"],
        "confirmation": review["confirmation"],
        "requestId": "test-" + secrets.token_hex(6),
    }
    result = api(lab, feature + "/apply", request)
    print(
        feature,
        intent.get("action", "create"),
        result["phase"],
        result.get("message", ""),
        flush=True,
    )
    return request, result


def ready(lab, name, tag):
    lab.k("rollout", "status", "deployment/" + name, "--timeout=100s")
    service = lab.read("svc", name)["spec"]
    require(service["type"] == "ClusterIP", "Unexpected exposure")
    url = f"http://{service['clusterIP']}:{service['ports'][0]['port']}/"
    until(
        name + " HTTP " + tag,
        lambda: (
            lab.k(
                "exec",
                "deployment/db",
                "--",
                "wget",
                "-T",
                "3",
                "-qO-",
                url,
                check=False,
            ).strip()
            == tag
        ),
        45,
    )


def uid(lab, kind, name):
    return lab.read(kind, name)["metadata"]["uid"]


def reuse(lab, draft):
    template = api(lab, "stacks/import", {"action": "template", "draft": draft})["yaml"]
    require(
        "notes-data" not in template and "notes-auth" not in template,
        "Template retained a destination",
    )
    other = lab.ns + "-second"
    lab.k("create", "namespace", other)
    base = f"namespaces/{other}/stacks/"
    rebound = lab.api(base + "import", {"yaml": template})["draft"]
    require(
        rebound["namespace"] == other and not rebound["volumes"][0].get("claim"),
        "Reused claim or namespace",
    )
    try:
        lab.api(base + "review", {"draft": rebound})
    except RuntimeError as e:
        require(
            "status 422" in str(e) or "status 400" in str(e), "Unexpected rejection"
        )
    else:
        raise RuntimeError("Unbound template was accepted")
    lab.k(
        "create",
        "secret",
        "generic",
        "fresh-auth",
        "--from-literal=marker=fresh",
        namespace=other,
    )
    rebound["volumes"][0].update(claim="fresh-data", create=True, size="100Mi")
    for c in rebound["components"]:
        c["deployment"].update(architecture=lab.args.arch, workersOnly=True)
        if c["id"] == "db":
            ref = c["deployment"]["environment"][0]
            require(
                not ref.get("source") and not ref.get("key"),
                "Template retained Secret reference",
            )
            ref.update(source="fresh-auth", key="marker")
    review = lab.api(base + "review", {"draft": rebound})
    require(
        review["phase"] == "reviewed",
        "Second destination could not review the rebound stack",
    )
    require(
        not lab.k("get", "pvc,deploy,svc", "-oname", namespace=other),
        "Dry run created resources",
    )
    print("Template rebind and second namespace dry run passed", flush=True)


def create(lab, image):
    source = f"""name: notes
services:
  db:
    image: {image}
    ports: [8080]
    volumes: [data:/data]
  api:
    image: {image}
    ports: [8080]
    depends_on: [db]
  web:
    image: {image}
    ports: [8080]
    depends_on: [api]
volumes:
  data: {{}}
"""
    blocked = api(
        lab, "stacks/import", {"compose": source.replace("data:/data", "./data:/data")}
    )
    require(any(f["blocking"] for f in blocked["findings"]), "Accepted a host mount")
    draft = api(lab, "stacks/import", {"compose": source})["draft"]
    draft["volumes"][0].update(
        claim="notes-data", create=True, size="100Mi", storageClass="local-path"
    )
    lab.k("create", "secret", "generic", "notes-auth", "--from-literal=marker=first")
    auth = uid(lab, "secret", "notes-auth")
    for component in draft["components"]:
        spec = component["deployment"]
        spec.update(architecture=lab.args.arch, workersOnly=True)
        if component["id"] == "db":
            spec["environment"] = [
                {
                    "name": "MARKER",
                    "kind": "Secret",
                    "source": "notes-auth",
                    "key": "marker",
                }
            ]
        if component["id"] == "web":
            spec["selection"] = {
                "profile": "fixture",
                "repository": REPO,
                "reference": "1.7.9",
                "expectedDigest": image.split("@")[1],
            }
    reuse(lab, draft)
    rendered = api(lab, "stacks/import", {"draft": draft})
    require(
        api(lab, "stacks/import", {"yaml": rendered["yaml"]})["draft"]
        == rendered["draft"],
        "YAML changed the stack",
    )
    admission(lab)
    request, report = submit(lab, "stacks", {"draft": draft})
    ready(lab, "db", "1.7.9")
    db, volume = uid(lab, "deploy", "db"), uid(lab, "pvc", "notes-data")
    lab.k("exec", "deployment/db", "--", "sh", "-ec", "echo preserved >/data/marker")
    if report["phase"] != "failed":
        request, report = submit(
            lab, "stacks", {"action": "resume", "operationId": report["requestId"]}
        )
    require(
        report["phase"] == "failed"
        and not lab.k("get", "deploy", "web", check=False)
        and not lab.k("get", "deploy", "api", check=False),
        "API denial did not stop the stack",
    )
    docker("exec", lab.server, "killall", "desk")
    console(lab)
    replay = api(lab, "stacks/apply", request)
    require(
        replay["requestId"] == report["requestId"], "Replay started another operation"
    )
    allow(lab)
    for name in ("api", "web"):
        if not lab.k("get", "deploy", name, check=False):
            _, report = submit(
                lab, "stacks", {"action": "resume", "operationId": report["requestId"]}
            )
        ready(lab, name, "1.7.9")
    result = api(lab, "stacks/operations/" + report["requestId"])
    require(
        result["phase"] == "complete" and uid(lab, "deploy", "db") == db,
        "Resume replaced DB or failed",
    )
    pods = json.loads(lab.k("get", "pods", "-ojson"))["items"]
    require(
        len(pods) == 3
        and all(p["spec"]["nodeName"] == lab.ns + "-worker" for p in pods),
        "Unexpected placement or duplicates",
    )
    return result["requestId"], volume, auth


def update(lab, original, operation):
    lab.k("create", "deployment", "other", "--image=" + original)
    lab.k("rollout", "status", "deployment/other", "--timeout=45s")
    inventory = api(lab, "image-updates")["items"]
    targets = []
    for name in ("web", "api", "other"):
        target = next(i["target"] for i in inventory if i["target"]["name"] == name)
        target.update(profile="fixture", policy="explicit", reference="1.7.10")
        if name == "web":
            target.update(policy="patch")
            target.pop("reference")
        if name != "other":
            target["route"] = name
        targets.append(target)
    intent = {"action": "update", "targets": targets}
    check = api(lab, "image-updates/check", intent)
    require(
        check["items"][0].get("candidateTag") == "1.7.10",
        "Missing verified stack version provenance",
    )
    require(
        all(i["state"] == "available" for i in check["items"]),
        str([i.get("reason") for i in check["items"]]),
    )
    admission(lab)
    request, report = submit(lab, "image-updates", intent)
    replay = api(lab, "image-updates/apply", request)
    require(replay["requestId"] == report["requestId"], "Lost image reply issued twice")
    ready(lab, "web", "1.7.10")
    current = api(lab, "stacks/operations/" + operation)
    require(
        current["phase"] == "complete", "Stack did not recognize the admitted update"
    )
    for _ in range(3):
        report = api(lab, "image-updates/operations/" + report["requestId"])
        states = [i["state"] for i in report["items"]]
        print("Batch", states, flush=True)
        if states == ["verified", "blocked", "pending"]:
            break
        _, report = submit(
            lab,
            "image-updates",
            {"action": "retry", "operationId": report["requestId"]},
        )
    require(states == ["verified", "blocked", "pending"], "Unexpected batch state")
    for name in ("api", "other"):
        spec = lab.read("deploy", name)["spec"]["template"]["spec"]
        require(spec["containers"][0]["image"] == original, "Later image changed")
    allow(lab)
    _, reverse = submit(
        lab, "image-updates", {"action": "reverse", "operationId": report["requestId"]}
    )
    ready(lab, "web", "1.7.9")
    restored = api(lab, "image-updates/operations/" + reverse["requestId"])
    require(
        restored["items"][0]["state"] == "verified"
        and lab.read("deploy", "web")["spec"]["template"]["spec"]["containers"][0][
            "image"
        ]
        == original,
        "Original digest was not restored",
    )


def run(args, stack):
    lab = Lab(stack, args, storage=True)
    worker = lab.worker("worker")
    digests = registry(lab, worker)
    console(lab)
    original = IMAGE + "@" + digests["1.7.9"]
    operation, volume, auth = create(lab, original)
    update(lab, original, operation)
    require(
        lab.k("exec", "deployment/db", "--", "cat", "/data/marker").strip()
        == "preserved",
        "Data marker changed",
    )
    other = uid(lab, "deploy", "other")
    _, retired = submit(lab, "stacks", {"action": "retire", "operationId": operation})
    for _ in range(7):
        if retired["phase"] != "pending":
            break
        for step in retired["steps"]:
            if step["state"] == "removing":
                resource = step["kind"] + "/" + step["name"]
                until(
                    "Removed " + resource,
                    lambda resource=resource: (
                        not lab.k("get", resource, "--ignore-not-found")
                    ),
                    60,
                )
        _, retired = submit(
            lab, "stacks", {"action": "resume", "operationId": retired["requestId"]}
        )
    require(
        retired["phase"] == "retired"
        and uid(lab, "pvc", "notes-data") == volume
        and uid(lab, "deploy", "other") == other
        and uid(lab, "secret", "notes-auth") == auth,
        "Retirement changed retained objects",
    )
    for name in ("web", "api", "db"):
        require(
            not lab.k("get", "deployment/" + name, "svc/" + name, "--ignore-not-found"),
            "Owned resource remains",
        )
    print(
        args.arch,
        "stack recovery, image reversal, storage retention and retirement passed",
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--arch", choices=["amd64", "arm64"], required=True)
    with ExitStack() as resources:
        run(parser.parse_args(), resources)
