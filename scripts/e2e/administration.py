r"""Qualify the HTTPS management profile using unique disposable VM and disk names.

Supply an existing writable test namespace, matching kubeconfig, and private
password file. Requires websocket-client. Example:

  python3 -B scripts/e2e/administration.py --kubeconfig "$KUBECONFIG" \
    --ingress-url "$ORIGIN" --namespace "$LAB_NS" --password-file "$PASSWORD_FILE" \
    --arch arm64 --storage-class "$CLASS" --qcow2 "$IMAGE" --raw-sha256 "$SHA" --iso "$ISO"

Use --placement-node for delayed-binding storage. SHA covers the expanded
QCOW2 payload. Each run creates its own resources and never deletes a namespace.
An administrator login exercises metadata edits and retained-volume VM deletion.
The kubeconfig needs list, get and delete on apps/controllerrevisions for cleanup.
An operator login runs power and console tests, then verifies administrative denial.
"""

import argparse
import base64
import contextlib
import importlib.util
import json
import re
import uuid
from pathlib import Path
from urllib.parse import quote

from consoles import probe
from media import file_digest, upload
from sandbox import Sandbox, UnexpectedStatus, ingress_options, until


def require(check, message):
    if not check:
        raise RuntimeError(message)


class Application:
    """The browser ingress and kubectl must reference the same lab."""

    def __init__(self, box, username, password_file):
        if not box.ingress:
            raise ValueError("HTTPS ingress required")
        if not password_file.is_file() or password_file.stat().st_mode & 0o077:
            raise ValueError("Use a private password file (mode 0600)")
        password = password_file.read_text().rstrip("\r\n")
        if not username or ":" in username or not password:
            raise ValueError("Missing or invalid Basic login")
        self.user = username
        self.auth = "Basic " + base64.b64encode(f"{username}:{password}".encode()).decode("ascii")
        self.origin = box.args.ingress_url.rstrip("/")
        self.box = box
        self.kube = box.kube
        self.delete_owned = box.delete_owned

    def request(self, token, method, path, data=None, *, headers=None, **kwargs):
        require(token is None, "Expected the configured ingress identity")
        return self.box.request(
            None,
            method,
            path,
            data,
            headers={**(headers or {}), "Origin": self.origin, "Authorization": self.auth},
            include_error_body=False,
            **kwargs,
        )


def connect(app, token, vm, mode, timeout):
    from websocket import WebSocketException, create_connection

    path = vm + "/consoles/" + mode
    ticket = app.request(token, "POST", path + "/tickets", expected=201)["ticket"]
    uri = "wss://" + app.origin.removeprefix("https://") + path + "/stream?ticket=" + quote(ticket, safe="")
    try:
        socket = create_connection(
            uri,
            subprotocols=["binary"],
            timeout=timeout,
            origin=app.origin,
            header=["Authorization: " + app.auth],
            sslopt={"context": app.box.ingress[2]},
            redirect_limit=0,
        )
    except (WebSocketException, OSError, ValueError) as exc:
        # Never emit a console URL, password or upgrade response in logs.
        raise RuntimeError(
            f"{mode} connection failed ({type(exc).__name__}, HTTP {getattr(exc, 'status_code', None)})"
        ) from None
    if socket.status != 101:
        socket.close()
        raise RuntimeError("Expected a direct WebSocket upgrade")
    return socket


