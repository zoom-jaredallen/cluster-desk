"""Identity checks and loopback requests for disposable lab trials."""

import json
import re
import secrets
import subprocess as sp
import time
import urllib.error
import urllib.request


def require(ok, why):
    if not ok:
        raise RuntimeError(why)


def wait(label, fn, seconds=300):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        if result := fn():
            print(label, flush=True)
            return result
        time.sleep(3)
    raise TimeoutError(label)


class NamespaceTrial:
    prefix: str
    mark: str

    def __init__(self, args):
        self.args = args
        self.file = args.work / "trial.json"
        if args.stage == "setup":
            args.work.mkdir(mode=0o700, parents=True, exist_ok=False)
            self.ns = self.prefix + secrets.token_hex(6)
            self.state = {"name": self.ns, "objects": {}}
        else:
            self.state = json.loads(self.file.read_text())
            self.ns = self.state["name"]
            require(
                re.fullmatch(re.escape(self.prefix) + r"[a-f0-9]{12}", self.ns),
                "Invalid trial",
            )
            self.guard()

    def save(self):
        tmp = self.file.with_suffix(".tmp")
        tmp.write_text(json.dumps(self.state))
        tmp.replace(self.file)

    def k(self, *args, body=None):
        return sp.check_output(
            ["kubectl", "--kubeconfig", self.args.kubeconfig, "-n", self.ns, *args],
            text=True,
            timeout=360,
            stderr=sp.PIPE,
            input=json.dumps(body) if body else None,
        ).strip()

    def get(self, kind, name):
        return json.loads(self.k("get", kind, name, "-o", "json"))

    def guard(self):
        meta = self.get("namespace", self.ns)["metadata"]
        require(
            meta["uid"] == self.state["uid"]
            and meta.get("labels", {}).get(self.mark) == self.ns,
            "Trial namespace identity changed",
        )

    def remember(self, kind, name):
        obj = self.get(kind, name)
        key = kind + "/" + name
        uid = obj["metadata"]["uid"]
        require(self.state["objects"].setdefault(key, uid) == uid, "Fixture replaced")
        self.save()
        return obj

    def owned(self, kind, name):
        self.guard()
        obj = self.get(kind, name)
        require(
            self.state["objects"].get(kind + "/" + name) == obj["metadata"]["uid"],
            "Fixture identity changed",
        )
        return obj

    def delete(self, path, uid):
        self.guard()
        self.k(
            "delete",
            "--raw",
            path,
            "-f",
            "-",
            body={
                "apiVersion": "v1",
                "kind": "DeleteOptions",
                "preconditions": {"uid": uid},
            },
        )

    def api(self, path, body=None, expected=(200, 202)):
        self.guard()
        req = urllib.request.Request(
            f"http://127.0.0.1:{self.args.port}/api/v1/" + path,
            headers={"Content-Type": "application/json", "X-ClusterDesk-Request": "1"},
            data=json.dumps(body).encode() if body is not None else None,
        )
        try:
            with urllib.request.urlopen(req, timeout=45) as r:
                code, data = r.status, json.load(r)
        except urllib.error.HTTPError as e:
            code, data = e.code, json.load(e)
        require(
            code in expected,
            f"{path} HTTP {code}: " + str(data.get("message", ""))[:200],
        )
        return data

    def setup_namespace(self):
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
                    "metadata": {"name": self.ns, "labels": {self.mark: self.ns}},
                },
            )
        )["metadata"]
        self.state["uid"] = meta["uid"]
        self.save()
        for kind, name in [
            ("serviceaccount", "default"),
            ("configmap", "kube-root-ca.crt"),
        ]:
            wait(
                name,
                lambda kind=kind, name=name: self.k(
                    "get", kind, name, "--ignore-not-found", "-o", "name"
                ),
            )
            self.remember(kind, name)
        print("Created", self.ns)

    def cleanup(self):
        self.guard()
        kinds = set(
            self.k(
                "api-resources", "--namespaced", "--verbs=list", "-o", "name"
            ).split()
        )
        require(
            {
                "configmaps",
                "serviceaccounts",
                "secrets",
                "pods",
                "persistentvolumeclaims",
            }
            <= kinds,
            "Incomplete API discovery",
        )
        # Events are ephemeral controller records. Check identity even for
        # the two objects Kubernetes populated when the namespace was new.
        remaining = sorted(kinds - {"events", "events.events.k8s.io"})
        expected = {"serviceaccount/default", "configmap/kube-root-ca.crt"}
        for i in range(0, len(remaining), 15):
            names = self.k(
                "get", ",".join(remaining[i : i + 15]), "-o", "name"
            ).splitlines()
            require(
                set(names) <= expected,
                "Unexpected objects remain. Inspect the trial namespace.",
            )
        for key in expected:
            self.owned(*key.split("/"))
        self.delete("/api/v1/namespaces/" + self.ns, self.state["uid"])
        self.k("wait", "--for=delete", "namespace/" + self.ns, "--timeout=300s")
