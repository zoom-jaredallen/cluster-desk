"""Qualify HTTP-01 against an isolated Pebble and Traefik on disposable K3s.

See docs/certificate-qualification.md for the prerequisites. DNS-01 uses fake
credential references and a disjoint selector to exercise admission only.
"""

import argparse
import base64
import contextlib
from pathlib import Path
import re
import subprocess
import uuid
from urllib.parse import urlsplit

from certificate_decisions import local_console
from extensions import require
from sandbox import Sandbox, until


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--kubeconfig", type=Path, required=True)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--pebble-ca", type=Path, required=True)
    args = parser.parse_args()
    box = Sandbox(args)
    host = box.kube(
        "config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}"
    )
    require(urlsplit(host).hostname == "127.0.0.1", "requires disposable loopback K3s")
    ns = "desk-pki-" + uuid.uuid4().hex[:10]
    dns = "traefik.kube-system.svc.cluster.local"
    url = "https://pebble.trial-acme.svc.cluster.local:14000/dir"

    def k(*args2):
        return box.kube("-n", ns, *args2)

    with contextlib.ExitStack() as stack:
        uid = box.kube("create", "namespace", ns, "-o", "jsonpath={.metadata.uid}")
        stack.callback(box.delete_owned, "/api/v1/namespaces/" + ns, uid)
        forward = stack.enter_context(
            subprocess.Popen(
                box.prefix
                + [
                    "-n",
                    "kube-system",
                    "port-forward",
                    "--address=127.0.0.1",
                    "svc/traefik",
                    ":443",
                ],
                stdout=subprocess.PIPE,
                text=True,
            )
        )
        stack.callback(forward.terminate)
        port = re.search(r"127\.0\.0\.1:(\d+)", forward.stdout.readline())
        require(port, "Traefik port forward failed")
        _, call, apply = local_console(
            args,
            box,
            stack,
            ns,
            CLUSTERDESK_PKI_ISSUER_ENDPOINTS="acme=" + url,
            CLUSTERDESK_PKI_TLS_ENDPOINTS=dns + "=127.0.0.1:" + port[1],
        )
        k(
            "run",
            "test-site",
            "--image=busybox:1.37",
            "--port=8080",
            "--expose",
            "--command",
            "--",
            "httpd",
            "-f",
            "-p",
            "8080",
        )
        credential = "clusterdesk-pki-dummy"
        for action in ("create", "rotate"):
            apply(
                "issuer-credentials",
                dict(
                    action=action,
                    name=credential,
                    type="opaque",
                    values={"id": "fixture", "secret": uuid.uuid4().hex},
                ),
            )
        config = dict(
            provider="acme",
            settings=dict(
                server=url,
                email="ops@example.test",
                accountKey="trial-account",
                caBundle=base64.b64encode(args.pebble_ca.read_bytes()).decode(),
            ),
            solvers=[
                dict(
                    type="route53",
                    dnsZones=["unselected.invalid"],
                    settings=dict(
                        region="ap-southeast-2",
                        accessKey=credential + "/id",
                        secretAccessKey=credential + "/secret",
                    ),
                ),
                dict(type="httpIngress", settings=dict(ingressClass="traefik")),
            ],
        )
        apply("issuers", dict(action="create", name="pebble", config=config))
        k("wait", "--for=condition=Ready", "issuer/pebble", "--timeout=90s")
        apply(
            "change",
            dict(
                action="create",
                name="leaf",
                policy=dict(
                    issuerKind="Issuer",
                    issuerName="pebble",
                    secretName="served",
                    dnsNames=[dns],
                    rotation="Always",
                ),
            ),
        )
        uid = k("get", "certificate/leaf", "-o", "jsonpath={.metadata.uid}")
        path = "namespaces/" + ns + "/pki/certificates/leaf/trace?uid=" + uid
        kinds = set()

        def issued():
            rows = call(path)["items"]
            kinds.update(x["kind"] for x in rows)
            return any(
                x["kind"] == "CertificateRequest" and x["state"] == "Issued"
                for x in rows
            )

        until(issued, 180, "HTTP-01 issuance")
        require({"Order", "Challenge"} <= kinds, "missing ACME trace")
        k("wait", "--for=condition=Ready", "certificate/leaf", "--timeout=60s")

        def endpoint():
            return next(
                (
                    x
                    for x in call(path + "&material=1")["items"]
                    if x["kind"] == "Endpoint"
                ),
                {},
            )

        until(
            lambda: endpoint().get("state") == "Mismatch", 40, "different default leaf"
        )
        k(
            "create",
            "ingress",
            "serve",
            "--class=traefik",
            "--rule=" + dns + "/*=test-site:8080,tls=served",
        )
        until(lambda: endpoint().get("state") == "Matches", 50, "served leaf")
        require(
            "untrusted" in endpoint()["detail"], "unexpected trust in disposable root"
        )
        print(
            "Credential rotation, Route 53 admission, HTTP-01 issuance, ACME trace and served TLS comparison passed"
        )


if __name__ == "__main__":
    main()
