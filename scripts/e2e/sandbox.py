"""Helpers for qualification against an explicitly selected disposable cluster."""
import argparse
import contextlib
import http.client
import json
import os
import pathlib
import re
import ssl
import subprocess
import time
import uuid
from urllib.parse import urlsplit


def parser(description):
    cli = argparse.ArgumentParser(description=description)
    cli.add_argument("--kubeconfig", required=True, type=pathlib.Path)
    cli.add_argument("--app-namespace", default="desk-qualification")
    cli.add_argument("--release", default="cluster-desk")
    return cli


def ingress_options(cli):
    cli.add_argument("--ingress-url", help="trusted HTTPS origin for this sandbox's Cluster Desk service")
    cli.add_argument("--ingress-ca", type=pathlib.Path, help="PEM CA for a private HTTPS ingress")


class UnexpectedStatus(RuntimeError):
    def __init__(self, method, path, expected, status, body):
        self.status = status
        detail = f": {body[:500]!r}" if body else ""
        super().__init__(f"{method} {path}: expected {expected}, got {status}{detail}")


class Sandbox:
    def __init__(self, args):
        if not args.kubeconfig.is_file():
            raise ValueError("provide a dedicated kubeconfig file")
        self.args = args
        self.prefix = ["kubectl", "--kubeconfig", str(args.kubeconfig.resolve())]
        self.port = None
        self.ingress = None
        ca = getattr(args, "ingress_ca", None)
        if getattr(args, "ingress_url", None):
            url = urlsplit(args.ingress_url)
            if (url.scheme != "https" or not url.hostname or url.username is not None
                    or url.path not in ("", "/") or url.query or url.fragment):
                raise ValueError("--ingress-url must be an HTTPS origin without credentials or a path")
            self.ingress = (url.hostname, url.port, ssl.create_default_context(cafile=ca))
        elif ca:
            raise ValueError("--ingress-ca requires --ingress-url")

    def kube(self, *args, manifest=None):
        proc = subprocess.run(self.prefix + list(args), check=True,
                              input=json.dumps(manifest) if manifest is not None else None,
                              text=True, stdout=subprocess.PIPE)
        return proc.stdout.strip()

    def delete_owned(self, resource_path, uid):
        """Use an atomic Kubernetes UID precondition for cleanup in shared namespaces."""
        if not uid:
            raise ValueError("cleanup requires a resource UID")
        self.kube("delete", "--raw=" + resource_path, "-f", "-", manifest={
            "apiVersion": "v1", "kind": "DeleteOptions", "preconditions": {"uid": uid},
            "propagationPolicy": "Foreground",
        })

    def create(self, manifest, ns=None):
        args = ["-n", ns] if ns else []
        self.kube(*args, "create", "-f", "-", manifest=manifest)

    @contextlib.contextmanager
    def namespace(self, keep=False):
        name = "desk-e2e-" + uuid.uuid4().hex[:10]
        self.kube("create", "namespace", name)
        print("Fixture namespace " + name, flush=True)
        try:
            yield name
        finally:
            if not keep:
                self.kube("delete", "namespace", name, "--wait=false")

    @contextlib.contextmanager
    def forward(self):
        if self.ingress:
            yield
            return
        args = ["-n", self.args.app_namespace, "port-forward", "--address=127.0.0.1",
                "service/" + self.args.release, ":8080"]
        with subprocess.Popen(self.prefix + args, stdout=subprocess.PIPE, stderr=None,
                              text=True) as proc:
            try:
                line = proc.stdout.readline()
                port = re.search(r"Forwarding from 127\.0\.0\.1:(\d+) ->", line)
                if not port:
                    raise RuntimeError("Could not forward Cluster Desk service: " + line)
                self.port = int(port[1])
                yield
            finally:
                proc.terminate()
                self.port = None

    def connection(self, timeout):
        if self.ingress:
            host, port, context = self.ingress
            return http.client.HTTPSConnection(host, port, context=context, timeout=timeout, blocksize=256*1024)
        return http.client.HTTPConnection("127.0.0.1", self.port, timeout=timeout, blocksize=256*1024)

    def request(self, token, method, path, data=None, expected=200, timeout=30, headers=None, include_error_body=True):
        conn = self.connection(timeout)
        headers = {"X-ClusterDesk-Request": "1", **(headers or {})}
        if token:
            headers["Authorization"] = "Bearer " + token
        if isinstance(data, dict):
            data = json.dumps(data).encode()
            headers["Content-Type"] = "application/json"
        elif data is not None:
            headers["Content-Type"] = "application/octet-stream"
            headers["Content-Length"] = str(os.fstat(data.fileno()).st_size)
        try:
            conn.request(method, path, data, headers)
            resp = conn.getresponse()
            body = resp.read()
            if resp.status != expected:
                raise UnexpectedStatus(method, path, expected, resp.status, body if include_error_body else None)
            return json.loads(body) if body else None
        finally:
            conn.close()

    def identity(self, ns, resources):
        self.kube("-n", ns, "create", "serviceaccount", "operator")
        self.create({"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "Role",
                     "metadata": {"name": "operator"}, "rules": resources}, ns)
        self.kube("-n", ns, "create", "rolebinding", "operator", "--role=operator",
                  "--serviceaccount=" + ns + ":operator")
        return self.kube("-n", ns, "create", "token", "operator", "--duration=30m")


def until(test, timeout, label):
    deadline = time.monotonic() + timeout
    while True:
        value = test()
        if value:
            return value
        if time.monotonic() >= deadline:
            raise RuntimeError("Timed out waiting for " + label)
        time.sleep(1)