class Fixtures:
    def __init__(self, box, ns, timeout):
        self.box, self.ns, self.timeout = box, ns, timeout
        self.vm = None
        self.disks = {}
        self.revisions = {}

    def get(self, kind, name):
        raw = self.box.kube("-n", self.ns, "get", kind + "/" + name, "--ignore-not-found", "-o", "json")
        return json.loads(raw) if raw else None

    def record_disk(self, name, uid):
        require(uid and name not in self.disks, "Missing or duplicate disk identity")
        self.disks[name] = uid

    def record_vm(self, name, boot):
        vm = self.get("vm", name)
        volumes = vm["spec"]["template"]["spec"]["volumes"]
        require(any(v.get("dataVolume", {}).get("name") == boot for v in volumes), "Unexpected VM storage")
        self.owned("dv", boot, self.disks[boot])
        self.vm = name, vm["metadata"]["uid"]
        return self.vm[1]

    def owned(self, kind, name, uid):
        obj = self.get(kind, name)
        require(obj and obj["metadata"]["uid"] == uid, f"{kind}/{name} identity changed")
        return obj

    def claim_uid(self, name):
        claim = self.get("pvc", name)
        if not claim:
            return None
        owners = claim["metadata"].get("ownerReferences", [])
        require(
            any(o.get("uid") == self.disks[name] and o.get("kind") == "DataVolume" for o in owners),
            f"Unexpected PVC owner for {name}",
        )
        return claim["metadata"]["uid"]

    def remove(self, kind, name, uid, group, resource):
        self.box.delete_owned(f"/apis/{group}/namespaces/{self.ns}/{resource}/{name}", uid)
        until(lambda: not self.get(kind, name), self.timeout, kind + " cleanup")

    def vm_revisions(self):
        # KubeVirt keeps the previous VM spec here. Only fetch matching revisions.
        prefix = "revision-start-vm-" + self.vm[1] + "-"
        for resource in self.box.kube(
            "-n", self.ns, "get", "controllerrevisions.apps", "-o", "name"
        ).splitlines():
            name = resource.split("/")[-1]
            if name.startswith(prefix) and name[len(prefix) :].isdigit():
                obj = self.get("controllerrevision.apps", name)
                if obj:
                    yield name, obj["metadata"]

    def record_revisions(self):
        name, uid = self.vm
        expected = {
            "apiVersion": "kubevirt.io/v1",
            "kind": "VirtualMachine",
            "controller": True,
            "name": name,
            "uid": uid,
        }
        for key, metadata in self.vm_revisions():
            owners = metadata.get("ownerReferences", [])
            if len(owners) == 1 and all(owners[0].get(k) == v for k, v in expected.items()):
                self.revisions[key] = metadata["uid"]

    def cleanup_revisions(self):
        for name, metadata in self.vm_revisions():
            uid = metadata["uid"]
            require(
                self.revisions.get(name) == uid and not metadata.get("ownerReferences"),
                f"Inspect ControllerRevision {name} UID {uid} manually. Ownership changed or was never verified.",
            )
            print(f"Removing retained fixture ControllerRevision {name} UID {uid}", flush=True)
            path = f"/apis/apps/v1/namespaces/{self.ns}/controllerrevisions/{name}"
            self.box.kube(
                "delete",
                "--raw=" + path,
                "-f",
                "-",
                manifest={
                    "apiVersion": "v1",
                    "kind": "DeleteOptions",
                    "propagationPolicy": "Orphan",
                    "preconditions": {"uid": uid, "resourceVersion": metadata["resourceVersion"]},
                },
            )
            until(
                lambda name=name: not self.get("controllerrevision.apps", name),
                self.timeout,
                "revision cleanup",
            )

    def cleanup(self):
        if self.vm:
            name, uid = self.vm
            vm = self.get("vm", name)
            if vm:
                require(vm["metadata"]["uid"] == uid, "VM identity changed")
                self.remove("vm", name, uid, "kubevirt.io/v1", "virtualmachines")
            until(lambda: not self.get("vmi", name), self.timeout, "instance cleanup")
        for name, uid in self.disks.items():
            self.owned("dv", name, uid)
            self.claim_uid(name)
            self.remove("dv", name, uid, "cdi.kubevirt.io/v1beta1", "datavolumes")
            until(lambda name=name: not self.get("pvc", name), self.timeout, "claim cleanup")
        if self.vm:
            self.cleanup_revisions()
        print("PASS fixture resources removed, namespace preserved", flush=True)


def revision(info):
    return {key: info[key] for key in ("resourceVersion", "instanceUID", "instanceVersion")}


def delete_payload(info, name):
    return {key: info[key] for key in ("resourceVersion", "deleteReview", "ownedDisks", "retainedDisks")} | {
        "confirmName": name,
        "deleteOwnedDisks": False,
    }


def activity_matches(entry, ns, user, name, action):
    return (
        entry.get("actor") == user
        and entry.get("namespace") == ns
        and entry.get("resource") == name
        and entry.get("action") == "POST /api/v1/namespaces/{ns}/vms/{name}/" + action
        and entry.get("status") == 202
        and bool(entry.get("time"))
        and bool(entry.get("requestId"))
    )


def ready_instance(fixtures, arch, previous=None):
    name, vm_uid = fixtures.vm
    attempts = set()

    def poll():
        v = fixtures.get("vmi", name)
        if not v or v["metadata"]["uid"] == previous:
            return None
        uid = v["metadata"]["uid"]
        require(
            any(
                o.get("uid") == vm_uid and o.get("controller")
                for o in v["metadata"].get("ownerReferences", [])
            ),
            "Unexpected instance owner",
        )
        if uid not in attempts and attempts:
            print("WARNING replaced launch, attempt", len(attempts) + 1, flush=True)
        attempts.add(uid)
        status = v.get("status", {})
        if status.get("phase") != "Running" or not condition(v, "Ready"):
            return None
        node = status["nodeName"]
        host = fixtures.box.kube("get", "node/" + node, "-o", "jsonpath={.status.nodeInfo.architecture}")
        require(host == arch == v["spec"]["architecture"], "Guest and node architecture mismatch")
        return uid

    return until(poll, fixtures.timeout, "fresh running instance")


