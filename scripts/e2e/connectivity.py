"""Match a disposable guest's serial boot ID to HTTP responses through its ClusterIP."""
import base64
import gzip
import json
import re
import subprocess
from pathlib import Path
import time


def guest_spec(spec, name, image):
    # The small CirrOS build lacks httpd. Supply the matching static binary on vdc.
    script = """#!/bin/sh
set -eu
mkdir -p /tmp/site /tmp/tools
mount -t iso9660 -o ro /dev/vdc /tmp/tools
gzip -dc /tmp/tools/http.gz >/tmp/busybox
chmod 755 /tmp/busybox
echo NAME-$(cat /proc/sys/kernel/random/boot_id) >/tmp/site/index.html
/tmp/busybox httpd -p 8080 -h /tmp/site
(while true; do cat /tmp/site/index.html >/dev/console; sleep 2; done) &
""".replace("NAME", name)
    spec["runStrategy"] = "Always"
    guest = spec["template"]["spec"]
    guest["domain"]["devices"] = dict(
        disks=[dict(name=d, disk=dict(bus="virtio")) for d in ("root", "init", "tools")],
        interfaces=[dict(name="default", masquerade={}, ports=[dict(port=8080)])])
    guest["networks"] = [dict(name="default", pod={})]
    guest["volumes"] = [dict(name="root", containerDisk=dict(image=image)),
                        dict(name="init", cloudInitNoCloud=dict(userData=script)),
                        dict(name="tools", configMap=dict(name=name))]


def read_marker(conn, name, timeout):
    pattern = re.compile(rb"(?:^|[\r\n])(" + re.escape(name.encode()) +
                         rb"-[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12})[\r\n]")
    deadline = time.monotonic() + timeout
    data = b""
    while time.monotonic() < deadline:
        part = conn.recv()
        if not isinstance(part, bytes) or not part:
            break
        data = (data + part)[-16384:]
        match = pattern.search(data)
        if match:
            return match[1].decode()
    raise RuntimeError("no guest boot marker on serial console")


def move_request(review, instance_uid, arch, names):
    if review.get("instanceUID") != instance_uid or review.get("migrationReason"):
        raise RuntimeError(review.get("migrationReason") or "instance changed before migration")
    for name in names:
        for target in review.get("targets", []):
            if (target["name"] == name and target.get("uid") and target["architecture"] == arch
                    and not target.get("reason")):
                return dict(resourceVersion=review["resourceVersion"], instanceUID=instance_uid,
                            instanceVersion=review["instanceVersion"], node=name, nodeUID=target["uid"])
    raise RuntimeError("no requested migration destination is eligible")


def cancellation(review, identity, transfer, destination):
    move = review.get("migration") or {}
    if (review.get("instanceUID") != identity or not transfer or move.get("uid") != transfer
            or move.get("target") != destination or move.get("mode") != "PreCopy"
            or move.get("cancelReason") != "" or not move.get("active")
            or not move.get("name") or not move.get("resourceVersion")):
        return None
    return dict(instanceUID=identity, name=move["name"], uid=transfer, resourceVersion=move["resourceVersion"])


def instance_status(box, name, identity):
    instance = box.owned("vmi", name, identity)
    if not instance:
        raise RuntimeError("original guest instance disappeared")
    return instance["status"]


def verify_outcome(cancel, requested, result, host, source, destination):
    if cancel:
        if not requested or result != "cancelled" or host != source:
            raise RuntimeError("requested cancellation on the original host was not confirmed")
    elif result != "moved" or host != destination:
        raise RuntimeError("migration did not reach the requested destination")


def await_move(box, name, uid, identity, destination):
    vm = "/vms/" + name
    transfer, requested = None, False
    deadline = time.monotonic() + box.args.timeout
    while time.monotonic() < deadline:
        current = instance_status(box, name, identity)
        state = current.get("migrationState", {})
        if not state.get("migrationUid"):
            time.sleep(0.5)
            continue
        transfer = transfer or state["migrationUid"]
        if transfer != state["migrationUid"]:
            raise RuntimeError("migration identity changed")
        if state.get("failed") or state.get("completed"):
            result = "failed" if state.get("failed") else "moved"
            if state.get("abortStatus") == "Succeeded":
                result = "cancelled"
            print("Observed migration outcome", result, flush=True)
            return transfer, requested, result
        if box.args.cancel_migration and not requested:
            review = box.api(vm + "/runtime", uid=uid)
            cancel = cancellation(review, identity, transfer, destination)
            if cancel:
                requested = box.try_cancel(vm, uid, cancel)
            if requested:
                print("Cancellation accepted, waiting for KubeVirt", flush=True)
        time.sleep(0.5 if box.args.cancel_migration else 2)
    raise TimeoutError("waiting for migration outcome")


def check_continuity(marker, serial, http):
    # A stalled serial stream must not hide an independent network result.
    errors = []
    for label, probe in (("HTTP", http), ("serial", serial)):
        try:
            result = probe()
            if label == "serial" and result != marker:
                raise RuntimeError("guest boot ID changed")
            print("PASS post-request", label, flush=True)
        except Exception as exc:
            errors.append(label + " failed (" + type(exc).__name__ + ")")
            print(errors[-1], flush=True)
    if errors:
        raise RuntimeError(", ".join(errors))


