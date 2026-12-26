"""Opt-in F3 qualification against an isolated fixture on the mixed K3s lab.

Start the candidate with a dedicated kubeconfig for k3s-lab, -mode local,
-listen 127.0.0.1:<port> and -allow-writes. Supply an independently resolved
BusyBox 1.36.1 multi-architecture digest and the unmodified registry index.
The default run uses one RWO claim per architecture. --shared-class adds a
separate two-replica ARM64 run against disposable Longhorn RWX storage.
"""
import argparse
import hashlib
import http.client
import json
import re
import secrets
import signal
import subprocess
import time
from contextlib import ExitStack
from pathlib import Path

SERVER = "https://192.168.50.200:6443"
MARK = "fixture.clusterdesk.local/image-deployment"
SELECTOR = "clusterdesk.local/workload"
OPERATION = "clusterdesk.local/image-operation"
AMD64_TAINT = {"key": "j4red4llen.com/workload", "value": "virtualization", "effect": "NoSchedule"}
DIGEST = re.compile(r"sha256:[0-9a-f]{64}")
APP = "fixture-http"
BINDER = "bind-fixture-claim"
HTTP_PORT = 8080
WORKLOAD = """
if [ ! -s /data/index.html ]; then
    tmp=$(mktemp /data/.marker.XXXXXX)
    nonce=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
    printf '%s:%s\n' "$FIXTURE_MARKER" "$nonce" > "$tmp"
    chmod 644 "$tmp"
    ln "$tmp" /data/index.html || test -s /data/index.html
    rm "$tmp"
fi
exec httpd -f -p 8080 -h /data -u 10001:10001
"""


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def verify_index(image, raw):
    repo, _, digest = image.partition("@")
    require(repo == "docker.io/library/busybox" and DIGEST.fullmatch(digest),
            "Use the approved docker.io/library/busybox image pinned by digest")
    require(len(raw) <= 2 << 20 and digest == "sha256:" + hashlib.sha256(raw).hexdigest(),
            "The raw registry index digest does not match the pinned image")
    index = json.loads(raw)
    require(index.get("schemaVersion") == 2 and index.get("mediaType") in {
        "application/vnd.oci.image.index.v1+json",
        "application/vnd.docker.distribution.manifest.list.v2+json",
    }, "Expected an OCI index or Docker manifest list")
    platforms = {
        row.get("platform", {}).get("architecture")
        for row in index.get("manifests", [])
        if row.get("platform", {}).get("os") == "linux"
        and DIGEST.fullmatch(row.get("digest", ""))
    }
    for arch in ("arm64", "amd64"):
        require(arch in platforms, f"Missing Linux {arch} image in the verified index")


