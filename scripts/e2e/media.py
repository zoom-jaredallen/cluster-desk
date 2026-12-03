"""Upload QCOW2 and ISO through Cluster Desk and checksum each CDI target on a real PVC."""
import hashlib
import json
import math
from pathlib import Path
import re

from sandbox import Sandbox, ingress_options, parser, until


def ready_instance(box, ns, timeout):
    observed = set()

    def poll():
        raw = box.kube("-n", ns, "get", "vmi/guest", "--ignore-not-found", "-o", "json")
        if not raw:
            return None
        instance = json.loads(raw)
        uid = instance["metadata"]["uid"]
        status = instance.get("status", {})
        if uid not in observed:
            if observed:
                print("WARNING replacement VMI during boot, observed attempts", len(observed) + 1, flush=True)
            observed.add(uid)
        if status.get("phase") == "Running" and any(
            c.get("type") == "Ready" and c.get("status") == "True" for c in status.get("conditions", [])
        ):
            return instance
        return None

    return until(poll, timeout, "a running, ready VMI")


def file_digest(path):
    digest = hashlib.sha256()
    with path.open("rb") as src:
        for chunk in iter(lambda: src.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def bind_upload(client, placement, path, uid):
    payload = {"placement": placement, "expectedDiskUID": uid}
    stale = {**placement, "expectedNodeUID": "stale"}
    client.request(None, "POST", path, {**payload, "placement": stale}, expected=409)
    if placement["tolerations"]:
        changed = {**placement, "tolerations": []}
        client.request(None, "POST", path, {**payload, "placement": changed}, expected=409)
    first = client.request(None, "POST", path, payload, expected=202)
    retry = client.request(None, "POST", path, payload, expected=202)
    if first["job"] != retry["job"]:
        raise RuntimeError("repeated binding created another Job")


def upload(box, args, token, ns, path, name, fmt, length, expected_hash, placement_client=None, on_created=None, before_transfer=None):
    api = f"/api/v1/namespaces/{ns}/uploads"
    payload = {"name": name, "format": fmt, "storageClass": args.storage_class,
               "capacityGiB": max(1, math.ceil(length / (1 << 30)))}
    payload["volumeMode"] = "Block" if args.block else "Filesystem"
    created = box.request(token, "POST", api, payload, expected=201)
    if on_created:
        on_created(name, created["uid"])
    uid = box.kube("-n", ns, "get", "dv/" + name, "-o", "jsonpath={.metadata.uid}")
    if created.get("uid", uid) != uid:
        raise RuntimeError("application returned wrong DataVolume UID")
    box.request(token, "POST", api, payload, expected=409)
    state = api + "/" + name
    if placement_client and args.first_consumer:
        until(lambda: box.request(token, "GET", state)["phase"] == "WaitForFirstConsumer",
              args.timeout, "delayed binding")
        bind_upload(placement_client, args.placement, state + "/bind", uid)
    until(lambda: box.request(token, "GET", state)["phase"] == "UploadReady", args.timeout,
          name + " UploadReady")
    if before_transfer:
        before_transfer(state, uid)

        def can_retry():
            current = box.request(token, "GET", state)
            if current.get("uid") != uid or current["phase"] in ("Failed", "Succeeded"):
                raise RuntimeError("interrupted target changed or reached a terminal phase")
            return current["phase"] == "UploadReady"

        until(can_retry, args.timeout, "same disk ready for a complete retry")
    with path.open("rb") as image:
        box.request(token, "POST", state + "/content", image, expected=202, timeout=args.timeout,
                    headers={"X-ClusterDesk-Disk-UID": uid})
    until(lambda: box.request(token, "GET", state)["phase"] == "Succeeded", args.timeout,
          name + " Succeeded")
    verify_prefix(box, args, ns, name, length, expected_hash)
    print(f"PASS {fmt} file {path.stat().st_size} bytes -> PVC {length} bytes sha256 {expected_hash}", flush=True)
    return uid


def verify_prefix(box, args, ns, name, length, expected_hash):
    volume = json.loads(box.kube("-n", ns, "get", "pvc/" + name, "-o", "json"))
    block = volume["spec"]["volumeMode"] == "Block"
    if args.block != block:
        raise RuntimeError("unexpected PVC volume mode")
    src = "/dev/target" if block else "/data/disk.img"
    # A truncated byte range differs from the independently calculated reference digest.
    args_field = {"volumeDevices": [{"name": "target", "devicePath": src}]} if block else {
        "volumeMounts": [{"name": "target", "mountPath": "/data", "readOnly": True}]}
    pod = "verify-" + name
    manifest = {"apiVersion": "v1", "kind": "Pod", "metadata": {"name": pod}, "spec": {
        "restartPolicy": "Never", "automountServiceAccountToken": False,
        "tolerations": getattr(args, "placement", {}).get("tolerations", []),
        "containers": [{"name": "digest", "image": args.verifier_image,
                        "command": ["sh", "-ec", 'head -c "$1" "$2" | sha256sum', "verify", str(length), src],
                        **args_field}],
        "volumes": [{"name": "target", "persistentVolumeClaim": {"claimName": name, "readOnly": True}}]}}
    uid = box.kube("-n", ns, "create", "-f", "-", "-o", "jsonpath={.metadata.uid}", manifest=manifest)
    try:
        box.kube("-n", ns, "wait", "--for=jsonpath={.status.phase}=Succeeded", "pod/" + pod,
                 "--timeout=" + str(args.timeout) + "s")
        actual = box.kube("-n", ns, "logs", pod).split()[0]
        if actual != expected_hash:
            raise RuntimeError(f"{name} digest mismatch: {actual} vs {expected_hash}")
    finally:
        box.delete_owned(f"/api/v1/namespaces/{ns}/pods/{pod}", uid)
        until(lambda: not box.kube("-n", ns, "get", "pod/" + pod, "--ignore-not-found", "-o", "name"),
              args.timeout, "verifier pod deletion")


def run(box, args):
    with args.qcow2.open("rb") as src:
        header = src.read(32)
    if (len(header) != 32 or header[:4] != b'QFI\xfb' or any(header[8:16])
            or not re.fullmatch("[a-f0-9]{64}", args.raw_sha256)):
        raise ValueError("expected standalone QCOW2 and SHA256 of the independently expanded raw input")
    length = int.from_bytes(header[24:32], "big")
    placement_client = None
    if args.placement_node:
        # The disposable namespaced identity cannot read Nodes. Use the explicitly
        # selected local profile for review, binding and placed VM creation only.
        placement_client = Sandbox(args)
        placement_client.port = args.placement_port
        if placement_client.request(None, "GET", "/api/v1/session")["mode"] != "local":
            raise RuntimeError("expected a local-profile application on the placement port")
        args.placement = placement_client.request(None, "GET", "/api/v1/placement/nodes/" + args.placement_node)
        if args.boot_arch and args.placement["architecture"] != args.boot_arch:
            raise RuntimeError("reviewed host and guest architecture differ")
        binding = box.kube("get", "storageclass/" + args.storage_class, "-o", "jsonpath={.volumeBindingMode}")
        args.first_consumer = binding == "WaitForFirstConsumer"
    rules = [{"apiGroups": ["cdi.kubevirt.io"], "resources": ["datavolumes"], "verbs": ["create", "get"]},
             {"apiGroups": ["upload.cdi.kubevirt.io"], "resources": ["uploadtokenrequests"], "verbs": ["create"]},
             {"apiGroups": ["kubevirt.io"], "resources": ["virtualmachines"], "verbs": ["create", "get", "patch"]},
             {"apiGroups": ["kubevirt.io"], "resources": ["virtualmachineinstances"], "verbs": ["get"]},
             {"apiGroups": ["subresources.kubevirt.io"], "resources": ["virtualmachines/start", "virtualmachines/stop"], "verbs": ["update"]},
             {"apiGroups": ["subresources.kubevirt.io"], "resources": ["virtualmachineinstances/console", "virtualmachineinstances/vnc"], "verbs": ["get"]}]
    with box.namespace(keep=args.keep) as ns:
        token = box.identity(ns, rules)
        boot_uid = upload(box, args, token, ns, args.qcow2, "boot", "QCOW2", length, args.raw_sha256, placement_client)
        iso_uid = upload(box, args, token, ns, args.iso, "media", "ISO", args.iso.stat().st_size, file_digest(args.iso), placement_client)
        refs = ["pvc/boot", "pvc/media", "dv/boot", "dv/media"]
        if args.boot_arch:
            refs.append("vm/guest")
            vm = f"/api/v1/namespaces/{ns}/vms"
            create = {"name": "guest", "architecture": args.boot_arch, "cpu": 1,
                      "memoryGiB": 1, "disk": "boot", "expectedDiskUID": boot_uid}
            if args.first_boot_hostname:
                create["hostname"] = args.first_boot_hostname
            if placement_client:
                placement_client.request(None, "POST", vm, {**create, "placement": args.placement}, expected=201)
            else:
                box.request(token, "POST", vm, create, expected=201)
            vm += "/guest"
            uid = box.kube("-n", ns, "get", "vm/guest", "-o", "jsonpath={.metadata.uid}")
            attach = {"disk": "media", "format": "ISO", "expectedVmUID": uid, "expectedDiskUID": iso_uid}
            with box.namespace() as other:
                other_token = box.identity(other, rules)
                box.request(other_token, "POST", vm + "/attachments", attach, expected=403)
                print("PASS cross-namespace attachment denied", flush=True)
            box.request(token, "POST", vm + "/attachments", {**attach, "expectedDiskUID": "stale"}, expected=409)
            box.request(token, "POST", vm + "/attachments", attach, expected=204)
            box.request(token, "POST", vm + "/attachments", attach, expected=204)
            spec = json.loads(box.kube("-n", ns, "get", "vm/guest", "-o", "json"))["spec"]["template"]["spec"]
            volumes = {v["name"] for v in spec["volumes"] if v.get("dataVolume", {}).get("name") == "media"}
            if not any(d["name"] in volumes and d.get("cdrom", {}).get("readonly") is True
                       for d in spec["domain"]["devices"]["disks"]):
                raise RuntimeError("missing durable read-only ISO attachment")
            if args.first_boot_hostname:
                seeds = [v["cloudInitNoCloud"]["userData"] for v in spec["volumes"] if "cloudInitNoCloud" in v]
                if len(seeds) != 1 or not seeds[0].startswith("#cloud-config\n"):
                    raise RuntimeError("missing NoCloud configuration")
                if json.loads(seeds[0].split("\n", 1)[1]).get("hostname") != args.first_boot_hostname:
                    raise RuntimeError("incorrect NoCloud hostname")
                print("PASS admitted VM contains the requested NoCloud hostname", flush=True)
            if args.cirros_seed:
                # Avoid the cloud metadata timeout on an isolated network.
                patch = [{"op": "add", "path": "/spec/template/spec/volumes/-",
                          "value": {"name": "seed", "cloudInitNoCloud": {"userData": "#!/bin/sh\nuname -m > /dev/console\n"}}},
                         {"op": "add", "path": "/spec/template/spec/domain/devices/disks/-",
                          "value": {"name": "seed", "disk": {"bus": "virtio"}}}]
                box.kube("-n", ns, "patch", "vm/guest", "--type=json", "-p", json.dumps(patch))
            headers = {"X-ClusterDesk-VM-UID": uid}
            seen = set()
            for cycle in range(args.boot_cycles):
                if cycle:
                    box.request(token, "POST", vm + "/stop", headers=headers, expected=202)
                    box.kube("-n", ns, "wait", "--for=delete", "vmi/guest", "--timeout=" + str(args.timeout) + "s")
                    until(lambda: box.kube("-n", ns, "get", "vm/guest", "-o", "jsonpath={.status.printableStatus}") == "Stopped",
                          args.timeout, "stopped VM")
                box.request(token, "POST", vm + "/start", headers=headers, expected=202)
                instance = ready_instance(box, ns, args.timeout)
                node = instance["status"]["nodeName"]
                if placement_client and node != args.placement_node:
                    raise RuntimeError("guest scheduled on the wrong host")
                host = box.kube("get", "node/" + node, "-o", "jsonpath={.status.nodeInfo.architecture}")
                if host != args.boot_arch or instance["spec"]["architecture"] != host:
                    raise RuntimeError("guest and host architecture mismatch")
                instance_uid = instance["metadata"]["uid"]
                if instance_uid in seen:
                    raise RuntimeError("boot reused an earlier instance identity")
                seen.add(instance_uid)
                print("PASS stopped-VM attachment and running VMI on " + host, flush=True)
                from consoles import probe
                probe(box, token, vm, args.serial_marker, args.timeout, args.screenshot)
                print(f"PASS native boot and console cycle {cycle+1}/{args.boot_cycles}", flush=True)
            refs.append("vmi/guest")

        if args.helm_rollback:
            from rollback import exercise
            exercise(box, ns, refs)
            with box.forward():
                for disk in ("boot", "media"):
                    if box.request(token, "GET", f"/api/v1/namespaces/{ns}/uploads/{disk}")["phase"] != "Succeeded":
                        raise RuntimeError("restarted application lost disk state")
            print("PASS fresh application pod recovered completed uploads", flush=True)
        if args.boot_arch:
            # The original forwarded pod can disappear during a Helm rollout.
            with box.forward():
                box.request(token, "POST", vm + "/stop", headers=headers, expected=202)
            box.kube("-n", ns, "wait", "--for=delete", "vmi/guest", "--timeout=" + str(args.timeout) + "s")


if __name__ == "__main__":
    cli = parser(__doc__)
    ingress_options(cli)
    cli.add_argument("--qcow2", required=True, type=Path)
    cli.add_argument("--raw-sha256", required=True)
    cli.add_argument("--iso", required=True, type=Path)
    cli.add_argument("--storage-class", required=True)
    cli.add_argument("--verifier-image", default="busybox:1.36.1")
    cli.add_argument("--helm-rollback", action="store_true")
    cli.add_argument("--block", action="store_true")
    cli.add_argument("--keep", action="store_true", help="retain the printed fixture namespace for inspection")
    cli.add_argument("--placement-node", help="exercise reviewed placement and delayed binding on this host")
    cli.add_argument("--placement-port", type=int, help="loopback local-profile app on the same test cluster")
    cli.add_argument("--boot-cycles", type=int, default=1, help="Cold boots with fresh instance, serial and VNC checks")
    cli.add_argument("--boot-arch", choices=("arm64", "amd64"))
    cli.add_argument("--screenshot", type=Path, help="save the second VNC framebuffer as PNG (requires Pillow)")
    seed = cli.add_mutually_exclusive_group()
    seed.add_argument("--first-boot-hostname", help="check the admitted NoCloud hostname before boot")
    seed.add_argument("--cirros-seed", action="store_true", help="supply local NoCloud metadata to a CirrOS guest")
    cli.add_argument("--serial-marker", default="login:")
    cli.add_argument("--timeout", type=int, default=300)
    args = cli.parse_args()
    if args.boot_cycles < 1 or (args.boot_cycles > 1 and not args.boot_arch):
        cli.error("provide a positive cycle count and --boot-arch for repeated boots")
    if bool(args.placement_node) != bool(args.placement_port):
        cli.error("provide both --placement-node and --placement-port")
    if args.placement_node and (args.ingress_url or args.block):
        cli.error("placement checks use the forwarded service and a filesystem class")
    if args.ingress_url and args.boot_arch:
        cli.error("the console probe requires the local service forward")
    box = Sandbox(args)
    with box.forward():
        run(box, args)
