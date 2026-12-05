"""Exercise a local Linux build on one explicitly identified K3s cluster.

The test uses a disposable namespace and SelfSigned ClusterIssuer. Kubernetes
cannot restrict create by resourceName. Only a loopback mTLS client can reach
the temporary candidate. Never give the candidate access to real Secrets.
"""

import argparse
import base64
import contextlib
import hashlib
import http.client
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import tempfile
import time
import uuid

from extensions import credentials, require
from sandbox import Sandbox, until

ROOT = Path(__file__).resolve().parents[2]
RBAC = "rbac.authorization.k8s.io/v1"
CM = "cert-manager.io"
READ = ["get", "list"]
EDIT = READ + ["create", "patch", "update", "delete"]


def rule(group, resources, verbs=READ, names=None):
    obj = dict(apiGroups=[group], resources=resources.split(), verbs=verbs)
    if names:
        obj["resourceNames"] = names
    return obj


def obj(api, kind, name, **fields):
    return dict(apiVersion=api, kind=kind, metadata={"name": name}, **fields)


def setup(box, stack, ns, issuer):
    def create(manifest, path):
        res = json.loads(box.kube("create", "-f", "-", "-o", "json", manifest=manifest))
        stack.callback(box.delete_owned, path, res["metadata"]["uid"])

    create(obj("v1", "Namespace", ns), "/api/v1/namespaces/" + ns)
    box.create(obj("v1", "ServiceAccount", "trial"), ns)
    subject = [dict(kind="ServiceAccount", name="trial", namespace=ns)]
    ref = dict(apiGroup=RBAC.split("/")[0], kind="Role", name="trial")
    box.create(
        obj(
            RBAC,
            "Role",
            "trial",
            rules=[
                rule(CM, "certificates issuers certificaterequests", EDIT),
                rule(CM, "certificates/status", ["update"]),
                rule("acme.cert-manager.io", "orders challenges"),
                rule("", "events pods"),
                rule("", "secrets", ["get"]),
                rule("networking.k8s.io", "ingresses"),
                rule("gateway.networking.k8s.io", "gateways"),
                rule("apps", "deployments daemonsets statefulsets replicasets"),
                rule("batch", "jobs cronjobs"),
            ],
        ),
        ns,
    )
    box.create(obj(RBAC, "RoleBinding", "trial", roleRef=ref, subjects=subject), ns)
    base = "/apis/" + RBAC + "/"
    create(
        obj(
            RBAC,
            "ClusterRole",
            ns,
            rules=[
                rule("", "namespaces", READ),
                rule(CM, "clusterissuers", READ + ["create"]),
                rule(CM, "clusterissuers", ["patch", "update", "delete"], [issuer]),
            ],
        ),
        base + "clusterroles/" + ns,
    )
    ref = dict(ref, kind="ClusterRole", name=ns)
    create(
        obj(RBAC, "ClusterRoleBinding", ns, roleRef=ref, subjects=subject),
        base + "clusterrolebindings/" + ns,
    )
    # Reuse a read-only controller diagnostics Role only during the test.
    role = obj(
        RBAC,
        "Role",
        ns,
        rules=[
            rule("apps", "deployments"),
            rule("", "pods"),
            rule("", "pods/log", ["get"]),
        ],
    )
    binding = obj(
        RBAC, "RoleBinding", ns, subjects=subject, roleRef=dict(ref, kind="Role")
    )
    for item in (role, binding):
        item["metadata"]["namespace"] = "cert-manager"
        create(
            item, base + "namespaces/cert-manager/" + item["kind"].lower() + "s/" + ns
        )
    box.create(
        obj(
            "networking.k8s.io/v1",
            "NetworkPolicy",
            "closed",
            spec=dict(podSelector={}, policyTypes=["Ingress"], ingress=[]),
        ),
        ns,
    )