def condition(instance, kind):
    return any(
        c.get("type") == kind and c.get("status") == "True"
        for c in instance.get("status", {}).get("conditions", [])
    )


def exercise(app, fixtures, args, name, admin):
    ns = fixtures.ns
    boot, media = name + "-boot", name + "-iso"
    root = f"/api/v1/namespaces/{ns}/vms"
    vm = root + "/" + name
    for kind, key in (
        ("vm", name),
        ("vmi", name),
        ("dv", boot),
        ("dv", media),
        ("pvc", boot),
        ("pvc", media),
    ):
        require(fixtures.get(kind, key) is None, "Fixture name collision")

    args.first_consumer = (
        app.kube("get", "storageclass/" + args.storage_class, "-o", "jsonpath={.volumeBindingMode}")
        == "WaitForFirstConsumer"
    )
    require(args.placement_node or not args.first_consumer, "Delayed binding requires --placement-node")
    create = {
        "name": name,
        "architecture": args.arch,
        "cpu": 1,
        "memoryGiB": 1,
        "disk": boot,
        "hostname": name,
    }
    if args.placement_node:
        args.placement = app.request(None, "GET", "/api/v1/placement/nodes/" + args.placement_node)
        require(args.placement["architecture"] == args.arch, "Selected node architecture differs from guest")
        create["placement"] = args.placement
    args.block = False
    for path, disk, fmt, length, digest in [
        (args.qcow2, boot, "QCOW2", args.length, args.raw_sha256),
        (args.iso, media, "ISO", args.iso.stat().st_size, file_digest(args.iso)),
    ]:
        upload(
            app,
            args,
            None,
            ns,
            path,
            disk,
            fmt,
            length,
            digest,
            app if args.placement_node else None,
            on_created=fixtures.record_disk,
        )
    claims = {key: fixtures.claim_uid(key) for key in fixtures.disks}
    require(all(claims.values()), "Missing uploaded PVC")
    create["expectedDiskUID"] = fixtures.disks[boot]
    app.request(None, "POST", root, create, expected=201)
    uid = fixtures.record_vm(name, boot)

    def api(method, operation, data=None, expected=200):
        return app.request(
            None, method, vm + "/" + operation, data, expected=expected, headers={"X-ClusterDesk-VM-UID": uid}
        )

    def review():
        return api("GET", "administration")

    def stopped():
        v = fixtures.owned("vm", name, uid)
        return not fixtures.get("vmi", name) and v.get("status", {}).get("printableStatus") == "Stopped"

    api(
        "POST",
        "attachments",
        {"disk": media, "format": "ISO", "expectedVmUID": uid, "expectedDiskUID": fixtures.disks[media]},
        204,
    )
    until(stopped, args.timeout, "stopped fixture")
    api("POST", "start", expected=202)
    instance = ready_instance(fixtures, args.arch)
    probe(app, None, vm, args.serial_marker, args.timeout, connect=connect)
    print("PASS native placement, serial and VNC reconnect", flush=True)

    def action(op):
        def attempt():
            info = review()
            if op not in info["actions"]:
                fixtures.owned("vmi", name, instance)
                return False
            require(info["instanceUID"] == instance, "Instance changed during operation")
            try:
                api("POST", op, revision(info), 202)
            except UnexpectedStatus as e:
                if e.status != 409:
                    raise
                print("REVIEW", op, "conflict, checking current revision", flush=True)
                return False
            return True

        until(attempt, 90, "accepted " + op)

    for op in ("pause", "resume"):
        action(op)
        until(
            lambda op=op: condition(fixtures.owned("vmi", name, instance), "Paused") == (op == "pause"),
            90,
            op,
        )
        print("PASS", op, "observed on original instance", flush=True)
    action("restart")
    ready_instance(fixtures, args.arch, previous=instance)
    probe(app, None, vm, args.serial_marker, args.timeout, connect=connect)
    print("PASS restart produced a new instance and working consoles", flush=True)
    api("POST", "stop", expected=202)
    until(stopped, args.timeout, "stopped after restart")
    rows = app.request(None, "GET", "/api/v1/activity")["items"]
    for op in ("start", "pause", "resume", "restart", "stop"):
        require(
            any(activity_matches(row, ns, app.user, name, op) for row in rows), "Missing activity for " + op
        )
    print("PASS attributed power activity with HTTP status and request IDs", flush=True)

    if not admin:
        api(
            "PATCH",
            "administration",
            {"resourceVersion": review()["resourceVersion"], "runStrategy": "Manual"},
            403,
        )
        print("PASS operator denied administration. Administrator edits and deletion skipped", flush=True)
        return

    def edit(strategy):
        info = review()
        if info.get("editReason"):
            return False
        payload = {
            "resourceVersion": info["resourceVersion"],
            "runStrategy": strategy,
            "labels": {**(info.get("labels") or {}), "desk-test": name},
            "annotations": {**(info.get("annotations") or {}), "user.clusterdesk.io/desk-test": name},
        }
        try:
            api("PATCH", "administration", payload, 204)
        except UnexpectedStatus as e:
            if e.status != 409:
                raise
            print("REVIEW settings revision changed", flush=True)
            return False
        return True

    for strategy in ("Manual", "Halted"):
        until(lambda strategy=strategy: edit(strategy), 90, "reviewed administration edit")
        obj = fixtures.owned("vm", name, uid)
        require(
            obj["spec"].get("runStrategy") == strategy
            and obj["metadata"]["labels"].get("desk-test") == name
            and obj["metadata"]["annotations"].get("user.clusterdesk.io/desk-test") == name,
            "Saved VM metadata or run strategy differs from requested change",
        )
    print("PASS labels, annotations and Manual/Halted run strategy round trip", flush=True)

    def remove():
        info = review()
        if info.get("deleteReason"):
            return False
        require(
            not info["ownedDisks"] and set(info["retainedDisks"]) == set(fixtures.disks),
            "Retention review does not match the independent fixture disks",
        )
        fixtures.record_revisions()
        try:
            api("DELETE", "administration", delete_payload(info, name), 202)
        except UnexpectedStatus as e:
            if e.status != 409:
                raise
            print("REVIEW deletion revision changed", flush=True)
            return False
        return True

    until(remove, 90, "reviewed deletion")
    until(lambda: not fixtures.get("vm", name), args.timeout, "VM deletion")
    for disk, dv_uid in fixtures.disks.items():
        fixtures.owned("dv", disk, dv_uid)
        require(fixtures.claim_uid(disk) == claims[disk], "Retained PVC identity changed")
    print("PASS reviewed VM deletion retained both original DataVolumes and PVCs", flush=True)