def wait_for(check, label, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        value = check()
        if value:
            return value
        if time.monotonic() >= deadline:
            raise RuntimeError(f"Timed out waiting for {label}")
        time.sleep(2)


def metadata(obj):
    return (obj or {}).get("metadata", {})


def owned_by(child, parent, kind, controller=False):
    owner = metadata(parent)
    return bool(owner.get("uid")) and any(
        ref.get("kind") == kind and ref.get("uid") == owner["uid"]
        and ref.get("name") == owner.get("name") and (not controller or ref.get("controller") is True)
        for ref in metadata(child).get("ownerReferences", [])
    )


def eligible(node, arch):
    labels = metadata(node).get("labels", {})
    roles = "node-role.kubernetes.io/"
    spec = node.get("spec", {})
    conditions = {c["type"]: c["status"] for c in node.get("status", {}).get("conditions", [])}
    taints = [t for t in spec.get("taints", []) if t["effect"] in {"NoSchedule", "NoExecute"}]
    return (labels.get("kubernetes.io/os") == "linux" and labels.get("kubernetes.io/arch") == arch
            and labels.get("kubernetes.io/hostname") and metadata(node).get("uid")
            and not any(roles + role in labels for role in ("control-plane", "master"))
            and (arch == "amd64" or roles + "project-runtime" in labels)
            and not spec.get("unschedulable") and conditions.get("Ready") == "True"
            and all(conditions.get(key) == "False" for key in ("DiskPressure", "MemoryPressure", "PIDPressure"))
            and all(arch == "amd64" and AMD64_TAINT.items() <= t.items() for t in taints))


def verify_volume(volume, claim, node, shared):
    spec = volume["spec"]
    ref = spec.get("claimRef", {})
    require(all(ref.get(k) == metadata(claim).get(k) for k in ("name", "namespace", "uid"))
            and metadata(volume).get("uid") and spec.get("persistentVolumeReclaimPolicy") == "Delete"
            and spec.get("storageClassName") == claim["spec"].get("storageClassName"),
            "Bound volume ownership or reclaim policy changed")
    if shared:
        require(spec.get("csi", {}).get("driver") == "driver.longhorn.io"
                and "ReadWriteMany" in spec.get("accessModes", []),
                "Expected a Longhorn RWX filesystem")
        return
    # Every OR term must restrict placement to the binding worker.
    labels = metadata(node)["labels"]
    terms = spec.get("nodeAffinity", {}).get("required", {}).get("nodeSelectorTerms", [])
    require(terms and all(any(
        expr.get("key") == "kubernetes.io/hostname" and expr.get("operator") == "In"
        and expr.get("values") == [labels["kubernetes.io/hostname"]]
        for expr in term.get("matchExpressions", [])
    ) for term in terms), "Local-path volume is not pinned to the intended worker")


class Lab:
    def __init__(self, options):
        self.options = options
        self.kubectl = ["kubectl", "--context", options.context, "--request-timeout=20s"]

    def k(self, *args, body=None, check=True):
        try:
            result = subprocess.run(
                self.kubectl + list(args), capture_output=True, text=True,
                input=json.dumps(body) if body is not None else None, timeout=30,
            )
        except subprocess.TimeoutExpired:
            raise RuntimeError(f"kubectl {args[0]} timed out") from None
        if not check:
            return result
        require(result.returncode == 0, f"kubectl {args[0]} failed for the fixture")
        return result.stdout.strip()

    def get(self, resource, *args, missing=False):
        flags = ["--ignore-not-found"] if missing else []
        raw = self.k("get", resource, *args, *flags, "-o", "json")
        return json.loads(raw) if raw else None

    def create(self, kind, name, ns=None, **fields):
        meta = {"name": name, "labels": {MARK: ns or name}}
        if ns:
            meta["namespace"] = ns
        return json.loads(self.k("create", "-f", "-", "-o", "json", body={
            "apiVersion": "v1", "kind": kind, "metadata": meta, **fields,
        }))

    def delete(self, path, uid):
        require(uid, "Deletion requires a verified UID")
        self.k("delete", "--raw", path, "-f", "-", body={
            "apiVersion": "v1", "kind": "DeleteOptions", "preconditions": {"uid": uid},
        })

    def api(self, path, body=None, expected=200):
        conn = http.client.HTTPConnection("127.0.0.1", self.options.port, timeout=35)
        method = "GET" if body is None else "POST"
        try:
            conn.request(method, "/api/v1" + path, json.dumps(body) if body is not None else None,
                         {"Content-Type": "application/json", "X-ClusterDesk-Request": "1"})
            response = conn.getresponse()
            require(response.status == expected,
                    f"Candidate {method} {path.rsplit('/', 1)[-1]} returned HTTP {response.status}, expected {expected}")
            raw = response.read(1 << 20)
            return json.loads(raw) if expected == 200 else None
        finally:
            conn.close()

    def check_target(self):
        require(self.options.context == "k3s-lab" and self.options.expect_server == SERVER,
                "Explicitly select the authorized k3s-lab API server")
        server = self.k("config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}")
        require(server == SERVER, "Unexpected Kubernetes API server")
        self.kubectl += ["--server", SERVER]
        session = self.api("/session")
        require(session.get("mode") == "local" and session.get("authenticated") is True
                and session.get("writable") is True, "Use a writable loopback candidate in local mode")

    def check_storage(self, name, arch, shared):
        storage = self.get("storageclass", name, missing=True) or {}
        if shared:
            provisioner = "driver.longhorn.io"
        elif arch == "amd64" and name != "local-path":
            provisioner = "j4red4llen.com/x86-local-path"
        else:
            provisioner = "rancher.io/local-path"
        binding = "Immediate" if shared else "WaitForFirstConsumer"
        require(storage.get("provisioner") == provisioner and storage.get("reclaimPolicy") == "Delete"
                and storage.get("volumeBindingMode", "Immediate") == binding,
                f"StorageClass {name} must support {provisioner}, {binding} and Delete reclamation")


def safe_defaults(image, replicas):
    probe = {"path": "/", "port": HTTP_PORT, "periodSeconds": 2, "initialDelaySeconds": 0}
    return {
        "image": image, "replicas": replicas, "workersOnly": True,
        "cpuRequest": "5m", "cpuLimit": "50m", "memoryRequest": "8Mi", "memoryLimit": "32Mi",
        "ports": [HTTP_PORT], "readiness": probe, "servicePort": 80, "targetPort": HTTP_PORT,
    }


class Fixture:
    def __init__(self, lab, arch, nodes, storage, shared):
        self.lab, self.arch, self.nodes, self.storage, self.shared = lab, arch, nodes, storage, shared
        self.replicas = 2 if shared else 1
        token = secrets.token_hex(6)
        self.ns = f"desk-image-{arch}-{token}"
        self.request = f"fixture-{token}"
        self.claim = f"data-{token}"
        self.config = f"config-{token}"
        self.uid = None
        self.pv = None

    def get(self, kind, *args, missing=False):
        return self.lab.get(kind, *args, "-n", self.ns, missing=missing)

    def check_owned(self, obj, name, uid=None):
        m = metadata(obj)
        require(m.get("name") == name and m.get("uid") and (uid is None or m["uid"] == uid)
                and m.get("labels", {}).get(MARK) == self.ns, "Fixture object identity changed")
        return m["uid"]

    def open(self):
        print(f"{self.arch} {'RWX' if self.shared else 'RWO'} fixture namespace {self.ns}", flush=True)
        try:
            current = self.lab.create("Namespace", self.ns)
        except (RuntimeError, OSError, ValueError):
            # A timed-out create may still have committed. Reconcile by the run label.
            current = self.lab.get("namespace", self.ns, missing=True)
            if not current:
                raise
        self.uid = self.check_owned(current, self.ns)

    def guard(self):
        self.check_owned(self.lab.get("namespace", self.ns), self.ns, self.uid)

    def cleanup(self):
        if not self.uid:
            return
        self.guard()
        self.lab.delete(f"/api/v1/namespaces/{self.ns}", self.uid)
        wait_for(lambda: self.lab.get("namespace", self.ns, missing=True) is None, "namespace removal")
        if self.pv:
            wait_for(lambda: self.lab.get("pv", self.pv, missing=True) is None, "disposable PV reclamation")
        print(f"{self.arch} {self.ns} removed and disposable PV reclaimed", flush=True)

    def check_worker(self, node_name):
        prior = self.nodes.get(node_name)
        live = self.lab.get("node", node_name)
        require(prior and metadata(live).get("uid") == metadata(prior).get("uid")
                and eligible(live, self.arch), f"{self.arch} worker identity or eligibility changed")

    def setup(self, image):
        self.guard()
        cfg = self.lab.create("ConfigMap", self.config, self.ns, data={"marker": self.ns}, immutable=True)
        self.config_uid = self.check_owned(cfg, self.config)
        claim = self.lab.create("PersistentVolumeClaim", self.claim, self.ns, spec={
            "storageClassName": self.storage, "accessModes": ["ReadWriteMany" if self.shared else "ReadWriteOnce"],
            "volumeMode": "Filesystem", "resources": {"requests": {"storage": "64Mi"}},
        })
        self.claim_uid = self.check_owned(claim, self.claim)
        node = next(iter(self.nodes.values()))
        if not self.shared:
            self.bind(image, node)
        self.bound_volume(node)
        if not self.shared:
            self.remove_pod(self.get("pod", BINDER), self.binder_uid)
            wait_for(lambda: self.get("pod", BINDER, missing=True) is None, "binding Pod removal")

    def bind(self, image, node):
        self.guard()
        labels = metadata(node)["labels"]
        self.binder_node = metadata(node)["name"]
        self.check_worker(self.binder_node)
        pod = self.lab.create("Pod", BINDER, self.ns, spec={
            "nodeSelector": {"kubernetes.io/os": "linux", "kubernetes.io/arch": self.arch,
                             "kubernetes.io/hostname": labels["kubernetes.io/hostname"]},
            "tolerations": [dict(AMD64_TAINT, operator="Equal")] if self.arch == "amd64" else [],
            "automountServiceAccountToken": False, "restartPolicy": "Never",
            "activeDeadlineSeconds": 300,
            "securityContext": {"runAsNonRoot": True, "runAsUser": 10001,
                                "seccompProfile": {"type": "RuntimeDefault"}},
            "containers": [{"name": "bind", "image": image, "command": ["sleep", "240"],
                            "securityContext": {"allowPrivilegeEscalation": False, "capabilities": {"drop": ["ALL"]}},
                            "resources": {"requests": {"cpu": "5m", "memory": "8Mi"},
                                          "limits": {"cpu": "50m", "memory": "32Mi"}},
                            "volumeMounts": [{"name": "data", "mountPath": "/data"}]}],
            "volumes": [{"name": "data", "persistentVolumeClaim": {"claimName": self.claim}}],
        })
        self.binder_uid = self.check_owned(pod, BINDER)
        self.wait_ready_pod(BINDER, self.binder_uid)

    def wait_ready_pod(self, name, uid):
        def ready():
            pod = self.get("pod", name)
            self.check_owned(pod, name, uid)
            if pod["spec"].get("nodeName"):
                require(pod["spec"]["nodeName"] == self.binder_node, "Binding Pod landed on a different worker")
            return pod.get("status", {}).get("phase") == "Running"

        wait_for(ready, "binding Pod readiness")

    def bound_volume(self, node):
        def bound():
            claim = self.get("pvc", self.claim)
            self.check_owned(claim, self.claim, self.claim_uid)
            if claim.get("status", {}).get("phase") == "Bound":
                return claim
            return None

        claim = wait_for(bound, "PVC binding", timeout=240)
        name = claim["spec"]["volumeName"]
        pv = self.lab.get("pv", name)
        verify_volume(pv, claim, node, self.shared)
        self.pv, self.pv_uid = name, metadata(pv)["uid"]

    def references(self):
        self.check_owned(self.get("configmap", self.config), self.config, self.config_uid)
        claim = self.get("pvc", self.claim)
        self.check_owned(claim, self.claim, self.claim_uid)
        require(claim["spec"]["volumeName"] == self.pv
                and metadata(self.lab.get("pv", self.pv)).get("uid") == self.pv_uid,
                "Referenced volume identity changed")

    def draft(self, defaults):
        # Reuse only portable settings. Bind distinct names and placement per namespace.
        return {
            **defaults, "namespace": self.ns, "name": APP, "architecture": self.arch,
            "environment": [{"name": "FIXTURE_MARKER", "kind": "ConfigMap",
                             "source": self.config, "key": "marker"}],
            "mounts": [{"claim": self.claim, "mountPath": "/data", "readOnly": False}],
            "command": ["sh", "-ec"], "args": [WORKLOAD],
            **({"tolerations": [dict(AMD64_TAINT, operator="Equal")]} if self.arch == "amd64" else {}),
        }

    @property
    def endpoint(self):
        return f"/namespaces/{self.ns}/image-deployments"

    def receipt(self):
        result = self.lab.api(f"{self.endpoint}/{self.request}")
        require(result.get("requestId") == self.request and result.get("namespace") == self.ns
                and result.get("name") == APP, "Receipt identity changed")
        return result

    def step(self, action, draft, deployment_uid=None):
        self.guard()
        self.references()
        request = {"action": action, "draft": draft, "requestId": self.request}
        review = self.lab.api(self.endpoint + "/review", request)
        require(review.get("state") == "reviewed" and review.get("reviewId")
                and review.get("requestId") == self.request and review.get("namespace") == self.ns
                and review.get("name") == APP and review.get("deploymentUID") == deployment_uid,
                f"{action} review did not bind the expected deployment identity")
        apply = {**request, "reviewId": review["reviewId"], "confirm": f"{self.ns}/{APP}"}
        try:
            self.lab.api(self.endpoint + "/apply", apply)
        except (OSError, http.client.HTTPException):
            print(f"{self.arch} {action} response interrupted. Reading the receipt.", flush=True)
        result = self.receipt()
        if action != "delete" and deployment_uid:
            require(result.get("deploymentUID") == deployment_uid, "Receipt switched Deployment UIDs")
        return result, apply

    def check_private_service(self, receipt, deployment):
        svc = self.get("service", APP)
        spec = svc["spec"]
        require(metadata(svc).get("uid") == receipt["serviceUID"]
                and metadata(svc).get("annotations", {}).get(OPERATION) and owned_by(svc, deployment, "Deployment")
                and spec.get("type") == "ClusterIP" and spec.get("clusterIP") not in {None, "", "None"}
                and not spec.get("externalIPs") and not spec.get("externalName")
                and not svc.get("status", {}).get("loadBalancer", {}).get("ingress")
                and all(not p.get("nodePort") for p in spec["ports"]), "Service identity or private exposure changed")
        require(not self.get("ingress")["items"], "Fixture namespace contains an Ingress")

    def ready_pods(self, deployment, image):
        sets = {metadata(rs)["uid"]: rs for rs in self.get("replicaset")["items"]
                if owned_by(rs, deployment, "Deployment", controller=True)}
        pods = self.get("pod", "-l", f"{SELECTOR}=deployment-{APP}")["items"]
        live = []
        for pod in pods:
            if metadata(pod).get("deletionTimestamp"):
                continue
            require(any(owned_by(pod, rs, "ReplicaSet", controller=True) for rs in sets.values()),
                    "Pod controller ownership changed")
            spec = pod["spec"]
            if not spec.get("nodeName"):
                continue
            self.check_worker(spec["nodeName"])
            statuses = pod.get("status", {}).get("containerStatuses", [])
            if len(statuses) != 1 or not statuses[0].get("ready"):
                continue
            require(spec["containers"][0]["image"] == image and statuses[0].get("imageID")
                    and spec.get("automountServiceAccountToken") is False,
                    "Running Pod image or service account token setting changed")
            if not self.shared:
                require(spec["nodeName"] == self.binder_node, "Local-path Pod landed on the wrong worker")
            live.append(pod)
        return live if len(live) == self.replicas == len(pods) else None

    def remove_pod(self, pod, uid):
        self.guard()
        m = metadata(pod)
        require(m.get("uid") == uid and m.get("namespace") == self.ns, "Pod identity changed")
        self.lab.delete(f"/api/v1/namespaces/{self.ns}/pods/{m['name']}", uid)

    def http_marker(self):
        proxy = f"/api/v1/namespaces/{self.ns}/services/{APP}/proxy/"
        response = self.lab.k("get", "--raw", proxy, check=False)
        if response.returncode:
            return None
        marker = response.stdout.strip()
        require(re.fullmatch(re.escape(self.ns) + r":[0-9a-f]{32}", marker),
                "Service returned the wrong ConfigMap or persistent marker")
        return marker

    def run(self, defaults):
        image = defaults["image"]
        self.setup(image)
        draft = self.draft(defaults)
        brief = {"namespace": self.ns, "name": APP}
        bad = dict(draft, readiness=dict(draft["readiness"], port=1))
        self.lab.api(self.endpoint + "/review",
                     {"draft": bad, "action": "create", "requestId": self.request}, expected=400)
        require(self.get("deployment", APP, missing=True) is None, "Invalid review created a Deployment")

        started = time.monotonic()
        created, apply = self.step("create", draft)
        uid = created.get("deploymentUID")
        require(uid and not created.get("serviceUID"), "Create must establish the Deployment independently")
        dep = self.get("deployment", APP)
        require(metadata(dep).get("uid") == uid and metadata(dep).get("annotations", {}).get(OPERATION)
                and not metadata(dep).get("ownerReferences"), "Deployment ownership changed")
        require(self.get("service", APP, missing=True) is None, "Service appeared before publication")
        retry = self.lab.api(self.endpoint + "/apply", apply)
        require(retry.get("deploymentUID") == uid and len(self.get("deployment")["items"]) == 1,
                "Repeated apply did not resolve to the same Deployment")

        wait_for(lambda: self.receipt().get("nextAction") == "resume", "Deployment readiness", timeout=240)
        published, _ = self.step("resume", brief, uid)
        require(published.get("serviceUID"), "Publication did not establish a Service UID")
        original = wait_for(lambda: self.ready_pods(dep, image), "initial Pod placement")
        self.wait_endpoints(uid, published["serviceUID"])
        self.check_private_service(published, dep)
        marker = wait_for(self.http_marker, "first HTTP response")
        print(f"{self.arch} {self.replicas} ready replicas and private HTTP after "
              f"{time.monotonic() - started:.1f}s", flush=True)

        initial_ids = {metadata(pod)["uid"] for pod in original}
        for pod in original:
            self.remove_pod(pod, metadata(pod)["uid"])
        replaced = wait_for(lambda: self.ready_pods(dep, image), "replacement Pods", timeout=240)
        require(not initial_ids.intersection(metadata(pod)["uid"] for pod in replaced),
                "A Pod from before restart is still serving")
        self.wait_endpoints(uid, published["serviceUID"])
        require(wait_for(self.http_marker, "HTTP after restart") == marker, "Restart changed persistent data")
        self.references()
        print(f"{self.arch} Pod replacement preserved the claim, data and private Service", flush=True)
        return dep, marker

    def wait_endpoints(self, deployment_uid, service_uid):
        def ready():
            observed = self.receipt()
            require(observed.get("deploymentUID") == deployment_uid and observed.get("serviceUID") == service_uid,
                    "Endpoint observation switched resource UIDs")
            return (observed.get("readyEndpoints") == self.replicas
                    and observed.get("readyReplicas") == self.replicas and observed.get("state") == "verified")

        wait_for(ready, "verified private endpoints")

    def finish(self, dep):
        uid = metadata(dep)["uid"]
        brief = {"namespace": self.ns, "name": APP}
        self.step("withdraw", brief, uid)
        wait_for(lambda: self.get("service", APP, missing=True) is None, "private Service withdrawal")
        require(self.http_marker() is None and metadata(self.get("deployment", APP)).get("uid") == uid,
                "Withdrawal failed to preserve the Deployment or remove its route")
        self.references()
        self.step("delete", brief, uid)
        wait_for(lambda: self.get("deployment", APP, missing=True) is None, "Deployment removal")
        wait_for(lambda: not self.get("pod")["items"] and not self.get("replicaset")["items"],
                 "workload dependent removal")
        require(self.receipt().get("state") == "verified", "Deletion was not verified by the receipt")
        self.references()
        print(f"{self.arch} withdrew the Service and deleted the Deployment with both references intact",
              flush=True)


class BrowserFixture(Fixture):
    """Use the real console, including receipt recovery after a lost response."""

    portable = None

    def setup(self, image):
        super().setup(image)
        self.secret = "ref-" + self.ns[-12:]
        secret = self.lab.create("Secret", self.secret, self.ns,
                                 stringData={"binding": secrets.token_hex(8)}, immutable=True)
        self.secret_uid = self.check_owned(secret, self.secret)

    def draft(self, defaults):
        draft = super().draft(defaults)
        draft["environment"].append({"kind": "Secret", "source": self.secret,
                                     "key": "binding", "name": "FIXTURE_BINDING"})
        return draft

    def step(self, action, draft, deployment_uid=None):
        if action not in {"create", "resume"}:
            return super().step(action, draft, deployment_uid)
        self.guard()
        self.references()
        self.check_owned(self.get("secret", self.secret), self.secret, self.secret_uid)
        script = Path(__file__).resolve().parents[2] / "web/scripts/image-deployment-e2e.mjs"
        data = {"draft": draft, "action": action, "id": self.request, "port": self.lab.options.port,
                "storage": self.storage, "imported": self.portable}
        process = subprocess.run(["node", str(script)], text=True, input=json.dumps(data),
                                 stdout=subprocess.PIPE, timeout=120)
        require(process.returncode == 0, "Browser did not finish the requested review")
        observed = json.loads(process.stdout)
        body = observed["submitted"]
        if action == "create":
            self.portable = observed.get("file") or self.portable
            require(self.portable, "Missing portable template")
            self.request = body["requestId"]
        print(f"Browser {action} response interrupted and receipt reopened", flush=True)
        receipt = self.receipt()
        if deployment_uid:
            require(receipt.get("deploymentUID") == deployment_uid, "Unexpected deployment identity")
        return receipt, body


def browser_pair(lab, workers, options):
    require(workers and options.shared_class, "Browser pair needs ARM64 workers and --shared-class")
    lab.check_storage(options.shared_class, "arm64", True)
    with ExitStack() as cleanup:
        results = []
        for _ in range(2):
            fixture = BrowserFixture(lab, "arm64", workers, options.shared_class, True)
            if results:
                fixture.portable = results[0][0].portable
            cleanup.callback(fixture.cleanup)
            fixture.open()
            dep, marker = fixture.run(safe_defaults(options.image, 2))
            results.append((fixture, dep, marker))
        for key in ["claim_uid", "config_uid", "secret_uid", "pv_uid"]:
            require(len({getattr(f, key) for f, _, _ in results}) == 2, "Namespace binding reused")
        require(len({marker.partition(":")[2] for _, _, marker in results}) == 2, "Shared marker")
        for fixture, dep, marker in results:
            require(fixture.http_marker() == marker, "Unexpected application data")
            fixture.finish(dep)
            fixture.check_owned(fixture.get("secret", fixture.secret), fixture.secret, fixture.secret_uid)


def run(options):
    with options.index.open("rb") as index:
        verify_index(options.image, index.read((2 << 20) + 1))
    lab = Lab(options)
    lab.check_target()
    version = json.loads(lab.k("version", "-o", "json"))
    print(f"kubectl {version['clientVersion']['gitVersion']}, K3s {version['serverVersion']['gitVersion']}",
          flush=True)
    inventory = lab.get("nodes")["items"]
    if options.browser_pair:
        return browser_pair(lab, {metadata(n)["name"]: n for n in inventory if eligible(n, "arm64")}, options)
    plans = [("arm64", options.arm_class, False), ("amd64", options.amd_class, False)]
    if options.shared_class:
        plans.append(("arm64", options.shared_class, True))
    fixtures = []
    for arch, storage, shared in plans:
        lab.check_storage(storage, arch, shared)
        workers = {metadata(node)["name"]: node for node in inventory if eligible(node, arch)}
        require(workers, f"No eligible {arch} workers")
        fixtures.append(Fixture(lab, arch, workers, storage, shared))

    with ExitStack() as cleanup:
        completed = []
        for fixture in fixtures:
            cleanup.callback(fixture.cleanup)
            fixture.open()
            dep, marker = fixture.run(safe_defaults(options.image, fixture.replicas))
            completed.append((fixture, dep, marker))
        require(len({f.claim_uid for f in fixtures}) == len(fixtures)
                and len({f.pv_uid for f in fixtures}) == len(fixtures)
                and len({m.partition(":")[2] for _, _, m in completed}) == len(fixtures),
                "Fixture volumes or HTTP data were shared across namespaces")
        for fixture, dep, marker in completed:
            require(wait_for(fixture.http_marker, "independent HTTP route") == marker,
                    "A later deployment changed the earlier namespace's data")
            fixture.finish(dep)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--context", required=True)
    parser.add_argument("--expect-server", required=True)
    parser.add_argument("--port", type=int, required=True, help="loopback writable candidate port")
    parser.add_argument("--image", required=True, help="approved BusyBox repository and verified index digest")
    parser.add_argument("--index", type=Path, required=True, help="unmodified OCI index from its registry")
    parser.add_argument("--arm-class", default="local-path")
    parser.add_argument("--amd-class", default="x86-local-ssd",
                        help="AMD64 WFFC class with Delete reclamation, or explicitly use local-path")
    parser.add_argument("--shared-class", help="optional disposable Longhorn RWX class")
    parser.add_argument("--browser-pair", action="store_true",
                        help="instead run two ARM64 deployments with template transfer and dropped responses in Chrome")
    args = parser.parse_args()
    if not 1 <= args.port <= 65535:
        parser.error("--port must be between 1 and 65535")

    def interrupted(_signum, _frame):
        raise KeyboardInterrupt

    signal.signal(signal.SIGTERM, interrupted)
    try:
        run(args)
    except (RuntimeError, OSError, ValueError, KeyboardInterrupt) as error:
        parser.exit(1, f"Image deployment qualification stopped. {error or 'Interrupted'}\n")


if __name__ == "__main__":
    main()