def launch(box, args, ns, port):
    policy = dict(
        grants=[
            dict(
                actor="admin",
                namespace=ns,
                certificate="leaf",
                public=True,
                exporter="tester",
            )
        ]
    )
    box.create(
        obj("v1", "ConfigMap", "exports", data={"policy.json": json.dumps(policy)}), ns
    )
    env = dict(
        TLS_CERT="/server/tls.crt",
        TLS_KEY="/server/tls.key",
        INGRESS_CERT="/client/tls.crt",
        PUBLIC_URL=f"https://localhost:{port}",
        ROLES=json.dumps(dict(admin="administrator", reader="viewer")),
        WRITE_NAMESPACES="[]",
        ALL_NAMESPACE_ADMINS="true",
        ACTIVITY_FILE="/work/activity.json",
        PKI_CA="true",
        PKI_CLUSTER_RESOURCE_NAMESPACE="cert-manager",
        PKI_EXPORT_POLICY="/exports/policy.json",
        PKI_PRIVATE_EXPORT="true",
    )
    volumes = dict(
        work=dict(emptyDir={}),
        exports=dict(configMap=dict(name="exports")),
        server=dict(secret=dict(secretName="server")),
        client=dict(secret=dict(secretName="client")),
    )
    worker = dict(
        name="candidate",
        image=args.runner,
        command=[
            "sh",
            "-ec",
            "while [ ! -x /work/app ]; do sleep 1; done; exec /work/app -mode=managed -allow-writes=true -listen=:8080",
        ],
        securityContext=dict(
            allowPrivilegeEscalation=False,
            readOnlyRootFilesystem=True,
            capabilities=dict(drop=["ALL"]),
        ),
        env=[dict(name="CLUSTERDESK_" + k, value=v) for k, v in env.items()],
        volumeMounts=[
            dict(name=k, mountPath="/" + k, readOnly=k != "work") for k in volumes
        ],
        resources=dict(
            requests=dict(cpu="25m", memory="64Mi"), limits=dict(memory="384Mi")
        ),
    )
    box.create(
        obj(
            "v1",
            "Pod",
            "candidate",
            spec=dict(
                serviceAccountName="trial",
                restartPolicy="Never",
                activeDeadlineSeconds=1200,
                nodeSelector={"kubernetes.io/arch": args.arch},
                tolerations=[
                    dict(
                        key="j4red4llen.com/workload",
                        value="virtualization",
                        effect="NoSchedule",
                    )
                ],
                securityContext=dict(
                    runAsNonRoot=True,
                    runAsUser=65532,
                    fsGroup=65532,
                    seccompProfile=dict(type="RuntimeDefault"),
                ),
                volumes=[dict(name=k, **v) for k, v in volumes.items()],
                containers=[worker],
            ),
        ),
        ns,
    )
    box.kube(
        "-n", ns, "wait", "--for=condition=Ready", "pod/candidate", "--timeout=120s"
    )
    with args.binary.open("rb") as f:
        subprocess.run(
            box.prefix
            + [
                "-n",
                ns,
                "exec",
                "-i",
                "candidate",
                "--",
                "sh",
                "-ec",
                "cat >/work/bin && chmod 500 /work/bin && mv /work/bin /work/app",
            ],
            stdin=f,
            check=True,
        )
    print(
        "Running",
        args.arch,
        box.kube(
            "-n", ns, "get", "pod", "candidate", "-o", "jsonpath={.spec.nodeName}"
        ),
        hashlib.sha256(args.binary.read_bytes()).hexdigest()[:16],
        flush=True,
    )


