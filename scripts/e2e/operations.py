"""Rehearse TLS rotation and point-in-time history recovery on a disposable release."""
import argparse
import base64
import contextlib
import http.client
import json
from pathlib import Path
import re
import ssl
import subprocess
import tempfile
import uuid

from milestones import Lab, require

SNAP = "snapshot.storage.k8s.io/v1"


def check_classes(storage, snapshot):
    require(storage.get("reclaimPolicy", "Delete") == snapshot.get("deletionPolicy") == "Delete"
            and storage.get("provisioner") and storage["provisioner"] == snapshot.get("driver"),
            "choose matching Delete storage and snapshot classes")


def check_history(items, expected):
    require([row["requestId"] for row in items] == expected and all(expected)
            and all(row["status"] == 403 for row in items), "unexpected activity after recovery")


def values(ns, name, claim):
    peer = dict(namespaceSelector=dict(matchLabels={"kubernetes.io/metadata.name": ns}),
                podSelector=dict(matchLabels={"desk-test-peer": name}))
    return dict(allowWrites=False, tls=dict(secretName=name + "-server"),
                managed=dict(enabled=True, roles={"observer": "viewer"}, writeNamespaces=[ns],
                             clientCertificateSecret=name + "-peer", activityClaim=claim),
                networkPolicy=dict(enabled=True, allowedPeers=[peer]),
                env=[dict(name="CLUSTERDESK_PUBLIC_URL", value="https://localhost")])


def certificates(directory, generation, peer):
    # Only the serving key goes into the cluster. The simulated ingress stays local.
    stem = ("peer" if peer else "server") + str(generation)
    cert, key = directory / (stem + ".crt"), directory / (stem + ".key")
    config = directory / "openssl.cnf"
    config.write_text("[req]\ndistinguished_name=dn\nx509_extensions=leaf\n[dn]\n"
                      "[leaf]\nsubjectAltName=IP:127.0.0.1\nbasicConstraints=critical,CA:FALSE\n"
                      "extendedKeyUsage=" + ("clientAuth" if peer else "serverAuth") + "\n")
    subprocess.run(["openssl", "req", "-new", "-x509", "-newkey", "rsa:2048", "-nodes",
                    "-days", "1", "-config", str(config), "-subj", "/CN=" + stem,
                    "-keyout", str(key), "-out", str(cert)], check=True, stderr=subprocess.PIPE)
    files = {"tls.crt": cert} if peer else {"tls.crt": cert, "tls.key": key}
    return {k: base64.b64encode(v.read_bytes()).decode() for k, v in files.items()}


