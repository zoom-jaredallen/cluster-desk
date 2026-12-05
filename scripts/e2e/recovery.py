"""Exercise KubeVirt snapshot, clone and restore to a new VM in a disposable namespace."""
from contextlib import ExitStack
import json
import re
import subprocess
from urllib.parse import urlencode

from sandbox import Sandbox, parser, until


def check(ok, message):
    if not ok:
        raise RuntimeError(message)


def grant_snapshot_reads(box, ns, snapshots, cleanup):
    """Grant the fixture caller only the exact CSI objects named by its snapshots."""
    csi_names, binding_names = set(), set()

    def read(kind, name):
        check(re.fullmatch(r"[a-z0-9][a-z0-9.-]*", name or ""), "Invalid fixture reference")
        obj = json.loads(box.kube("-n", ns, "get", kind + "/" + name, "-o", "json"))
        meta = obj["metadata"]
        check(meta["name"] == name and not meta.get("deletionTimestamp"), "Fixture identity changed")
        if kind != "volumesnapshotcontent":
            check(meta["namespace"] == ns and meta["uid"], "Unexpected fixture namespace or UID")
        return obj

    for snapshot in snapshots:
        snap = snapshot["metadata"]
        content_name = snapshot["status"]["virtualMachineSnapshotContentName"]
        check(snap["namespace"] == ns and snap["uid"] and content_name == "vmsnapshot-content-" + snap["uid"],
              "Unexpected KubeVirt content reference")
        content = read("virtualmachinesnapshotcontent", content_name)
        spec = content["spec"]
        vm = spec["source"]["virtualMachine"]["metadata"]
        check(spec["virtualMachineSnapshotName"] == snap["name"] and vm["namespace"] == ns
              and vm["name"] == "guest" and vm["uid"] == snapshot["status"]["sourceUID"],
              "Unexpected captured VM")
        backups = spec.get("volumeBackups") or []
        check(len(backups) == 1 and backups[0]["volumeName"] == "root"
              and backups[0]["persistentVolumeClaim"]["metadata"]["name"] == "original",
              "Expected exactly the trial root claim")
        name = backups[0]["volumeSnapshotName"]
        csi = read("volumesnapshot", name)
        check(any(o.get("controller") and o["kind"] == "VirtualMachineSnapshotContent"
                  and o["name"] == content_name and o["uid"] == content["metadata"]["uid"]
                  for o in csi["metadata"].get("ownerReferences", []))
              and csi["spec"]["source"]["persistentVolumeClaimName"] == "original",
              "Unexpected CSI snapshot owner or claim")
        binding = csi["status"]["boundVolumeSnapshotContentName"]
        ref = read("volumesnapshotcontent", binding)["spec"]["volumeSnapshotRef"]
        check(ref["namespace"] == ns and ref["name"] == name and ref["uid"] == csi["metadata"]["uid"],
              "CSI content no longer belongs to the trial snapshot")
        csi_names.add(name)
        binding_names.add(binding)

    # Kubernetes interprets an empty resourceNames list as unrestricted.
    check(csi_names and binding_names, "Refusing unscoped CSI access")
    group = "snapshot.storage.k8s.io"
    rbac = "rbac.authorization.k8s.io"
    meta = {"name": "recovery-csi-read", "namespace": ns}
    actor = {"kind": "ServiceAccount", "name": "operator", "namespace": ns}
    box.create(dict(apiVersion=rbac + "/v1", kind="Role", metadata=meta, rules=[
        dict(apiGroups=[group], resources=["volumesnapshots"], resourceNames=sorted(csi_names), verbs=["get"]),
    ]), ns)
    box.create(dict(apiVersion=rbac + "/v1", kind="RoleBinding", metadata=meta, subjects=[actor],
                    roleRef={"apiGroup": rbac, "kind": "Role", "name": meta["name"]}), ns)

    name = ns + "-recovery-csi-read"

    def cluster_grant(kind, collection, **spec):
        created = json.loads(box.kube("create", "-f", "-", "-o", "json", manifest=dict(
            apiVersion=rbac + "/v1", kind=kind, metadata={"name": name}, **spec)))
        cleanup.callback(box.delete_owned, f"/apis/{rbac}/v1/{collection}/{name}", created["metadata"]["uid"])

    cluster_grant("ClusterRole", "clusterroles", rules=[
        dict(apiGroups=[group], resources=["volumesnapshotcontents"], resourceNames=sorted(binding_names), verbs=["get"]),
    ])
    cluster_grant("ClusterRoleBinding", "clusterrolebindings", subjects=[actor],
                  roleRef={"apiGroup": rbac, "kind": "ClusterRole", "name": name})

    identity = ("-n", ns, "--as=system:serviceaccount:" + ns + ":operator", "auth", "can-i")
    for verb, resource in [
        ("list", "volumesnapshots." + group),
        ("get", "volumesnapshots." + group + "/unrelated"),
        ("list", "volumesnapshotcontents." + group),
        ("get", "volumesnapshotcontents." + group + "/unrelated"),
        ("delete", "volumesnapshotcontents." + group + "/" + next(iter(binding_names))),
    ]:
        try:
            answer = box.kube(*identity, verb, resource)
        except subprocess.CalledProcessError as error:
            check(error.returncode == 1 and error.stdout.strip() == "no", "Could not verify CSI grant bounds")
        else:
            check(answer == "no", "CSI diagnostic grant unexpectedly allowed " + verb + " " + resource)