def trial(box, args, folder, stack):
    ns = "desk-pki-" + uuid.uuid4().hex[:10]
    issuer = ns + "-bootstrap"
    print("Fixture", ns, flush=True)
    setup(box, stack, ns, issuer)
    ctx = credentials(box, ns, folder, args.openssl)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    origin = f"https://localhost:{port}"
    launch(box, args, ns, port)
    proc = stack.enter_context(
        subprocess.Popen(
            box.prefix
            + [
                "-n",
                ns,
                "port-forward",
                "--address=127.0.0.1",
                "pod/candidate",
                str(port) + ":8080",
            ],
            stdout=subprocess.DEVNULL,
        )
    )
    stack.callback(proc.terminate)

    def request(path, body=None, expected=(200,), actor="admin"):
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=ctx, timeout=45)
        try:
            conn.request(
                "POST" if body is not None else "GET",
                "/api/v1/" + path,
                None if body is None else json.dumps(body),
                dict(
                    Host=origin[8:],
                    Origin=origin,
                    **{
                        "X-ClusterDesk-Request": "1",
                        "X-ClusterDesk-User": actor,
                        "Content-Type": "application/json",
                    },
                ),
            )
            response = conn.getresponse()
            data = json.loads(response.read())
            if response.status not in expected:
                # Only report the error category. No lab logs or material in failures.
                raise RuntimeError(
                    f"{path} expected {expected}, got {response.status} {str(data.get('message',data.get('error','')))[:160]}"
                )
            return data
        finally:
            conn.close()

    def connected():
        try:
            return request("pki/diagnostics")
        except OSError:
            return None

    def get(kind, name):
        return json.loads(box.kube("-n", ns, "get", kind, name, "-o", "json"))

    def ready(kind, name, revision=0):
        def check():
            item = get(kind, name)
            status = item.get("status", {})
            return (
                item
                if status.get("revision", 0) >= revision
                and any(
                    c["type"] == "Ready"
                    and c["status"] == "True"
                    and c.get("observedGeneration", 0) >= item["metadata"]["generation"]
                    for c in status.get("conditions", [])
                )
                else None
            )

        return until(check, 90, kind + " " + name)

    def reviewed(path, body):
        review = request(path, body)
        confirm = dict(
            name=body["name"], token=review["token"], expires=review["expires"]
        )
        result = request(path, dict(body, confirm=confirm), (200, 202))
        require(result["state"] == "accepted", "apply did not return acceptance")
        return result

    diag = until(connected, 30, "candidate")
    require(
        sum(x["kind"] == "Deployment" and x["state"] == "Ready" for x in diag["items"])
        >= 3,
        "controller diagnostics",
    )
    request(
        "pki/logs?component=controller&minutes=1440", actor="reader", expected=(403,)
    )
    logs = request("pki/logs?component=controller&minutes=1440")
    require(logs["items"] or not logs["warnings"], "log permissions")
    print("Controller diagnostics and scoped log access passed", flush=True)
    prefix = "namespaces/" + ns + "/"
    change = prefix + "pki/change"
    root = dict(
        issuerKind="ClusterIssuer",
        issuerName=issuer,
        secretName="root-tls",
        commonName="Disposable root",
        isCA=True,
        algorithm="ECDSA",
        size=256,
        rotation="Always",
        usages=["cert sign", "crl sign", "digital signature"],
    )
    leaf = dict(
        issuerKind="Issuer",
        issuerName="ca",
        secretName="leaf-tls",
        dnsNames=["guest.example.test"],
        duration="48h",
        revisionLimit=10,
        renewBefore="12h",
        algorithm="ECDSA",
        size=256,
        rotation="Always",
    )
    create = dict(
        action="create", name=issuer, config=dict(provider="selfSigned", settings={})
    )
    request("pki/issuers", create, (403,), "reader")

    password = secrets.token_hex(24) + "Aa1!"

    def browser(stage):
        subprocess.run(
            [
                "node",
                str(ROOT / "web/tests/certificates-live.mjs"),
                origin,
                ns,
                str(folder),
                stage,
            ],
            input=password.encode() if stage == "exports" else b"",
            check=True,
            env=dict(
                os.environ,
                KUBECONFIG=str(args.kubeconfig.resolve()),
                OPENSSL=args.openssl,
            ),
        )

    require(
        not box.kube(
            "get", "clusterissuer", issuer, "--ignore-not-found", "-o", "name"
        ),
        "fixture collision",
    )
    try:
        if args.browser:
            browser("issuer")
        else:
            reviewed("pki/issuers", create)
    finally:
        created = box.kube(
            "get", "clusterissuer", issuer, "--ignore-not-found", "-o", "json"
        )
        if created:
            item = json.loads(created)
            require(
                "selfSigned" in item["spec"],
                "unexpected ClusterIssuer, refusing cleanup",
            )
            stack.callback(
                box.delete_owned,
                "/apis/cert-manager.io/v1/clusterissuers/" + issuer,
                item["metadata"]["uid"],
            )
    ready("clusterissuer", issuer)
    reviewed(change, dict(action="create", name="root", policy=root))
    ready("certificate", "root", 1)
    reviewed(
        prefix + "pki/issuers",
        dict(
            action="create",
            name="ca",
            config=dict(provider="ca", settings=dict(signingSecret="root-tls")),
        ),
    )
    ready("issuer", "ca")
    if args.browser:
        browser("issue")
    else:
        reviewed(change, dict(action="create", name="leaf", policy=leaf))
    ready("certificate", "leaf", 1)
    print("ClusterIssuer, CA Issuer and leaf issued", flush=True)

    detail_path = prefix + "certificates/leaf"

    def operation(action):
        item = request(detail_path)
        return dict(
            action=action,
            name="leaf",
            uid=item["uid"],
            resourceVersion=item["resourceVersion"],
        )

    def fingerprints():
        material = base64.b64decode(get("secret", "leaf-tls")["data"]["tls.crt"])

        def openssl(*cmd):
            return subprocess.check_output(
                [args.openssl, "x509", "-noout", *cmd], input=material
            )

        return openssl("-serial"), openssl("-pubkey")

    previous = fingerprints()
    for revision, action in enumerate(["edit", "renew", "rotate"], 2):
        data = operation(action)
        if action == "edit":
            data["policy"] = dict(
                request(detail_path)["policy"],
                dnsNames=["guest.example.test", "*.guest.example.test"],
            )
            review = request(change, data)
            stale = dict(
                data,
                confirm=dict(
                    name="leaf", token=review["token"], expires=review["expires"]
                ),
            )
            box.kube(
                "-n",
                ns,
                "annotate",
                "certificate/leaf",
                "trial.example.test/review=stale",
            )
            request(change, stale, (409,))
            data.update(operation(action))
        if args.browser and action == "renew":
            browser("renew")
        else:
            reviewed(change, data)
        ready("certificate", "leaf", revision)
        current = fingerprints()
        require(
            all(x != y for x, y in zip(previous, current)),
            "serial or key did not change",
        )
        previous = current
        print(action, "verified new serial and key", flush=True)
    uid = operation("renew")["uid"]
    trace = request(prefix + "pki/certificates/leaf/trace?material=1&uid=" + uid)
    require(trace.get("certificateVersion") and any(
        item["kind"] == "Secret" and item["state"] == "Matches"
        for item in trace["items"]
    ), "current issued request did not match the stored TLS leaf")
    print("Current CertificateRequest and stored TLS leaf match", flush=True)
    require(
        {"CertificateRequest", "Certificate", "Secret", "Activity"}
        <= {x["kind"] for x in trace["items"]},
        "trace incomplete",
    )
    require(
        any(
            x["state"] == "Issued"
            for x in request("pki/requests?namespace=" + ns)["items"]
        ),
        "request state",
    )
    if args.browser:
        browser("exports")

        def ssl_tool(data, *args, wrong=False):
            result = subprocess.run(
                [args_ssl, *args],
                input=data,
                stdout=subprocess.PIPE,
                stderr=subprocess.DEVNULL,
                env=dict(os.environ, TRIAL_PASSWORD="incorrect" if wrong else password),
            )
            require(
                (result.returncode != 0) == wrong,
                "OpenSSL export check failed for " + args[0],
            )
            return result.stdout

        args_ssl = args.openssl

        def der(data):
            return ssl_tool(data, "x509", "-outform", "DER")

        live = get("secret", "leaf-tls")["data"]
        target = der(base64.b64decode(live["tls.crt"]))
        for file in ["chain.pem", "leaf.pem", "leaf.der"]:
            require(der((folder / file).read_bytes()) == target, "leaf mismatch")
        require(
            der((folder / "ca.pem").read_bytes())
            == der(base64.b64decode(live["ca.crt"])),
            "CA mismatch",
        )
        expected = ssl_tool(target, "x509", "-pubkey", "-noout")
        pfx = (folder / "leaf.pfx").read_bytes()
        secret = (folder / "leaf-key.pem").read_bytes()
        require(
            secret.startswith(b"-----BEGIN ENCRYPTED PRIVATE KEY-----"),
            "unencrypted PKCS#8",
        )
        extract = ["pkcs12", "-passin", "env:TRIAL_PASSWORD", "-nodes", "-nocerts"]
        public = ["pkey", "-passin", "env:TRIAL_PASSWORD", "-pubout"]
        ssl_tool(pfx, *extract, wrong=True)
        ssl_tool(secret, *public, wrong=True)
        require(
            der(
                ssl_tool(
                    pfx,
                    "pkcs12",
                    "-passin",
                    "env:TRIAL_PASSWORD",
                    "-clcerts",
                    "-nokeys",
                )
            )
            == target,
            "PFX certificate mismatch",
        )
        for key in [secret, ssl_tool(pfx, *extract)]:
            require(ssl_tool(key, *public) == expected, "private key mismatch")
        print(
            "OpenSSL verified all public files, both encrypted keys, PFX leaf and wrong-password rejection",
            flush=True,
        )
    # Reproduce an absent signer without making any external DNS or ACME calls.
    box.create(
        obj(
            CM + "/v1",
            "Certificate",
            "recovery",
            spec=dict(
                secretName="recovery-tls",
                dnsNames=["recovery.example.test"],
                issuerRef=dict(name="missing", kind="Issuer", group=CM),
            ),
        ),
        ns,
    )

    def pending():
        records = request("pki/requests?namespace=" + ns)["items"]
        return any(
            x.get("certificate") == "recovery" and x["state"] != "Issued"
            for x in records
        )

    until(pending, 40, "unresolved request")
    reviewed(
        prefix + "pki/issuers",
        dict(
            action="create",
            name="missing",
            config=dict(provider="ca", settings=dict(signingSecret="root-tls")),
        ),
    )
    ready("certificate", "recovery", 1)
    print("Recovered a pending request after adding its missing issuer", flush=True)

    # Submit only the public CSR. cert-manager's normal approver remains enabled.
    raw = subprocess.check_output(
        [
            args.openssl,
            "req",
            "-new",
            "-newkey",
            "ec",
            "-pkeyopt",
            "ec_paramgen_curve:P-256",
            "-nodes",
            "-keyout",
            str(folder / "csr.key"),
            "-subj",
            "/CN=csr.example.test",
            "-addext",
            "subjectAltName=DNS:csr.example.test",
        ]
    )
    reviewed(
        change,
        dict(
            action="submit",
            name="manual",
            csr=raw.decode(),
            policy=dict(issuerKind="Issuer", issuerName="ca"),
        ),
    )
    manual = until(
        lambda: next(
            (
                x
                for x in request("pki/requests?namespace=" + ns)["items"]
                if x["name"] == "manual" and x["state"] == "Issued"
            ),
            None,
        ),
        60,
        "signed CSR",
    )
    request(
        change,
        dict(
            action="approve",
            name="manual",
            uid=manual["uid"],
            resourceVersion=manual["resourceVersion"],
            reason="Already issued",
        ),
        (403,),
    )
    print("Signed CSR and disabled manual approval verified", flush=True)

    # A scaled-to-zero consumer still needs its certificate.
    template = dict(
        metadata=dict(labels={"app": "sleeping"}),
        spec=dict(
            containers=[dict(name="offline", image=args.runner)],
            volumes=[dict(name="tls", secret=dict(secretName="leaf-tls"))],
        ),
    )
    box.create(
        obj(
            "apps/v1",
            "Deployment",
            "sleeping",
            spec=dict(
                replicas=0,
                selector=dict(matchLabels={"app": "sleeping"}),
                template=template,
            ),
        ),
        ns,
    )
    request(change, operation("delete"), (409,))
    box.kube("-n", ns, "delete", "deployment/sleeping", "--wait=true")
    # A source-managed edit must never fall through to a direct write.
    label = "kustomize.toolkit.fluxcd.io/name"
    box.kube("-n", ns, "label", "certificate/leaf", label + "=fixture")
    handoff = request(
        change,
        dict(
            operation("edit"),
            policy=dict(request(detail_path)["policy"], duration="72h"),
        ),
    )
    require(
        handoff["state"] == "git" and not handoff.get("token"),
        "Git handoff not enforced",
    )
    box.kube("-n", ns, "label", "certificate/leaf", label + "-")
    final_trace = request(prefix + "pki/certificates/leaf/trace?uid=" + uid)
    print(
        "Remaining kinds",
        sorted({x["kind"] for x in final_trace["items"]}),
        "Coverage",
        final_trace["warnings"],
        flush=True,
    )
    reviewed(change, operation("delete"))
    require(fingerprints() == previous, "retained Secret changed")
    print("Stale review, trace, Git ownership and Secret retention passed", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--kubeconfig", type=Path, required=True)
    parser.add_argument(
        "--cluster-uid", required=True, help="expected kube-system namespace UID"
    )
    parser.add_argument("--arch", choices=["arm64", "amd64"], required=True)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--runner", default="busybox:1.37")
    parser.add_argument("--openssl", default="openssl")
    parser.add_argument("--browser", action="store_true")
    args = parser.parse_args()
    box = Sandbox(args)
    require(
        box.kube("get", "namespace", "kube-system", "-o", "jsonpath={.metadata.uid}")
        == args.cluster_uid,
        "wrong cluster",
    )
    require(args.binary.is_file(), "build the candidate first")
    with tempfile.TemporaryDirectory() as tmp, contextlib.ExitStack() as stack:
        trial(box, args, Path(tmp), stack)
    print("Submitted UID-guarded fixture cleanup")


if __name__ == "__main__":
    main()
