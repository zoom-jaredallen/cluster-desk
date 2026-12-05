"""Exercise advanced VM edits, instance types, guest reads and optional live operations.

Use a disposable namespace and a local Cluster Desk endpoint connected to the
same lab. The optional release mode runs namespaced calls through a scoped
service identity. Only migration requires local node discovery.
"""

import contextlib
import json

from sandbox import Sandbox, parser, until


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def rule(group, resources, verbs):
    return dict(apiGroups=[group], resources=resources.split(), verbs=verbs.split())


def run(args):
    local = Sandbox(args)
    local.port = args.local_port
    check(local.request(None, "GET", "/api/v1/session")["mode"] == "local", "expected loopback profile")
    box = Sandbox(args) if args.service else local
    with box.forward() if args.service else contextlib.nullcontext(), box.namespace() as ns:
        token = (
            box.identity(
                ns,
                [
                    rule(
                        "kubevirt.io",
                        "virtualmachines virtualmachineinstances virtualmachineinstancemigrations",
                        "get list",
                    ),
                    rule("kubevirt.io", "virtualmachines", "create patch"),
                    rule("instancetype.kubevirt.io", "virtualmachineinstancetypes", "get list"),
                    rule("cdi.kubevirt.io", "datavolumes", "create get list"),
                    rule("", "pods persistentvolumeclaims", "list"),
                    rule("subresources.kubevirt.io", "virtualmachineinstances/guestosinfo", "get"),
                    rule(
                        "subresources.kubevirt.io",
                        "virtualmachines/start virtualmachines/stop virtualmachines/addvolume virtualmachines/removevolume",
                        "update",
                    ),
                ],
            )
            if args.service
            else None
        )
        root = "/api/v1/namespaces/" + ns
        path = root + "/vms/guest"

        def get(resource):
            return json.loads(box.kube("-n", ns, "get", resource, "-o", "json"))

        box.create(
            dict(
                apiVersion="instancetype.kubevirt.io/v1beta1",
                kind="VirtualMachineInstancetype",
                metadata=dict(name="small"),
                spec=dict(
                    cpu=dict(guest=1, dedicatedCPUPlacement=args.dedicated_cpu),
                    memory=dict(guest="512Mi"),
                ),
            ),
            ns,
        )
        disk = box.request(
            token,
            "POST",
            root + "/disks",
            dict(name="scratch", capacityGiB=1, storageClass=args.storage_class, volumeMode="Filesystem"),
            expected=201,
        )
        binding = box.kube("get", "sc/" + args.storage_class, "-o", "jsonpath={.volumeBindingMode}")
        if binding == "WaitForFirstConsumer":
            check(args.node, "Delayed binding needs --node")
            node = json.loads(box.kube("get", "node/" + args.node, "-o", "json"))
            box.create(
                dict(
                    apiVersion="v1",
                    kind="Pod",
                    metadata=dict(name="bind"),
                    spec=dict(
                        restartPolicy="Never",
                        automountServiceAccountToken=False,
                        nodeSelector={
                            "kubernetes.io/hostname": node["metadata"]["labels"]["kubernetes.io/hostname"]
                        },
                        tolerations=[
                            dict(key=t["key"], operator="Equal", value=t.get("value", ""), effect=t["effect"])
                            for t in node["spec"].get("taints", [])
                            if t["effect"] == "NoSchedule"
                        ],
                        containers=[
                            dict(
                                name="wait",
                                image="busybox:1.36.1",
                                command=["true"],
                                volumeMounts=[dict(name="disk", mountPath="/data", readOnly=True)],
                            )
                        ],
                        volumes=[
                            dict(name="disk", persistentVolumeClaim=dict(claimName="scratch", readOnly=True))
                        ],
                    ),
                ),
                ns,
            )
        until(lambda: get("dv/scratch").get("status", {}).get("phase") == "Succeeded", 240, "blank disk")
        if binding == "WaitForFirstConsumer":
            box.kube("-n", ns, "delete", "pod/bind", "--wait=true")
        types = box.request(token, "GET", root + "/instance-types")
        item = next(t for t in types["items"] if t["scope"] == "namespace" and t["name"] == "small")
        ref = {k: item[k] for k in ("name", "scope", "uid", "resourceVersion")}
        spec = dict(
            name="sized",
            architecture=args.arch,
            disk="scratch",
            expectedDiskUID=disk["uid"],
            cpu=0,
            memoryGiB=0,
            instanceType=ref,
        )
        box.request(
            token, "POST", root + "/vms", dict(spec, instanceType=dict(ref, uid="stale")), expected=409
        )
        box.request(token, "POST", root + "/vms", spec, expected=201)
        check(get("vm/sized")["spec"]["instancetype"]["name"] == "small", "missing instance type")
        box.kube("-n", ns, "delete", "vm/sized", "--wait=true")
        print("PASS native instance type admission and stale reference rejection", flush=True)

        domain = dict(
            cpu=dict(cores=1),
            resources=dict(requests=dict(memory="512Mi")),
            devices=dict(
                disks=[dict(name="root", disk=dict(bus="virtio"), bootOrder=1)],
                interfaces=[dict(name="default", masquerade={})],
            ),
        )
        guest = dict(
            architecture=args.arch,
            nodeSelector={"kubernetes.io/arch": args.arch},
            domain=domain,
            networks=[dict(name="default", pod={})],
            volumes=[dict(name="root", emptyDisk=dict(capacity="128Mi"))],
        )
        if args.prefer_node:
            host = json.loads(box.kube("get", "node/" + args.prefer_node, "-o", "json"))
            term = dict(
                key="kubernetes.io/hostname",
                operator="In",
                values=[host["metadata"]["labels"]["kubernetes.io/hostname"]],
            )
            preferred = [dict(weight=100, preference=dict(matchExpressions=[term]))]
            guest["affinity"] = dict(
                nodeAffinity=dict(preferredDuringSchedulingIgnoredDuringExecution=preferred)
            )
        if args.node:
            node = json.loads(box.kube("get", "node/" + args.node, "-o", "json"))
            guest["nodeSelector"]["kubernetes.io/hostname"] = node["metadata"]["labels"][
                "kubernetes.io/hostname"
            ]
            guest["tolerations"] = [
                dict(key=t["key"], value=t.get("value", ""), effect=t["effect"], operator="Equal")
                for t in node["spec"].get("taints", [])
                if t["effect"] == "NoSchedule"
            ]
        box.create(
            dict(
                apiVersion="kubevirt.io/v1",
                kind="VirtualMachine",
                metadata=dict(name="guest"),
                spec=dict(runStrategy="Halted", template=dict(spec=guest)),
            ),
            ns,
        )
        until(
            lambda: get("vm/guest").get("status", {}).get("printableStatus") == "Stopped", 120, "stopped VM"
        )
        headers = {"X-ClusterDesk-VM-UID": get("vm/guest")["metadata"]["uid"]}

        def api(method, suffix, data=None, expected=200, placement=False):
            target = local if placement else box
            return target.request(
                None if placement else token,
                method,
                path + "/" + suffix,
                data,
                headers=headers,
                expected=expected,
            )

        cfg = api("GET", "settings")
        change = dict(resourceVersion=cfg["resourceVersion"], topology=dict(cores=2, sockets=1, threads=1))
        if "uefi" in cfg.get("firmwareOptions", []) and cfg.get("firmware") != "uefi":
            change["firmware"] = "uefi"
        api("PATCH", "settings", change, 204)
        current = api("GET", "settings")
        check(current["topology"]["cores"] == 2, "CPU edit missing")
        if "firmware" in change:
            check(current["firmware"] == "uefi", "firmware edit missing")
        print("PASS hardware edit", sorted(change), flush=True)
        before = api("GET", "template-yaml")
        check("volumes:" not in before["document"], "volume sources exposed")
        edit = dict(before, document=before["document"] + "terminationGracePeriodSeconds: 5\n")
        preview = api("POST", "template-yaml", edit)
        check(
            any(c["path"] == "/terminationGracePeriodSeconds" for c in preview["changes"]),
            "missing difference",
        )
        check(
            "terminationGracePeriodSeconds" not in get("vm/guest")["spec"]["template"]["spec"],
            "dry run persisted",
        )
        api("PATCH", "template-yaml", dict(edit, review="stale"), 409)
        api("PATCH", "template-yaml", dict(edit, review=preview["review"]), 204)
        saved = get("vm/guest")["spec"]["template"]["spec"]
        check(
            saved["terminationGracePeriodSeconds"] == 5 and saved["volumes"][0]["name"] == "root",
            "unsafe edit",
        )
        print("PASS server preview, stale review refusal, apply and volume preservation", flush=True)
        # Keep the boot probe small on heterogeneous ARM cores after testing topology.
        cfg = api("GET", "settings")
        api(
            "PATCH",
            "settings",
            dict(resourceVersion=cfg["resourceVersion"], topology=dict(cores=1, sockets=1, threads=1)),
            204,
        )
        if args.dedicated_cpu:
            # Pin this disposable guest only. Heterogeneous cores can expose
            # different KVM register values when QEMU moves between cores.
            patch = [
                {"op": "add", "path": "/spec/template/spec/domain/cpu/dedicatedCpuPlacement", "value": True},
                {
                    "op": "add",
                    "path": "/spec/template/spec/domain/resources/limits",
                    "value": {"memory": "512Mi"},
                },
            ]
            box.kube("-n", ns, "patch", "vm/guest", "--type=json", "-p", json.dumps(patch))
        api("POST", "start", {}, 202)
        until(
            lambda: get("vm/guest").get("status", {}).get("printableStatus") == "Running", 180, "running VM"
        )
        report = api("GET", "guest")
        check("interfaces" in report, "missing guest interfaces")
        print("PASS running instance details, agent", report["agent"], flush=True)

        def revision(info):
            return {k: info[k] for k in ("resourceVersion", "instanceUID", "instanceVersion")}

        if args.migrate:
            info = api("GET", "runtime", placement=True)
            targets = [t for t in info["targets"] if not t.get("reason")]
            check(targets, info.get("migrationReason", "no migration target"))
            check(all(t.get("architecture") == args.arch for t in targets), "cross-architecture target")
            target = (
                next((t for t in targets if t["name"] == args.destination), None)
                if args.destination
                else targets[0]
            )
            check(target, "requested migration destination is unavailable")
            print("Migration destination", target["name"], flush=True)
            move = dict(revision(info), node=target["name"], nodeUID=target["uid"])
            api("POST", "migrate", dict(move, nodeUID="stale"), 409, placement=True)
            api("POST", "migrate", move, 202, placement=True)

            def moved():
                v = get("vmi/guest")
                state = v["status"].get("migrationState", {})
                check(not state.get("failed"), state.get("failureReason", "migration failed"))
                return (
                    state.get("completed")
                    and v["metadata"]["uid"] == move["instanceUID"]
                    and v["status"]["nodeName"] == target["name"]
                )

            until(moved, 240, "migration to reviewed host")
            print("PASS same-architecture live migration with unchanged instance identity", flush=True)
        if args.hotplug:

            def option(action):
                info = api("GET", "runtime")
                for d in info["disks"]:
                    if d["name"] == "scratch" and d["action"] == action:
                        return dict(
                            revision(info),
                            action=action,
                            disk=d["name"],
                            diskUID=d["uid"],
                            claimUID=d["claimUID"],
                        )
                return None

            def refresh(previous):
                # Status updates can advance resourceVersion during the negative check.
                current = option(previous["action"])
                check(
                    current
                    and all(current[k] == previous[k] for k in ("instanceUID", "diskUID", "claimUID")),
                    "hotplug target changed after negative check",
                )
                return current

            attach = until(lambda: option("attach"), 90, "eligible disk")
            api("POST", "hotplug", dict(attach, claimUID="stale"), 409)
            api("POST", "hotplug", refresh(attach), 202)
            detach = until(lambda: option("detach"), 180, "attached disk ready")
            api("POST", "hotplug", detach, 400)
            # This empty firmware-only fixture has no guest OS or mounted filesystems.
            api("POST", "hotplug", dict(refresh(detach), unmounted=True), 202)
            until(lambda: option("attach"), 180, "detached disk reusable")
            check(get("pvc/scratch")["metadata"]["uid"] == attach["claimUID"], "claim changed")
            print("PASS live attach, ready target, confirmed detach and retained PVC", flush=True)
        api("POST", "stop", {}, 202)
        until(lambda: get("vm/guest").get("status", {}).get("printableStatus") == "Stopped", 180, "shutdown")


if __name__ == "__main__":
    cli = parser(__doc__)
    cli.add_argument("--local-port", type=int, required=True)
    cli.add_argument("--service", action="store_true")
    cli.add_argument("--arch", choices=["arm64", "amd64"], required=True)
    cli.add_argument("--node", help="Optional fixed fixture host for local storage")
    cli.add_argument("--storage-class", required=True)
    cli.add_argument("--prefer-node", help="Soft source host preference that still permits migration")
    cli.add_argument(
        "--dedicated-cpu", action="store_true", help="Request dedicated CPUs for the instance type and boot probe"
    )
    cli.add_argument("--destination", help="Require this eligible migration target")
    cli.add_argument("--migrate", action="store_true")
    cli.add_argument("--hotplug", action="store_true")
    args = cli.parse_args()
    if args.migrate and args.node:
        cli.error("Use --prefer-node instead of a fixed host for migration")
    if args.destination and not args.migrate:
        cli.error("--destination requires --migrate")
    run(args)