def main():
    cli = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ingress_options(cli)
    cli.add_argument("--kubeconfig", type=Path, required=True)
    cli.add_argument("--namespace", required=True)
    cli.add_argument("--username", default="operator")
    cli.add_argument("--password-file", type=Path, required=True)
    cli.add_argument("--arch", choices=("arm64", "amd64"), required=True)
    cli.add_argument("--placement-node")
    cli.add_argument("--storage-class", required=True)
    cli.add_argument("--qcow2", type=Path, required=True)
    cli.add_argument("--raw-sha256", required=True)
    cli.add_argument("--iso", type=Path, required=True)
    cli.add_argument("--serial-marker", default="login:")
    cli.add_argument("--timeout", type=int, default=360)
    cli.add_argument("--verifier-image", default="busybox:1.36.1")
    args = cli.parse_args()
    if not args.ingress_url or not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", args.namespace):
        cli.error("Provide --ingress-url and a valid existing test namespace")
    if not args.iso.is_file() or not args.iso.stat().st_size or args.timeout <= 0:
        cli.error("Provide a nonempty ISO and a positive timeout")
    with args.qcow2.open("rb") as src:
        header = src.read(32)
    args.length = int.from_bytes(header[24:32], "big")
    if (
        not header.startswith(b"QFI\xfb")
        or any(header[8:16])
        or not args.length
        or not re.fullmatch("[0-9a-f]{64}", args.raw_sha256)
    ):
        cli.error("Provide a standalone QCOW2 and its expanded raw SHA-256")
    if importlib.util.find_spec("websocket") is None:
        cli.error("Install websocket-client for the serial and VNC probes")

    box = Sandbox(args)
    app = Application(box, args.username, args.password_file)
    session = app.request(None, "GET", "/api/v1/session")
    require(
        session.get("authenticated")
        and session.get("writable")
        and session.get("uploadConfigured")
        and session.get("username") == args.username
        and session.get("role") in ("operator", "administrator")
        and args.namespace in session.get("writeNamespaces", []),
        "Expected writable managed login with uploads in the selected namespace",
    )
    box.kube("get", "namespace/" + args.namespace)
    name = "desk-test-" + uuid.uuid4().hex[:16]
    print("Fixture", args.namespace, name, args.arch, session["role"], flush=True)
    fixtures = Fixtures(box, args.namespace, args.timeout)
    with contextlib.ExitStack() as stack:
        stack.callback(fixtures.cleanup)
        exercise(app, fixtures, args, name, session["role"] == "administrator")


if __name__ == "__main__":
    main()