class Rehearsal(Lab):
    def helm(self, *args, config=None):
        cmd = ["helm", "--kubeconfig", str(self.args.kubeconfig), "-n", self.args.namespace, *args]
        if config:
            cmd += ["-f", str(self.args.values), "-f", "-", "--atomic"]
        subprocess.run(cmd + ["--wait", "--timeout", "6m"], check=True,
                       input=json.dumps(config) if config else "", text=True, stdout=subprocess.PIPE)

    def resource(self, kind, name, **fields):
        version, plural = {"Secret": ("v1", "secrets"), "PersistentVolumeClaim": ("v1", "persistentvolumeclaims"),
                           "VolumeSnapshot": (SNAP, "volumesnapshots")}[kind]
        ns = self.args.namespace
        manifest = dict(apiVersion=version, kind=kind, metadata=dict(name=name, namespace=ns), **fields)
        created = json.loads(self.kube("create", "-f", "-", "-o", "json", manifest=manifest))
        uid = created["metadata"]["uid"]
        prefix = "/api/v1" if version == "v1" else "/apis/" + version
        self.resources.callback(self.delete_owned, f"{prefix}/namespaces/{ns}/{plural}/{name}", uid)
        print("Created", kind, name, uid, flush=True)
        return uid

    def rotate(self, name, uid, data):
        current = self.owned("secret", name, uid)
        current["data"] = data
        self.kube("replace", "-f", "-", manifest=current)

    @contextlib.contextmanager
    def connection(self):
        with tempfile.TemporaryFile() as log, subprocess.Popen(
                self.prefix + ["-n", self.args.namespace, "port-forward", "--address", "127.0.0.1",
                               "svc/" + self.name, ":8080"], stdout=log, stderr=log) as proc:
            try:
                def listening():
                    require(proc.poll() is None, "port forward stopped")
                    log.seek(0)
                    return re.search(rb"Forwarding from 127\.0\.0\.1:(\d+)", log.read())
                self.port = int(self.wait("port forward", listening, 30).group(1))
                yield
            finally:
                proc.terminate()
                proc.wait(timeout=15)

    def request(self, path, generation=2, old_peer=False, method="GET"):
        ctx = ssl.create_default_context(cafile=str(self.directory / f"server{generation}.crt"))
        peer = "peer1" if old_peer else "peer2"
        ctx.load_cert_chain(self.directory / (peer + ".crt"), self.directory / (peer + ".key"))
        conn = http.client.HTTPSConnection("127.0.0.1", self.port, context=ctx, timeout=8)
        try:
            conn.request(method, path, headers={"Host": "localhost", "X-ClusterDesk-User": "observer", "X-ClusterDesk-Request": "1"})
            r = conn.getresponse()
            return r.status, r.getheader("X-Request-ID"), r.read()
        finally:
            conn.close()

    def rotated(self):
        try:
            return (self.request("/readyz")[0] == 200 and self.request("/api/v1/session")[0] == 200
                    and self.request("/api/v1/session", old_peer=True)[0] == 401)
        except (OSError, http.client.HTTPException):
            return False

    def marker(self):
        path = f"/api/v1/namespaces/{self.args.namespace}/vms/{self.name}/start"
        status, identity, _ = self.request(path, method="POST")
        require(status == 403 and identity, "expected an audited read-only denial")
        return identity

    def history(self, expected):
        status, _, body = self.request("/api/v1/activity")
        require(status == 200, "cannot read test activity")
        check_history(json.loads(body)["items"], expected)

    def pods(self):
        return json.loads(self.kube("get", "pods", "-l", "app.kubernetes.io/instance=" + self.name,
                                    "-o", "json"))["items"]

    def running_identity(self):
        pods = self.pods()
        require(len(pods) == 1, "expected one test replica")
        pod = pods[0]
        containers = pod["status"]["containerStatuses"]
        require(len(containers) == 1 and containers[0]["ready"], "test server is not ready")
        return pod["metadata"]["uid"], containers[0]["containerID"], containers[0]["restartCount"]

    def scale(self, count):
        deploy = self.owned("deployment", self.name, self.uid)
        self.kube("scale", "deployment/" + self.name, "--replicas=" + str(count),
                  "--resource-version=" + deploy["metadata"]["resourceVersion"])
        if count:
            self.wait("restarted writer", lambda: self.owned("deployment", self.name, self.uid)
                      .get("status", {}).get("readyReplicas") == 1)
        else:
            self.wait("quiesced writer", lambda: not self.pods())

    def uninstall(self):
        require(self.owned("deployment", self.name, self.uid), "release changed")
        self.helm("uninstall", self.name)

    def run(self):
        ns = self.args.namespace
        name = self.name = "desk-ops-" + uuid.uuid4().hex[:10]
        check_classes(self.get("storageclass", self.args.storage_class),
                      self.get("volumesnapshotclass", self.args.snapshot_class))
        claim = dict(storageClassName=self.args.storage_class, accessModes=["ReadWriteOnce"],
                     resources=dict(requests=dict(storage="1Gi")), volumeMode="Filesystem")
        with tempfile.TemporaryDirectory() as directory, contextlib.ExitStack() as resources, contextlib.ExitStack() as release:
            self.directory, self.resources = Path(directory), resources
            pins = {}
            for peer in (False, True):
                key = name + ("-peer" if peer else "-server")
                pins[key] = self.resource("Secret", key, type="Opaque" if peer else "kubernetes.io/tls",
                                          data=certificates(self.directory, 1, peer))
            original = self.resource("PersistentVolumeClaim", name, spec=claim)
            self.helm("install", name, str(self.args.chart), config=values(ns, name, name))
            self.uid = self.get("deployment", name)["metadata"]["uid"]
            release.callback(self.uninstall)
            pod = self.running_identity()
            with self.connection():
                require(self.request("/api/v1/session", 1, True)[0] == 200, "initial TLS failed")
                for key, uid in pins.items():
                    self.rotate(key, uid, certificates(self.directory, 2, key.endswith("-peer")))
                self.wait("both certificate projections and retired peer rejection", self.rotated)
                require(self.running_identity() == pod, "server restarted during rotation")
                print("PASS serving and ingress certificate rotation on the same pod", flush=True)
                first = self.marker()
                self.history([first])
            self.scale(0)
            require(self.owned("pvc", name, original), "original claim disappeared")
            snapshot = self.resource("VolumeSnapshot", name, spec=dict(volumeSnapshotClassName=self.args.snapshot_class,
                                       source=dict(persistentVolumeClaimName=name)))
            self.wait("ready history snapshot", lambda: self.owned("volumesnapshot", name, snapshot)
                      .get("status", {}).get("readyToUse"))
            self.scale(1)
            with self.connection():
                self.history([first])
                second = self.marker()
                require(second != first, "duplicate activity identity")
                self.history([second, first])
            self.scale(0)
            restored = name + "-restored"
            self.resource("PersistentVolumeClaim", restored, spec=dict(claim, dataSource=dict(
                apiGroup="snapshot.storage.k8s.io", kind="VolumeSnapshot", name=name)))
            self.helm("upgrade", name, str(self.args.chart), config=values(ns, name, restored))
            volumes = self.pods()[0]["spec"]["volumes"]
            require(any(v.get("persistentVolumeClaim", {}).get("claimName") == restored for v in volumes),
                    "the replacement pod did not mount the restored claim")
            with self.connection():
                self.history([first])
                self.history([self.marker(), first])
            print("PASS restart, snapshot recovery to a separate claim and subsequent writes", flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    for key in ("kubeconfig", "chart", "values"):
        p.add_argument("--" + key, type=Path, required=True)
    for key in ("namespace", "storage-class", "snapshot-class"):
        p.add_argument("--" + key, required=True)
    args = p.parse_args()
    if args.namespace == "default" or args.namespace.startswith("kube-"):
        p.error("use a dedicated test namespace")
    args.timeout = 360
    Rehearsal(args).run()
