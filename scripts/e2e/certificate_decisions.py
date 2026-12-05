"""Exercise real manual approval on disposable K3s with auto-approval already off.

Never change the shared approver. This test requires an explicit loopback cluster
and creates its own namespaced CA. The browser operates the real local console.
"""

import argparse
import contextlib
import http.client
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import uuid
from urllib.parse import urlsplit

from sandbox import Sandbox, until
from extensions import require

ROOT = Path(__file__).resolve().parents[2]


def local_console(args, box, stack, ns, **settings):
    host = box.kube(
        "config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}"
    )
    require(urlsplit(host).hostname == "127.0.0.1", "requires disposable loopback K3s")
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    address = f"127.0.0.1:{port}"
    origin = "http://" + address
    proc = stack.enter_context(
        subprocess.Popen(
            [
                str(args.binary.resolve()),
                "-mode=local",
                "-listen=" + address,
                "-allow-writes=true",
                "-kubeconfig=" + str(args.kubeconfig.resolve()),
            ],
            env=dict(
                os.environ,
                KUBECONFIG=str(args.kubeconfig.resolve()),
                CLUSTERDESK_PKI_APPROVALS="true",
                CLUSTERDESK_PKI_ISSUER_CREDENTIALS="true",
                CLUSTERDESK_PUBLIC_URL="",
                **settings,
            ),
            stderr=subprocess.DEVNULL,
        )
    )
    stack.callback(proc.terminate)

    def call(path, body=None):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=30)
        try:
            conn.request(
                "GET" if body is None else "POST",
                "/api/v1/" + path,
                None if body is None else json.dumps(body),
                {
                    "X-ClusterDesk-Request": "1",
                    "Origin": origin,
                    "Content-Type": "application/json",
                },
            )
            response = conn.getresponse()
            result = json.loads(response.read())
            require(
                response.status in [200, 202],
                f"{path} returned {response.status} " + result.get("message", ""),
            )
            return result
        finally:
            conn.close()

    def listening():
        require(proc.poll() is None, "local console stopped")
        try:
            return call("session")
        except OSError:
            return False

    until(listening, 30, "console")

    def apply(path, body):
        target = "namespaces/" + ns + "/pki/" + path
        review = call(target, body)
        return call(
            target,
            dict(
                body,
                confirm=dict(
                    name=body["name"],
                    token=review["token"],
                    expires=review["expires"],
                ),
            ),
        )

    return origin, call, apply


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--kubeconfig", type=Path, required=True)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--openssl", default="openssl")
    args = parser.parse_args()
    box = Sandbox(args)
    require(
        urlsplit(
            box.kube(
                "config",
                "view",
                "--minify",
                "-o",
                "jsonpath={.clusters[0].cluster.server}",
            )
        ).hostname
        == "127.0.0.1",
        "requires disposable loopback K3s",
    )
    ns = "desk-pki-" + uuid.uuid4().hex[:10]
    with contextlib.ExitStack() as stack:
        folder = Path(stack.enter_context(tempfile.TemporaryDirectory()))
        uid = box.kube("create", "namespace", ns, "-o", "jsonpath={.metadata.uid}")
        stack.callback(box.delete_owned, "/api/v1/namespaces/" + ns, uid)
        origin, call, apply = local_console(args, box, stack, ns)

        def openssl(name, *args2):
            return subprocess.check_output(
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
                    str(folder / name),
                    "-subj",
                    "/CN=" + name,
                    *args2,
                ],
                stderr=subprocess.DEVNULL,
            ).decode()

        cert = openssl(
            "ca",
            "-x509",
            "-days",
            "2",
            "-addext",
            "basicConstraints=critical,CA:TRUE",
            "-addext",
            "keyUsage=critical,keyCertSign,cRLSign",
        )
        key = "clusterdesk-pki-disposable"
        apply(
            "issuer-credentials",
            dict(
                action="create",
                type="tls",
                name=key,
                values={"tls.crt": cert, "tls.key": (folder / "ca").read_text()},
            ),
        )
        apply(
            "issuers",
            dict(
                action="create",
                name="ca",
                config=dict(provider="ca", settings=dict(signingSecret=key)),
            ),
        )
        box.kube(
            "-n", ns, "wait", "--for=condition=Ready", "issuer/ca", "--timeout=50s"
        )
        for name in ["allow", "refuse"]:
            apply(
                "change",
                dict(
                    action="submit",
                    name=name,
                    csr=openssl(
                        name, "-addext", "subjectAltName=DNS:" + name + ".example.test"
                    ),
                    policy=dict(issuerKind="Issuer", issuerName="ca"),
                ),
            )

        def states():
            return {
                x["name"]: x["state"]
                for x in call("pki/requests?namespace=" + ns)["items"]
            }

        require(
            states() == {"allow": "Pending", "refuse": "Pending"},
            "requests already decided, check disposable approver",
        )
        subprocess.run(
            [
                "node",
                str(ROOT / "web/tests/certificates-live.mjs"),
                origin,
                ns,
                str(folder),
                "decisions",
            ],
            check=True,
        )
        until(
            lambda: states() == {"allow": "Issued", "refuse": "Denied"},
            45,
            "final approval and denial",
        )
        print(
            "Credential setup, reviewed signing, browser approval and denial verified"
        )


if __name__ == "__main__":
    main()