def run(args):
    box = Sandbox(args)
    with box.forward(), box.namespace() as ns, ExitStack() as cleanup:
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

        def disks(snapshot):
            route = path + "/" + snapshot["name"] + "/disks?" + urlencode({"snapshotUID": snapshot["uid"]})
            report = box.request(token, "GET", route, headers=headers)
            check(report["snapshotUID"] == snapshot["uid"] and report["observedAt"], "Snapshot review identity changed")
            return report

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
        box.request(token, "GET", path + "/before/disks?snapshotUID=stale", expected=409, headers=headers)
        observed = disks(saved)
        if args.storage_class:
            check("root" in saved.get("includedVolumes", []), "snapshot omitted the data disk")
            check(observed["coverage"] == "unknown" and any(v["name"] == "root" and v["state"] == "unknown"
                  for v in observed["volumes"]), "Unprivileged review claimed CSI readiness")
        else:
            check(observed["coverage"] == "complete" and not observed["volumes"], "Diskless snapshot coverage")
        print("PASS snapshot readiness, disk review identity and scoped optional access", flush=True)

        if args.storage_class:
            marker("original", "after", write=True)

        # Distinguish a copy of the live configuration from a point-in-time restore.
        patch = [{"op": "replace", "path": "/spec/template/spec/domain/cpu/cores", "value": 2}]
        box.kube("-n", ns, "patch", "vm/guest", "--type=json", "-p", json.dumps(patch))
        submit("restore", "recovered", expected=409, snapshot="before", snapshotUID="stale")
        submit("snapshot", "after")
        latest = until(lambda: complete("snapshot", "after"), args.timeout, "current snapshot readiness")
        if args.storage_class:
            grant_snapshot_reads(box, ns, [get("virtualmachinesnapshot/before"), get("virtualmachinesnapshot/after")], cleanup)
            for candidate in (saved, latest):
                observed = until(lambda: (state if (state := disks(candidate))["coverage"] == "complete" else None),
                                 args.timeout, "verified CSI disk coverage")
                check(any(v["name"] == "root" and v["state"] == "ready" and v["sourceClaim"] == "original"
                          and v.get("csiSnapshot") and v.get("csiContent") for v in observed["volumes"]),
                      "CSI binding evidence is incomplete")
            print("PASS live CSI readiness with exact snapshot and bound-content reads", flush=True)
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
            check(any(r["target"] == "guest" and r["claim"] == claim and r["state"] == "complete"
                      for v in disks(saved)["volumes"] if v["name"] == "root" for r in v.get("restores", [])),
                  "Rollback claim missing from disk recovery evidence")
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
