"""Exercise Cluster Desk, Kubernetes, cert-manager and a lab Ingress controller.

Uses an explicitly selected cluster and a loopback Cluster Desk server on that
cluster. Only the disposable trial namespace is mutated. Requires a mixed lab.
"""

import argparse
import base64
import hashlib
import ipaddress
import json
import re
import secrets
import socket
import ssl
import subprocess as sp
import time
import urllib.error
import urllib.request
from pathlib import Path

from security_groups import READER

LABEL = "clusterdesk.local/network-trial"
APP = "app.kubernetes.io/name"
ARCH = "kubernetes.io/arch"


def require(ok, reason):
    if not ok:
        raise RuntimeError(reason)


def wait(label, check, timeout=160):
    end = time.monotonic() + timeout
    while True:
        result = check()
        if result:
            print(label, flush=True)
            return result
        if time.monotonic() >= end:
            raise TimeoutError(label)
        time.sleep(2)


class Trial:
    def __init__(self, args):
        self.args = args
        self.file = args.work / "identity.json"
        if args.stage == "setup":
            args.work.mkdir(parents=True, exist_ok=False)
            self.ns = "desk-route-" + secrets.token_hex(6)
            self.uid = ""
        else:
            identity = json.loads(self.file.read_text())
            self.ns = identity["name"]
            self.uid = identity["uid"]
            require(
                re.fullmatch(r"desk-route-[0-9a-f]{12}", self.ns), "Invalid trial name"
            )
            self.guard()
        self.host = self.ns + ".test"

    def k(self, *args, body=None):
        return sp.check_output(
            ["kubectl", "--kubeconfig", self.args.kubeconfig, "-n", self.ns, *args],
            text=True,
            input=json.dumps(body) if body else None,
            timeout=210,
        ).strip()

    def get(self, *args):
        return json.loads(self.k("get", *args, "-o", "json"))

    def guard(self):
        meta = self.get("namespace", self.ns)["metadata"]
        require(
            self.uid
            and meta["uid"] == self.uid
            and meta["labels"].get(LABEL) == self.ns,
            "Namespace identity changed",
        )

    def create(self, version, kind, name, spec):
        self.guard()
        self.k(
            "create",
            "-f",
            "-",
            body={
                "apiVersion": version,
                "kind": kind,
                "metadata": {
                    "name": name,
                    "namespace": self.ns,
                    "labels": {LABEL: self.ns},
                },
                "spec": spec,
            },
        )

    def workload(self, name, replicas, stateful=False):
        selector = {APP: name}
        spec = {
            "automountServiceAccountToken": False,
            "tolerations": [
                {
                    "key": "j4red4llen.com/workload",
                    "operator": "Equal",
                    "value": "virtualization",
                    "effect": "NoSchedule",
                }
            ],
            "containers": [
                {
                    "name": "web",
                    "image": READER,
                    "command": [
                        "sh",
                        "-ec",
                        'mkdir -p /tmp/site; echo "$(uname -m) $HOSTNAME" >/tmp/site/index.html; exec httpd -f -p 8080 -h /tmp/site',
                    ],
                    "ports": [{"name": "http", "containerPort": 8080}],
                    "readinessProbe": {
                        "httpGet": {"port": 8080, "path": "/"},
                        "periodSeconds": 2,
                    },
                    "securityContext": {
                        "runAsUser": 65534,
                        "runAsNonRoot": True,
                        "allowPrivilegeEscalation": False,
                        "readOnlyRootFilesystem": True,
                        "capabilities": {"drop": ["ALL"]},
                        "seccompProfile": {"type": "RuntimeDefault"},
                    },
                    "resources": {
                        "requests": {"cpu": "5m", "memory": "8Mi"},
                        "limits": {"memory": "32Mi"},
                    },
                    "volumeMounts": [{"name": "tmp", "mountPath": "/tmp"}],
                }
            ],
            "volumes": [{"name": "tmp", "emptyDir": {}}],
        }
        if not stateful:
            spec["topologySpreadConstraints"] = [
                {
                    "maxSkew": 1,
                    "minDomains": 2,
                    "topologyKey": ARCH,
                    "whenUnsatisfiable": "DoNotSchedule",
                    "labelSelector": {"matchLabels": selector},
                }
            ]
        controller = {
            "replicas": replicas,
            "selector": {"matchLabels": selector},
            "template": {"metadata": {"labels": selector}, "spec": spec},
        }
        if stateful:
            controller["serviceName"] = "workers"
        self.create(
            "apps/v1", "StatefulSet" if stateful else "Deployment", name, controller
        )

    def setup(self):
        meta = json.loads(
            self.k(
                "create",
                "-f",
                "-",
                "-o",
                "json",
                body={
                    "apiVersion": "v1",
                    "kind": "Namespace",
                    "metadata": {"name": self.ns, "labels": {LABEL: self.ns}},
                },
            )
        )["metadata"]
        self.uid = meta["uid"]
        self.file.write_text(json.dumps({"name": self.ns, "uid": self.uid}))
        print("Trial", self.ns, flush=True)
        self.workload("web", 2)
        self.workload("workers", 1, True)
        self.create("cert-manager.io/v1", "Issuer", "bootstrap", {"selfSigned": {}})
        self.create(
            "cert-manager.io/v1",
            "Certificate",
            "root",
            {
                "isCA": True,
                "commonName": self.ns,
                "secretName": "trial-ca",
                "issuerRef": {"name": "bootstrap"},
            },
        )
        self.k("wait", "--for=condition=Ready", "certificate/root", "--timeout=120s")
        self.create(
            "cert-manager.io/v1",
            "Issuer",
            "private",
            {"ca": {"secretName": "trial-ca"}},
        )
        self.create(
            "cert-manager.io/v1",
            "Issuer",
            "unavailable",
            {"ca": {"secretName": "missing-ca"}},
        )
        self.k("wait", "--for=condition=Ready", "issuer/private", "--timeout=120s")
        ca = self.k("get", "secret", "trial-ca", "-o", r"jsonpath={.data.tls\.crt}")
        (self.args.work / "ca.pem").write_bytes(base64.b64decode(ca, validate=True))
        for target in ["deployment/web", "statefulset/workers"]:
            self.k("rollout", "status", target, "--timeout=150s")
        print(self.k("get", "pods", "-o", "wide"), flush=True)

    def api(self, path, method="GET", body=None, expect=200):
        if method != "GET":
            self.guard()
        request = urllib.request.Request(
            f"http://127.0.0.1:{self.args.port}/api/v1/namespaces/{self.ns}/{path}",
            method=method,
            headers={"Content-Type": "application/json", "X-ClusterDesk-Request": "1"},
            data=json.dumps(body).encode() if body is not None else None,
        )
        try:
            with urllib.request.urlopen(request, timeout=40) as r:
                code, data = r.status, json.load(r)
        except urllib.error.HTTPError as e:
            code, data = e.code, json.load(e)
        require(
            code == expect,
            f"{method} {path}: {code}, expected {expect}. "
            + str(data.get("message", ""))[:220],
        )
        return data

    def reviewed(self, path, method, body):
        r = self.api(path, method, body)
        confirmation = {
            "token": r["token"],
            "expires": r["expires"],
            "confirmName": body["name"],
        }
        return self.api(path, method, {**body, **confirmation})

    def publish(self, kind, name):
        targets = self.api("load-balancer-targets")["items"]
        t = next(t for t in targets if t["kind"] == kind and t["name"] == name)
        require(not t.get("reason"), t.get("reason"))
        body = {
            "name": name,
            "target": t,
            "type": "ClusterIP",
            "ports": [
                {"name": "http", "protocol": "TCP", "port": 80, "target": "8080"}
            ],
        }
        self.reviewed("load-balancers", "POST", body)
        n = 2 if name == "web" else 1
        wait(
            name + " endpoints ready",
            lambda: self.api("load-balancers/" + name)["ready"] == n,
        )

    def services(self):
        self.publish("Deployment", "web")
        self.publish("StatefulSet", "workers")

    def issue(self):
        body = {
            "name": "leaf",
            "dnsNames": [self.host],
            "issuerKind": "Issuer",
            "issuerName": "private",
        }
        preview = self.api("certificates", "POST", body)
        require(preview["state"] == "review", "No issuance review")
        confirm = {
            "name": "leaf",
            "secretName": preview["certificate"]["secretName"],
            "expires": preview["expires"],
            "token": preview["token"],
        }
        self.api("certificates", "POST", {**body, "confirm": confirm}, expect=202)
        self.k("wait", "--for=condition=Ready", "certificate/leaf", "--timeout=120s")
        print("Private certificate issued", flush=True)

    def routes(self):
        for name, host, tls in [
            ("plain", "http." + self.host, {}),
            ("secure", self.host, {"certificate": "leaf"}),
        ]:
            body = dict(
                name=name,
                host=host,
                path="/",
                pathType="Prefix",
                className=self.args.class_name,
                service="web",
                port=80,
                **tls,
            )
            self.reviewed("ingresses", "POST", body)
            print("Published", name, flush=True)

    def context(self):
        return ssl.create_default_context(cafile=str(self.args.work / "ca.pem"))

    def fingerprint(self, host=None):
        with (
            socket.create_connection((str(self.args.address), 443), timeout=5) as sock,
            self.context().wrap_socket(sock, server_hostname=host or self.host) as conn,
        ):
            return hashlib.sha256(conn.getpeercert(binary_form=True)).hexdigest()

    def leaf(self):
        secret = self.get("certificate", "leaf")["spec"]["secretName"]
        public = self.k("get", "secret", secret, "-o", r"jsonpath={.data.tls\.crt}")
        pem = (
            base64.b64decode(public, validate=True)
            .decode()
            .split("-----END CERTIFICATE-----")[0]
            + "-----END CERTIFICATE-----"
        )
        return hashlib.sha256(ssl.PEM_cert_to_DER_cert(pem)).hexdigest()

    def probe(self, tls=True):
        host, port, scheme = (
            (self.host, 443, "https") if tls else ("http." + self.host, 80, "http")
        )
        args = [
            "curl",
            "--noproxy",
            "*",
            "-sS",
            "--max-time",
            "6",
            "--resolve",
            f"{host}:{port}:{self.args.address}",
            "-w",
            "\\n%{http_code}",
        ]
        if tls:
            args += ["--cacert", str(self.args.work / "ca.pem")]
        result = sp.check_output([*args, scheme + "://" + host + "/"], text=True)
        body, status = result.rsplit("\n", 1)
        return int(status), body.strip()

    def samples(self, tls=True):
        pods = self.get("pods", "-l", APP + "=web")["items"]
        expected = {
            p["metadata"]["name"]
            for p in pods
            if not p["metadata"].get("deletionTimestamp")
        }
        require(len(expected) == 2, "Need two live web replicas")
        replies = {}
        for _ in range(48):
            status, body = self.probe(tls)
            require(status == 200, "Unexpected HTTP status " + str(status))
            arch, name = body.split()
            require(name in expected, "Foreign backend")
            replies[name] = arch
            if set(replies) == expected:
                break
        require(set(replies.values()) == {"aarch64", "x86_64"}, "Missing architecture")
        print("HTTPS" if tls else "HTTP", sorted(replies.values()), flush=True)

    def verify(self):
        require(self.args.address, "Supply the approved ingress address")
        expected = self.leaf()

        def serving():
            try:
                return self.fingerprint() == expected
            except (ssl.SSLError, OSError):
                return False

        wait("Served certificate matches the issued leaf", serving)
        # Changing SNI alone may select an unrelated default certificate.
        # Check both names against the same trusted, actually served leaf.
        with (
            socket.create_connection((str(self.args.address), 443), timeout=5) as sock,
            self.context().wrap_socket(sock, server_hostname=self.host) as conn,
        ):
            der = conn.getpeercert(binary_form=True)
        require(hashlib.sha256(der).hexdigest() == expected, "Served leaf changed")

        def verify_name(host):
            return sp.run(
                [
                    "openssl",
                    "verify",
                    "-CAfile",
                    str(self.args.work / "ca.pem"),
                    "-verify_hostname",
                    host,
                ],
                check=False,
                input=ssl.DER_cert_to_PEM_cert(der),
                capture_output=True,
                text=True,
                timeout=10,
            )

        require(
            verify_name(self.host).returncode == 0,
            "Use OpenSSL 3 to check the trusted leaf",
        )
        mismatch = verify_name("wrong." + self.host)
        require(
            mismatch.returncode != 0
            and "hostname mismatch" in (mismatch.stdout + mismatch.stderr).lower(),
            "Expected hostname mismatch on the same trusted leaf",
        )
        try:
            self.fingerprint("wrong." + self.host)
        except ssl.SSLCertVerificationError:
            pass
        else:
            raise RuntimeError("Wrong hostname accepted")
        # EndpointSlice readiness can precede the controller reloading both routers.
        for tls in (False, True):
            wait("Route accepting requests", lambda tls=tls: self.probe(tls)[0] == 200)
        self.samples(False)
        self.samples()

    def reject(self):
        # Use a separate name so a collision cannot mask a failed safety check.
        self.api(
            "certificates",
            "POST",
            {
                "name": "negative",
                "dnsNames": [self.host],
                "issuerKind": "Issuer",
                "issuerName": "unavailable",
            },
            expect=409,
        )
        route = {
            "name": "negative",
            "host": "other." + self.host,
            "path": "/",
            "pathType": "Prefix",
            "className": self.args.class_name,
            "service": "web",
            "port": 80,
        }
        self.api("ingresses", "POST", dict(route, host=self.host), expect=409)
        self.api("ingresses", "POST", dict(route, certificate="leaf"), expect=422)
        preview = self.api("ingresses", "POST", route)
        self.guard()
        self.k(
            "annotate",
            "service",
            "web",
            "clusterdesk.local/trial-revision=" + secrets.token_hex(4),
            "--overwrite",
        )
        self.api(
            "ingresses",
            "POST",
            dict(
                route,
                token=preview["token"],
                expires=preview["expires"],
                confirmName=route["name"],
            ),
            expect=409,
        )
        for resource in ("certificate", "ingress"):
            require(
                not self.k(
                    "get", resource, "negative", "--ignore-not-found", "-o", "name"
                ),
                "Rejected object persisted",
            )
        print(
            "Unready issuer, duplicate host, mismatched DNS name and stale Service review rejected",
            flush=True,
        )

    def renew(self):
        self.verify()
        old = self.fingerprint()
        self.guard()
        sp.run(
            [
                self.args.cmctl,
                "renew",
                "leaf",
                "-n",
                self.ns,
                "--kubeconfig",
                self.args.kubeconfig,
            ],
            check=True,
            timeout=50,
        )
        wait("New leaf issued", lambda: self.leaf() != old)
        self.verify()

    def scale(self):
        self.verify()
        uid = self.api("load-balancers/web")["uid"]
        old = {
            p["metadata"]["uid"] for p in self.get("pods", "-l", APP + "=web")["items"]
        }
        for n in (0, 2):
            self.guard()
            self.k("scale", "deployment/web", "--replicas=" + str(n))

            def converged(n=n):
                row = self.api("load-balancers/web")
                require(
                    row["uid"] == uid and row["managed"],
                    "Service identity or management changed",
                )
                return row["known"] and row["ready"] == n and row["total"] == n

            wait("Ready backends " + str(n), converged)
            if not n:
                wait(
                    "No healthy response at zero",
                    lambda: self.probe()[0] in (404, 502, 503, 504),
                )
        new = {
            p["metadata"]["uid"]
            for p in self.get("pods", "-l", APP + "=web")["items"]
            if not p["metadata"].get("deletionTimestamp")
        }
        require(old.isdisjoint(new), "Expected replacement pods")
        self.verify()

    def policy(self):
        self.verify()
        self.create(
            "networking.k8s.io/v1",
            "NetworkPolicy",
            "deny-web",
            {"podSelector": {"matchLabels": {APP: "web"}}, "policyTypes": ["Ingress"]},
        )
        try:

            def denied():
                try:
                    return self.probe()[0] in (502, 503, 504)
                except sp.CalledProcessError as e:
                    return e.returncode == 28

            wait("Ingress traffic blocked", denied)
            require(denied(), "Block was transient")
            require(self.fingerprint() == self.leaf(), "TLS control failed")
        finally:
            self.guard()
            self.k("delete", "networkpolicy", "deny-web")
        wait("Ingress traffic restored", lambda: self.probe()[0] == 200)
        self.verify()

    def withdraw(self):
        for kind, names in [
            ("ingresses", ["plain", "secure"]),
            ("load-balancers", ["web", "workers"]),
        ]:
            for name in names:
                path = kind + "/" + name
                row = self.api(path)
                self.reviewed(
                    path,
                    "DELETE",
                    {"name": name, "uid": row["uid"], "version": row["version"]},
                )
                resource = "ingress" if kind == "ingresses" else "service"
                self.k("wait", "--for=delete", resource + "/" + name, "--timeout=90s")
        self.k("rollout", "status", "deployment/web", "--timeout=60s")
        self.k("rollout", "status", "statefulset/workers", "--timeout=60s")
        print("Routes withdrawn, both controllers healthy", flush=True)

    def cleanup(self):
        self.guard()
        for resource in ("ingress", "service"):
            require(
                not self.get(resource)["items"], "Withdraw routes and Services first"
            )
        self.k(
            "delete",
            "--raw",
            "/api/v1/namespaces/" + self.ns,
            "-f",
            "-",
            body={
                "apiVersion": "v1",
                "kind": "DeleteOptions",
                "preconditions": {"uid": self.uid},
            },
        )
        self.k("wait", "--for=delete", "namespace/" + self.ns, "--timeout=180s")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument(
        "stage",
        choices=[
            "setup",
            "services",
            "issue",
            "routes",
            "verify",
            "reject",
            "renew",
            "scale",
            "policy",
            "withdraw",
            "cleanup",
        ],
    )
    p.add_argument("--work", required=True, type=Path)
    p.add_argument("--kubeconfig", required=True)
    p.add_argument("--port", type=int, default=18811)
    p.add_argument("--address", type=ipaddress.IPv4Address)
    p.add_argument("--class-name", default="traefik")
    p.add_argument("--cmctl", default="cmctl")
    args = p.parse_args()
    getattr(Trial(args), args.stage)()


if __name__ == "__main__":
    main()
