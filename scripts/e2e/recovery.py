"""Exercise KubeVirt snapshot, clone and restore to a new VM in a disposable namespace."""
import json

from sandbox import Sandbox, parser, until


def check(ok, message):
    if not ok:
        raise RuntimeError(message)


def run(args):
    box = Sandbox(args)
    with box.forward(), box.namespace() as ns:
        token = box.identity(ns, [
            dict(apiGroups=["kubevirt.io"], resources=["virtualmachines", "virtualmachineinstances"], verbs=["get", "list"]),
            dict(apiGroups=["snapshot.kubevirt.io"], resources=["virtualmachinesnapshots"],
                 verbs=["list", "get", "create", "delete"]),
            dict(apiGroups=["snapshot.kubevirt.io"], resources=["virtualmachinerestores"], verbs=["list", "create"]),
            dict(apiGroups=[""], resources=["pods"], verbs=["list"]),
            dict(apiGroups=[""], resources=["persistentvolumeclaims"], verbs=["get"]),
            dict(apiGroups=["snapshot.kubevirt.io"], resources=["virtualmachinesnapshotcontents"], verbs=["get"]),
            dict(apiGroups=["clone.kubevirt.io"], resources=["virtualmachineclones"],
                 verbs=["list", "create"]),
        ])

        def get(resource):
            return json.loads(box.kube("-n", ns, "get", resource, "-o", "json"))

        def marker(claim, value, write=False):
            # Each volume belongs to this disposable fixture. Read back the actual bytes
            # to distinguish a historical snapshot from a new claim with current data.
            name = "marker"
            command = 'printf %s "$1" > /data/marker' if write else 'test "$(cat /data/marker)" = "$1"'
            container = dict(name=name, image=args.verifier_image,
                             command=["sh", "-ec", command, name, value],
                             volumeMounts=[dict(name="data", mountPath="/data", readOnly=not write)])
            volume = dict(name="data", persistentVolumeClaim=dict(claimName=claim, readOnly=not write))
            box.create(dict(apiVersion="v1", kind="Pod", metadata=dict(name=name),
                            spec=dict(restartPolicy="Never", automountServiceAccountToken=False,
                                      containers=[container], volumes=[volume])), ns)
            until(lambda: get("pod/" + name)["status"]["phase"] in ("Succeeded", "Failed"),
                  args.timeout, "snapshot marker pod")
            check(get("pod/" + name)["status"]["phase"] == "Succeeded", "marker mismatch on " + claim)
            box.kube("-n", ns, "delete", "pod/" + name, "--wait=true")

        domain = dict(cpu=dict(cores=1), resources=dict(requests=dict(memory="512Mi")), devices={})
        guest = dict(architecture=args.arch, domain=domain)
        if args.storage_class:
            box.create(dict(apiVersion="v1", kind="PersistentVolumeClaim", metadata=dict(name="original"),
                            spec=dict(storageClassName=args.storage_class, volumeMode="Filesystem", accessModes=["ReadWriteOnce"],
                                      resources=dict(requests=dict(storage="1Gi")))), ns)
            until(lambda: get("pvc/original")["status"]["phase"] == "Bound", args.timeout, "source PVC")
            marker("original", "before", write=True)
            guest["volumes"] = [dict(name="root", persistentVolumeClaim=dict(claimName="original"))]
            domain["devices"]["disks"] = [dict(name="root", disk=dict(bus="virtio"))]

        box.create(dict(apiVersion="kubevirt.io/v1", kind="VirtualMachine", metadata=dict(name="guest"),
                        spec=dict(runStrategy="Halted", template=dict(spec=guest))), ns)
        until(lambda: get("vm/guest").get("status", {}).get("printableStatus") == "Stopped",
              args.timeout, "halted VM")
        uid = get("vm/guest")["metadata"]["uid"]
        path = "/api/v1/namespaces/" + ns + "/vms/guest/recovery"
        headers = {"X-ClusterDesk-VM-UID": uid}

        def submit(action, name, expected=202, **more):
            box.request(token, "POST", path, dict(action=action, name=name, **more),
                        expected=expected, headers=headers)

        def complete(action, name):
            report = box.request(token, "GET", path, headers=headers)
            check(not report.get("snapshotIssue") and not report.get("cloneIssue"), str(report))
            op = next((o for o in report["operations"] if o["action"] == action and o["name"] == name), None)
            if not op:
                return None
            # KubeVirt can report Succeeded before readyToUse becomes true.
            # Keep polling without enabling restore during that interval.
            check(op["phase"] not in ("Failed", "Deleting"), str(op))
            return op if (op["restorable"] if action == "snapshot" else op["phase"] == "Succeeded") else None

        box.request(token, "GET", path, expected=409, headers={"X-ClusterDesk-VM-UID": "stale"})
        submit("snapshot", "before")
        saved = until(lambda: complete("snapshot", "before"), args.timeout, "snapshot readiness")
        if args.storage_class:
            check("root" in saved.get("includedVolumes", []), "snapshot omitted the data disk")
        print("PASS snapshot readiness and stale VM refusal", flush=True)

        if args.storage_class:
            marker("original", "after", write=True)

        # Distinguish a copy of the live configuration from a point-in-time restore.
        patch = [{"op": "replace", "path": "/spec/template/spec/domain/cpu/cores", "value": 2}]
        box.kube("-n", ns, "patch", "vm/guest", "--type=json", "-p", json.dumps(patch))
        submit("restore", "recovered", expected=409, snapshot="before", snapshotUID="stale")
        submit("snapshot", "after")
        latest = until(lambda: complete("snapshot", "after"), args.timeout, "current snapshot readiness")
        submit("clone", "current", snapshot="after", snapshotUID=latest["uid"])
        until(lambda: complete("clone", "current"), args.timeout, "clone")
        submit("restore", "current", expected=409, snapshot="before", snapshotUID=saved["uid"])
        submit("restore", "recovered", snapshot="before", snapshotUID=saved["uid"])
        until(lambda: complete("restore", "recovered"), args.timeout, "restore")
        identities, claims = set(), set()
        for name, cores in (("guest", 2), ("current", 2), ("recovered", 1)):
            vm = get("vm/" + name)
            identities.add(vm["metadata"]["uid"])
            spec = vm["spec"]["template"]["spec"]
            check(spec["domain"]["cpu"]["cores"] == cores, name + " has the wrong CPU configuration")
            if args.storage_class:
                volume = next(v for v in spec["volumes"] if v["name"] == "root")
                claim = volume.get("persistentVolumeClaim", {}).get("claimName") or volume["dataVolume"]["name"]
                claims.add(get("pvc/" + claim)["metadata"]["uid"])
                marker(claim, "before" if name == "recovered" else "after")
        check(len(identities) == 3 and get("vm/guest")["metadata"]["uid"] == uid, "VM identity changed")
        print("PASS independent clone, point-in-time restore, stale snapshot and occupied target refusal", flush=True)
        if args.storage_class:
            check(len(claims) == 3, "copy shares a PVC")
            print("PASS expected marker contents and distinct PVC identities for source and both copies", flush=True)
        else:
            print("Diskless fixture. PVC snapshots were not tested.", flush=True)

        review_path = path + "/before"

        def review():
            return box.request(token, "GET", review_path, headers=headers)

        def decide(method, confirm):
            state = review()
            check(state["snapshotUID"] == saved["uid"], "Snapshot replaced")
            body = {k: state[k] for k in ("vmVersion", "snapshotUID", "snapshotVersion")}
            body.update(confirmName=confirm, acknowledge=True)
            box.request(token, method, review_path, body, expected=202, headers=headers)

        decide("POST", "guest")
        until(lambda: any(row.endswith(" · Complete") and " → guest · " in row for row in review()["restores"]),
              args.timeout, "native rollback")
        original = get("vm/guest")
        check(original["metadata"]["uid"] == uid, "Original VM replaced")
        template = original["spec"]["template"]["spec"]
        check(template["domain"]["cpu"]["cores"] == 1, "Historical CPU setting missing")
        if args.storage_class:
            root = next(v for v in template["volumes"] if v["name"] == "root")
            claim = root.get("persistentVolumeClaim", {}).get("claimName") or root["dataVolume"]["name"]
            check(get("pvc/" + claim)["metadata"]["uid"] not in claims, "Expected a fresh restored claim")
            marker(claim, "before")
        decide("DELETE", "before")
        until(lambda: not box.kube("-n", ns, "get", "virtualmachinesnapshot/before",
                                   "--ignore-not-found", "-o", "name"), args.timeout, "snapshot removal")
        print("PASS original VM rollback and reviewed snapshot deletion", flush=True)


if __name__ == "__main__":
    cli = parser(__doc__)
    cli.add_argument("--arch", choices=["arm64", "amd64"], required=True)
    cli.add_argument("--storage-class", help="Immediate CSI class with a compatible VolumeSnapshotClass")
    cli.add_argument("--verifier-image", default="busybox:1.36.1")
    cli.add_argument("--timeout", type=int, default=300)
    run(cli.parse_args())
