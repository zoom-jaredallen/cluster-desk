"""Exercise halted VM management and retained storage in a disposable namespace."""
import json
from pathlib import Path

from media import file_digest, upload
from sandbox import Sandbox, parser, until


def check(ok, message):
    if not ok:
        raise RuntimeError(message)


def rule(group, resources, verbs):
    return {"apiGroups": [group], "resources": resources, "verbs": verbs}


def run(args):
    box = Sandbox(args)
    args.block = False
    rules = [
        rule("cdi.kubevirt.io", ["datavolumes"], ["get", "create"]),
        rule("upload.cdi.kubevirt.io", ["uploadtokenrequests"], ["create"]),
        rule("kubevirt.io", ["virtualmachines"], ["get", "list", "create", "patch"]),
        rule("kubevirt.io", ["virtualmachineinstances"], ["get", "list"]),
        rule("", ["pods"], ["list"]),
    ]
    with box.forward(), box.namespace() as ns:
        token = box.identity(ns, rules)
        root = "/api/v1/namespaces/" + ns
        vm = root + "/vms/guest"

        def get(resource):
            return json.loads(box.kube("-n", ns, "get", resource, "-o", "json"))

        def blank(name):
            spec = dict(name=name, capacityGiB=1, storageClass=args.storage_class, volumeMode="Filesystem")
            uid = box.request(token, "POST", root + "/disks", spec, expected=201)["uid"]
            until(lambda: get("dv/" + name).get("status", {}).get("phase") == "Succeeded",
                  args.timeout, name + " ready")
            return uid

        target = blank("target")
        media = upload(box, args, token, ns, args.iso, "media", "ISO",
                       args.iso.stat().st_size, file_digest(args.iso))
        spec = dict(name="guest", architecture=args.arch, cpu=1, memoryGiB=1,
                    disk="media", expectedDiskUID=media, installTarget="target", expectedTargetUID=target)
        box.request(token, "POST", root + "/vms", spec, expected=201)
        until(lambda: get("vm/guest").get("status", {}).get("printableStatus") == "Stopped",
              args.timeout, "halted guest")
        uid = get("vm/guest")["metadata"]["uid"]
        headers = {"X-ClusterDesk-VM-UID": uid}
        box.request(token, "POST", root + "/vms", dict(spec, name="duplicate"), expected=409)
        report = box.request(token, "GET", vm + "/diagnostics?uid=" + uid)
        check(report["status"] == "Stopped" and "Events: access denied" in report["warnings"],
              "partial diagnostics did not reflect namespace permissions")
        box.request(token, "GET", vm + "/diagnostics?uid=replaced", expected=409)
        print("PASS installer creation, target reuse refusal and partial diagnostics", flush=True)

        def settings():
            return box.request(token, "GET", vm + "/settings", headers=headers)

        original = settings()
        order = original["bootOrder"]
        check(order["disk/installer"] == 1 and order["disk/boot"] == 2, "unexpected installer order")
        order.update({"disk/installer": 2, "disk/boot": 1})
        change = dict(resourceVersion=original["resourceVersion"], cpu=2, memoryMiB=1536, bootOrder=order)
        box.request(token, "PATCH", vm + "/settings", change, expected=204, headers=headers)
        box.request(token, "PATCH", vm + "/settings", change, expected=409, headers=headers)
        actual = settings()
        check(all(actual[k] == change[k] for k in ("cpu", "memoryMiB", "bootOrder")),
              "settings did not persist")
        print("PASS CPU, memory, boot order and stale edit refusal", flush=True)

        scratch = blank("scratch")
        def ref(name, disk):
            return dict(disk=name, expectedVmUID=uid, expectedDiskUID=disk)

        box.request(token, "POST", vm + "/attachments", dict(ref("scratch", scratch), format="Blank"),
                    expected=204)
        box.request(token, "POST", vm + "/detachments", ref("target", target), expected=409)
        for name, disk in (("media", media), ("scratch", scratch)):
            claim = get("pvc/" + name)["metadata"]["uid"]
            box.request(token, "POST", vm + "/detachments", ref(name, disk), expected=204)
            check(get("pvc/" + name)["metadata"]["uid"] == claim and
                  get("dv/" + name)["metadata"]["uid"] == disk, "detaching replaced storage")
        volumes = get("vm/guest")["spec"]["template"]["spec"]["volumes"]
        check([v["dataVolume"]["name"] for v in volumes] == ["target"], "wrong final VM disks")
        print("PASS attach, protected boot disk, installer removal and retained PVC identities", flush=True)


if __name__ == "__main__":
    cli = parser(__doc__)
    cli.add_argument("--iso", required=True, type=Path)
    cli.add_argument("--arch", choices=["arm64", "amd64"], required=True)
    cli.add_argument("--storage-class", required=True, help="Immediate filesystem storage class")
    cli.add_argument("--timeout", type=int, default=300)
    cli.add_argument("--verifier-image", default="busybox:1.36.1")
    run(cli.parse_args())