def run(box, name):
    from websocket import create_connection
    ns = box.args.namespace
    origin = f"127.0.0.1:{box.port}"
    vm = "/vms/" + name
    serial = vm + "/consoles/serial"

    def observe(uid):
        ticket = box.api(serial + "/tickets", "POST", uid=uid, status=201)["ticket"]
        url = f"ws://{origin}/api/v1/namespaces/{ns}{serial}/stream?ticket={ticket}"
        conn = create_connection(url, origin="http://" + origin, subprotocols=["binary"], timeout=90)
        try:
            return read_marker(conn, name, 90)
        finally:
            conn.close()

    data = gzip.compress(box.args.guest_busybox.read_bytes(), mtime=0)
    if len(data) > 1048576:
        raise ValueError("compressed guest executable exceeds the ConfigMap limit")
    spec = box.network_guest()
    guest_spec(spec, name, box.args.guest_image)
    manifest = dict(apiVersion="v1", kind="ConfigMap", metadata=dict(name=name, namespace=ns),
                    binaryData={"http.gz": base64.b64encode(data).decode()})
    config = json.loads(box.kube("create", "-f", "-", "-o", "json", manifest=manifest))
    config_uid = config["metadata"]["uid"]
    print("Created configmap", name, config_uid, flush=True)
    try:
        with box.fixture("vm", name, spec) as uid:
            box.wait("guest readiness", lambda: box.owned("vm", name, uid).get("status", {}).get("ready"))
            instance = box.get("vmi", name)
            if instance["spec"]["architecture"] != box.args.arch or (
                    box.args.placement_node and instance["status"]["nodeName"] != box.args.placement_node):
                raise RuntimeError("unexpected guest placement")
            marker = observe(uid)
            if observe(uid) != marker:
                raise RuntimeError("guest boot ID changed across console reconnect")
            print("PASS serial reconnect", box.args.arch, flush=True)
            if box.args.browser_console:
                script = Path(__file__).resolve().parents[2] / "web/tests/live-console.mjs"
                subprocess.run(["node", str(script), str(box.port), ns, name, marker], check=True, timeout=210)
            path = vm + "/services"
            review = box.api(path, uid=uid)
            if review.get("instanceUID") != instance["metadata"]["uid"]:
                raise RuntimeError("instance changed before publication")
            box.api(path, "POST", dict(resourceVersion=review["resourceVersion"], instanceUID=review["instanceUID"],
                                      name=name, type="ClusterIP", port=8080, targetPort=8080, protocol="TCP",
                                      confirmName=name, allowExternal=False, allowTemplateLabel=False), uid, 201)
            box.wait("ready Service endpoint", lambda: any(
                s["name"] == name and s.get("readyEndpoints") for s in box.api(path, uid=uid)["services"]))
            command = ['sh', '-ec', 'for i in 1 2 3; do test "$(wget -T 8 -qO- "$1")" = "$2"; sleep 1; done',
                       'verify', 'http://' + name + ':8080/', marker]
            pod = dict(restartPolicy="Never", automountServiceAccountToken=False, activeDeadlineSeconds=120,
                       containers=[dict(name="verify", image=box.args.verifier_image, command=command)])
            def readback(verifier):
                with box.fixture("pod", verifier, pod) as pod_uid:
                    def finished():
                        phase = box.owned("pod", verifier, pod_uid).get("status", {}).get("phase")
                        if phase == "Failed":
                            raise RuntimeError("HTTP readback did not match the serial boot marker")
                        return phase == "Succeeded"
                    box.wait("three matching guest HTTP reads", finished)
                    print("PASS HTTP boot ID readback", flush=True)

            readback(name + "-verify")
            if box.args.migration_target:
                identity = instance["metadata"]["uid"]
                review = box.api(vm + "/runtime", uid=uid)
                move = move_request(review, identity, box.args.arch, box.args.migration_target)
                print("Requested destination", move["node"], flush=True)
                box.api(vm + "/migrate", "POST", move, uid, 202)

                transfer, requested, result = await_move(box, name, uid, identity, move["node"])
                if result == "failed":
                    report = box.api(vm + "/diagnostics?uid=" + uid)
                    print("Migration failed. Diagnostic codes", [f["code"] for f in report.get("findings", [])],
                          flush=True)
                check_continuity(marker, lambda: observe(uid), lambda: readback(name + "-after"))
                final = instance_status(box, name, identity)
                if final.get("migrationState", {}).get("migrationUid") != transfer:
                    raise RuntimeError("migration changed during readback")
                verify_outcome(box.args.cancel_migration, requested, result, final["nodeName"],
                               instance["status"]["nodeName"], move["node"])
                print("PASS", result, "with same instance, serial boot ID and guest HTTP response", flush=True)
        box.wait("instance Service collection", lambda: not box.get("service", name))
    finally:
        box.delete_owned(f"/api/v1/namespaces/{ns}/configmaps/{name}", config_uid)
