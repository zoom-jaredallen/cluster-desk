"""Opt-in Cluster Desk qualification against a dedicated test namespace."""

import argparse
import contextlib
import http.client
import json
import os
import re
import subprocess
import tempfile
import time
import uuid
from pathlib import Path
from urllib.parse import urlsplit

from sandbox import Sandbox


class UnexpectedStatus(RuntimeError):
    def __init__(self, method, path, expected, actual):
        super().__init__(f"{method} {path} expected {expected}, got {actual}")
        self.status = actual


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def options(argv=None):
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, required=True)
    p.add_argument("--kubeconfig", type=Path, required=True)
    p.add_argument("--namespace", required=True, help="existing disposable namespace")
    p.add_argument("--arch", required=True, choices=["amd64", "arm64"])
    p.add_argument("--suite", action="append", required=True, choices=["network", "monitoring", "pool", "storage", "registry", "connectivity"])
    p.add_argument("--timeout", type=int, default=300, help="seconds per readiness wait")
    p.add_argument("--browser-console", action="store_true", help="also exercise xterm.js and noVNC in local Chromium")
    p.add_argument("--cancel-migration", action="store_true",
                   help="request cancellation of this test move only when the app permits pre-copy cancellation")
    p.add_argument("--migration-target", action="append", default=[],
                   help="opt in to one connectivity guest migration to the first eligible named host")
    p.add_argument("--guest-image", help="digest-pinned CirrOS container disk for the connectivity test")
    p.add_argument("--guest-busybox", type=Path, help="trusted static BusyBox executable for the guest architecture")
    p.add_argument("--pool-image", help="trusted container disk image pinned by digest")
    p.add_argument("--placement-node", help="use the reviewed node for network and pool fixtures")
    p.add_argument("--expand-registry-copy", action="store_true",
                   help="also clone, expand and checksum the disposable registry import")
    p.add_argument("--registry-image", help="public QCOW2 container disk pinned to a platform manifest digest")
    p.add_argument("--storage-class")
    p.add_argument("--image-url", help="public HTTPS QCOW2, small enough for a 1 GiB claim")
    p.add_argument("--raw-bytes", type=int)
    p.add_argument("--sha256", help="expected digest of the unpadded raw image")
    p.add_argument("--verifier-image", help="trusted BusyBox image pinned by digest")
    a = p.parse_args(argv)
    if a.expand_registry_copy and "registry" not in a.suite:
        p.error("--expand-registry-copy requires --suite registry")
    if (not re.fullmatch(r"[a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?", a.namespace)
            or a.namespace == "default" or a.namespace.startswith("kube-")):
        p.error("supply a dedicated test namespace")
    if not a.kubeconfig.is_file() or not a.binary.is_file() or not os.access(a.binary, os.X_OK):
        p.error("provide an executable and a kubeconfig file")
    if not 1 <= a.timeout <= 3600:
        p.error("--timeout must be between 1 and 3600 seconds")
    digest = r"[a-zA-Z0-9._:/-]+@sha256:[a-f0-9]{64}"
    if a.browser_console and "connectivity" not in a.suite:
        p.error("--browser-console requires connectivity")
    if a.cancel_migration and not a.migration_target:
        p.error("--cancel-migration requires --migration-target")
    if a.migration_target and ("connectivity" not in a.suite or a.placement_node):
        p.error("use --migration-target with connectivity and automatic source placement")
    if "connectivity" in a.suite and (
            not re.fullmatch(digest, a.guest_image or "") or not re.fullmatch(digest, a.verifier_image or "")
            or not a.guest_busybox or not a.guest_busybox.is_file() or a.guest_busybox.stat().st_size > 8 << 20):
        p.error("connectivity needs pinned --guest-image and --verifier-image plus a small static --guest-busybox")
    if "pool" in a.suite and not re.fullmatch(digest, a.pool_image or ""):
        p.error("pool needs --pool-image pinned by digest")
    if a.placement_node and not re.fullmatch(r"[a-z0-9][a-z0-9.-]*", a.placement_node):
        p.error("invalid node name")
    if "registry" in a.suite and not re.fullmatch(digest, a.registry_image or ""):
        p.error("registry needs --registry-image pinned by digest")
    if {"storage", "registry"}.intersection(a.suite):
        if (not a.storage_class or not 0 < (a.raw_bytes or 0) <= 2**30
                or not re.fullmatch("[0-9a-f]{64}", a.sha256 or "")
                or not re.fullmatch(digest, a.verifier_image or "")):
            p.error("supply --storage-class, --raw-bytes, --sha256 and digest-pinned --verifier-image")
    if "storage" in a.suite:
        url = urlsplit(a.image_url or "")
        if url.scheme != "https" or not url.hostname or url.username is not None or url.query or url.fragment:
            p.error("storage needs a public --image-url without credentials or query")
    return a


def scoped_samples(text, ns, name):
    rows = text.splitlines()
    states = [row for row in rows if row.startswith("clusterdesk_vm_status{")]
    require(all(f'namespace="{ns}"' in row for row in states), "VM metrics crossed namespace boundary")
    require(any(f'vm="{name}"' in row for row in states), "missing test VM metric")
    for metric in ("clusterdesk_node_cpu_used_cores", "clusterdesk_node_memory_used_bytes"):
        require(any(row.startswith(metric + "{") for row in rows), "missing " + metric)


def record(kind, name, uid):
    require(uid, "missing fixture UID")
    print("Created", kind, name, uid, flush=True)
    return uid


class Lab(Sandbox):
    def wait(self, description, check, timeout=None):
        deadline = time.monotonic() + (timeout or self.args.timeout)
        while time.monotonic() < deadline:
            value = check()
            if value:
                return value
            time.sleep(2)
        raise TimeoutError("waiting for " + description)

    def kube(self, *args, manifest=None):
        cmd = self.prefix + ["--request-timeout=25s", "-n", self.args.namespace, *args]
        return subprocess.run(cmd, input=json.dumps(manifest) if manifest else "",
                              text=True, stdout=subprocess.PIPE, check=True, timeout=35).stdout

    def get(self, kind, name):
        return json.loads(self.kube("get", kind, name, "--ignore-not-found", "-o", "json") or "null")

    def owned(self, kind, name, uid):
        obj = self.get(kind, name)
        require(uid and (obj is None or obj["metadata"]["uid"] == uid),
                f"refusing changed identity for {kind}/{name}")
        return obj

    def remove(self, kind, name, uid):
        paths = {"vm": ("/apis/kubevirt.io/v1", "virtualmachines"), "pod": ("/api/v1", "pods")}
        if kind not in paths:
            raise ValueError("unexpected fixture kind")
        prefix, resource = paths[kind]
        if self.owned(kind, name, uid):
            self.delete_owned(f"{prefix}/namespaces/{self.args.namespace}/{resource}/{name}", uid)
            self.wait("foreground removal of " + name, lambda: not self.owned(kind, name, uid))

    @contextlib.contextmanager
    def fixture(self, kind, name, spec):
        version, resource = {"vm": ("kubevirt.io/v1", "VirtualMachine"), "pod": ("v1", "Pod")}[kind]
        manifest = dict(apiVersion=version, kind=resource, spec=spec,
                        metadata=dict(name=name, namespace=self.args.namespace))
        obj = json.loads(self.kube("create", "-f", "-", "-o", "json", manifest=manifest))
        uid = record(kind, name, obj["metadata"]["uid"])
        try:
            yield uid
        finally:
            self.remove(kind, name, uid)

    @contextlib.contextmanager
    def server(self):
        cmd = [str(self.args.binary.resolve()), "-mode=local", "-listen=127.0.0.1:0",
               "-allow-writes", "-kubeconfig=" + str(self.args.kubeconfig.resolve())]
        env = {k: v for k, v in os.environ.items() if not k.startswith("CLUSTERDESK_")}
        env["KUBECONFIG"] = str(self.args.kubeconfig.resolve())
        with tempfile.TemporaryDirectory() as directory:
            log = Path(directory) / "server.log"
            with log.open("wb") as out, subprocess.Popen(cmd, env=env, stdout=out, stderr=out) as proc:
                def listening():
                    require(proc.poll() is None, "local Cluster Desk exited during startup")
                    return re.search(rb"Cluster Desk listening at 127\.0\.0\.1:(\d+)", log.read_bytes())

                try:
                    self.port = int(self.wait("loopback listener", listening, 20).group(1))
                    yield
                finally:
                    proc.terminate()
                    try:
                        proc.wait(timeout=10)
                    except subprocess.TimeoutExpired:
                        proc.kill()
                        proc.wait(timeout=5)

    def api(self, path, method="GET", data=None, uid="", status=200, global_path=False):
        prefix = "/api/v1" + ("" if global_path else "/namespaces/" + self.args.namespace)
        headers = {"Content-Type": "application/json", "X-ClusterDesk-Request": "1",
                   "X-ClusterDesk-VM-UID": uid}
        conn = http.client.HTTPConnection("127.0.0.1", self.port, timeout=40)
        try:
            conn.request(method, prefix + path, json.dumps(data) if data is not None else None, headers)
            response = conn.getresponse()
            if response.status != status:
                raise UnexpectedStatus(method, path, status, response.status)
            body = response.read()
            if path.startswith("/metrics?"):
                require(response.headers.get_content_type() == "text/plain", "expected Prometheus text")
                return body.decode()
            return json.loads(body) if body else None
        finally:
            conn.close()

    def guest(self):
        domain = dict(cpu=dict(cores=1), resources=dict(requests=dict(memory="512Mi")), devices={})
        spec = dict(architecture=self.args.arch, terminationGracePeriodSeconds=0, domain=domain)
        return dict(runStrategy="Halted", template=dict(spec=spec))

    def monitoring(self, name):
        spec = self.guest()
        spec["runStrategy"] = "Always"
        spec["template"]["spec"]["nodeSelector"] = {"clusterdesk.local/absent": name}
        with self.fixture("vm", name, spec) as uid:
            def diagnosed():
                report = self.api(f"/vms/{name}/diagnostics?uid={uid}")
                return any(f["code"] == "placement" for f in report.get("findings", []))

            self.wait("unschedulable placement diagnosis", diagnosed)
            ns = self.args.namespace
            scoped_samples(self.api("/metrics?namespace=" + ns, global_path=True), ns, name)

    def network_guest(self):
        guest = self.guest()
        node = self.args.placement_node
        if node:
            review = self.api("/placement/nodes/" + node, global_path=True)
            require(review["node"] == node and review["architecture"] == self.args.arch,
                    "placement does not match the requested node and architecture")
            current = self.get("node", node)
            require(current and review["expectedNodeUID"] == current["metadata"]["uid"],
                    "placement node changed")
            fields = [dict(key="metadata.name", operator="In", values=[node])]
            required = dict(nodeSelectorTerms=[dict(matchFields=fields)])
            spec = guest["template"]["spec"]
            spec["affinity"] = dict(nodeAffinity=dict(requiredDuringSchedulingIgnoredDuringExecution=required))
            spec["tolerations"] = review["tolerations"]
        return guest

    def try_cancel(self, vm, uid, cancel):
        try:
            self.api(vm + "/migration", "DELETE", cancel, uid, 202)
            return True
        except UnexpectedStatus as exc:
            if exc.status != 409:
                raise
            # A phase or revision changed. Read the review again before any retry.
            return False

    def connectivity(self, name):
        import connectivity
        connectivity.run(self, name)

    def network(self, name):
        vm = "/vms/" + name
        path = vm + "/services"
        with self.fixture("vm", name, self.network_guest()) as uid:
            def review():
                return self.api(path, uid=uid)

            def publish(service, persistent):
                r = review()
                data = dict(resourceVersion=r["resourceVersion"], instanceUID=r.get("instanceUID", ""),
                            name=service, type="ClusterIP", port=2222, targetPort=22, protocol="TCP",
                            confirmName=name, allowExternal=False, allowTemplateLabel=persistent)
                self.api(path, "POST", data, uid, 201)
                return record("service", service, self.get("service", service)["metadata"]["uid"])

            self.wait("halted VM", lambda: self.owned("vm", name, uid).get(
                "status", {}).get("printableStatus") == "Stopped")
            persistent = publish(name, True)
            self.api(vm + "/start", "POST", uid=uid, status=202)
            self.wait("running instance", lambda: review().get("instanceUID") and not review().get("publishReason"))
            if self.args.placement_node:
                instance = self.get("vmi", name)
                require(instance["status"]["nodeName"] == self.args.placement_node, "unexpected network guest placement")
            temporary = publish(name + "-temp", False)
            for service, identity, lifetime in [(name + "-temp", temporary, "instance"), (name, persistent, "vm")]:
                def ready():
                    r = review()
                    for item in r.get("services", []):
                        if item["name"] == service:
                            require(item["uid"] == identity and item["lifetime"] == lifetime
                                    and item["type"] == "ClusterIP", "unexpected published service")
                            if (item.get("readyEndpoints") or 0) > 0:
                                return r, item

                r, item = self.wait(service + " ready endpoint", ready)
                data = dict(resourceVersion=r["resourceVersion"], name=service, serviceUID=identity,
                            serviceVersion=item["resourceVersion"], confirmName=service)
                self.api(path, "DELETE", data, uid, 202)
                self.wait("withdrawal of " + service, lambda: not self.owned("service", service, identity))
            self.api(vm + "/stop", "POST", uid=uid, status=202)
            self.wait("VM shutdown", lambda: not self.get("vmi", name))

    def pool_review(self, name, uid):
        for item in self.api("/pools")["items"]:
            if uid and item["uid"] == uid and item["name"] == name:
                return item
        raise RuntimeError("missing or replaced pool " + name)

    def change_pool(self, name, uid, method="PATCH", **fields):
        item = self.pool_review(name, uid)
        # The pool controller can update status between review and PATCH.
        # Only this disposable fixture may retry, with the same UID and intent.
        for attempt in range(3):
            data = dict(uid=uid, resourceVersion=item["resourceVersion"], confirmName=name, **fields)
            try:
                self.api("/pools/" + name, method, data, status=202)
                return
            except UnexpectedStatus as exc:
                if method != "PATCH" or exc.status != 409 or attempt == 2:
                    raise
                fresh = self.pool_review(name, uid)
                if (fresh["resourceVersion"] == item["resourceVersion"] or
                        any(fresh[k] != item[k] for k in ("replicas", "paused"))):
                    raise
                item = fresh

    def cleanup_pool(self, name, uid):
        if self.pool_review(name, uid)["replicas"]:
            self.change_pool(name, uid, replicas=0)

        def empty():
            item = self.pool_review(name, uid)
            return not item.get("members") and not item["current"]

        self.wait("pool members to drain", empty)
        self.change_pool(name, uid, "DELETE")
        self.wait("pool removal", lambda: not self.owned("virtualmachinepool", name, uid))

    def pool(self, name):
        node = self.args.placement_node
        data = dict(name=name, image=self.args.pool_image, architecture=self.args.arch,
                    cpu=1, memoryMiB=512, replicas=0)
        if node:
            data["placement"] = self.api("/placement/nodes/" + node, global_path=True)
        require(not self.get("virtualmachinepool", name), "pool already exists")
        self.api("/pools", "POST", data, status=201)
        obj = self.get("virtualmachinepool", name)
        meta = obj["metadata"]
        require(meta["labels"].get("clusterdesk.local/managed-pool") == "true"
                and not meta.get("ownerReferences") and obj["spec"]["replicas"] == 0, "unexpected pool")
        template = obj["spec"]["virtualMachineTemplate"]["spec"]["template"]["spec"]
        require(template["architecture"] == self.args.arch
                and template["volumes"][0]["containerDisk"]["image"] == self.args.pool_image,
                "unexpected pool template")
        uid = record("pool", name, meta["uid"])
        try:
            for paused in (True, False):
                self.change_pool(name, uid, paused=paused)
                self.wait("pool pause state", lambda: self.pool_review(name, uid)["paused"] == paused)
            self.change_pool(name, uid, replicas=1)
            self.wait("one ready replica", lambda: self.pool_review(name, uid)["ready"] == 1)
            members = self.pool_review(name, uid)["members"]
            require(len(members) == 1, "expected one member")
            vmi = self.get("vmi", members[0])
            require(vmi["spec"]["architecture"] == self.args.arch, "wrong replica architecture")
            actual = vmi["status"]["nodeName"]
            require(not node or actual == node, "unexpected replica placement")
            print("Ready replica", self.args.arch, actual)
        finally:
            self.cleanup_pool(name, uid)


    def disk_review(self, name, uid, claim_uid=None):
        r = self.api(f"/disks/{name}/management?uid={uid}")
        require(uid and r["uid"] == uid and r.get("claimUid")
                and (claim_uid is None or claim_uid == r["claimUid"]), "disk or claim identity changed")
        refs = self.owned("pvc", name, r["claimUid"])["metadata"].get("ownerReferences", [])
        require(len(refs) == 1 and refs[0]["uid"] == uid and refs[0]["kind"] == "DataVolume"
                and refs[0]["name"] == name, "claim is not exclusively owned by test disk")
        return r, {key: r[key] for key in ("uid", "resourceVersion", "claimUid", "claimVersion")}

    def cleanup_disk(self, name, uid, claims):
        _, decision = self.disk_review(name, uid, claims.get(name))
        self.api(f"/disks/{name}/management", "DELETE", dict(decision, confirmName=name), status=202)
        self.wait("disk and claim removal", lambda: not self.owned("dv", name, uid)
                  and not self.owned("pvc", name, decision["claimUid"]))

    def verify_disk(self, name, uid, claim_uid, growing=False):
        self.disk_review(name, uid, claim_uid)
        # A writable mount can be necessary to finish CSI filesystem expansion.
        # The verifier only reads the known raw prefix. CDI may pad the disk.
        check = ('set -eo pipefail; test "$(wc -c < /data/disk.img)" -ge "$1"; '
                 'actual=$(head -c "$1" /data/disk.img | sha256sum); test "${actual%% *}" = "$2"')
        container = dict(name="verify", image=self.args.verifier_image,
                         command=["sh", "-ec", check, "verify", str(self.args.raw_bytes), self.args.sha256],
                         volumeMounts=[dict(name="data", mountPath="/data", readOnly=not growing)])
        volume = dict(name="data", persistentVolumeClaim=dict(claimName=name, readOnly=not growing))
        spec = dict(restartPolicy="Never", automountServiceAccountToken=False,
                    activeDeadlineSeconds=self.args.timeout, containers=[container], volumes=[volume])
        pod = name + "-verify"
        with self.fixture("pod", pod, spec) as identity:
            def verified():
                phase = self.owned("pod", pod, identity).get("status", {}).get("phase")
                require(phase != "Failed", "checksum verifier failed for " + name)
                return phase == "Succeeded"

            self.wait("raw image checksum for " + name, verified)
            print("Verified raw SHA-256", name, self.args.sha256)

    def registry(self, name):
        self.import_and_verify(name, "registry", "docker://" + self.args.registry_image)

    def storage(self, name):
        self.import_and_verify(name, "http", self.args.image_url)

    def import_and_verify(self, name, source_type, url):
        storage_class = self.get("storageclass", self.args.storage_class)
        expand = source_type != "registry" or self.args.expand_registry_copy
        require(storage_class and (not expand or storage_class.get("allowVolumeExpansion"))
                and storage_class.get("reclaimPolicy", "Delete") == "Delete"
                and storage_class.get("volumeBindingMode", "Immediate") == "Immediate",
                "use an immediate Delete class with expansion enabled when testing copies")
        target = name + "-copy"
        for disk in (name, target):
            require(not self.get("dv", disk) and not self.get("pvc", disk), "disk name in use")
        common = dict(storageClass=self.args.storage_class, volumeMode="Filesystem")
        claims = {}
        with contextlib.ExitStack() as cleanup:
            def create(disk, path, data):
                obj = self.api(path, "POST", data, status=201)
                uid = record("dv", disk, obj["uid"])
                cleanup.callback(self.cleanup_disk, disk, uid, claims)

                def ready():
                    phase = self.owned("dv", disk, uid).get("status", {}).get("phase")
                    require(phase != "Failed", "CDI failed for " + disk)
                    return phase == "Succeeded"

                self.wait("CDI completion for " + disk, ready)
                claims[disk] = self.disk_review(disk, uid)[1]["claimUid"]
                return uid

            source = create(name, "/imports", dict(common, name=name, capacityGiB=1, source=source_type,
                                                   url=url, format="QCOW2"))
            self.verify_disk(name, source, claims[name])
            if not expand:
                return
            review, decision = self.disk_review(name, source, claims[name])
            copy = create(target, f"/disks/{name}/copies",
                          dict(common, **decision, name=target, capacityGiB=review["requestedGiB"]))
            review, decision = self.disk_review(target, copy, claims[target])
            size = review["minimumExpansionGiB"]
            require(1 < size <= 4, "unexpected expansion size")
            self.api(f"/disks/{target}/management", "PATCH", dict(decision, capacityGiB=size), status=202)
            self.verify_expansion(target, copy, claims[target], size)

    def verify_expansion(self, name, uid, claim_uid, size):
        # Some CSI drivers need an attached volume to expand. Others signal
        # filesystem resize only after the first verifier has already exited.
        self.verify_disk(name, uid, claim_uid, growing=True)
        remounted = False

        def expanded():
            nonlocal remounted
            status = self.owned("pvc", name, claim_uid).get("status", {})
            if status.get("capacity", {}).get("storage") == f"{size}Gi":
                return True
            pending = any(c.get("type") == "FileSystemResizePending" and c.get("status") == "True"
                          for c in status.get("conditions", []))
            if pending and not remounted:
                remounted = True
                self.verify_disk(name, uid, claim_uid, growing=True)
            return False

        self.wait("expanded claim capacity", expanded)


def main():
    lab = Lab(options())
    print("Test namespace", lab.args.namespace, flush=True)
    with lab.server():
        for suite in lab.args.suite:
            name = "desk-" + suite + "-" + uuid.uuid4().hex[:12]
            print("Starting", suite, name, flush=True)
            getattr(lab, suite)(name)
            print("PASS", suite, flush=True)


if __name__ == "__main__":
    main()
