"""Opt-in guest, console and snapshot trial against a loopback Cluster Desk candidate."""

import argparse
import hashlib
import json
import re
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from consoles import probe
from namespace_trial import NamespaceTrial, require, wait
from security_groups import IMAGE, READER

VM = "virtualmachines.kubevirt.io"
SNAP = "virtualmachinesnapshots.snapshot.kubevirt.io"
CLONE = "virtualmachineclones.clone.kubevirt.io"
PVC = "persistentvolumeclaims"
POD = "pods"
SOURCE = "guest"


def storage_hosts(nodes, drivers, arch, provisioner):
    matching = {
        n["metadata"]["name"]
        for n in nodes
        if n["metadata"]["labels"].get("kubernetes.io/arch") == arch
    }
    return {
        n["metadata"]["name"]
        for n in drivers
        if n["metadata"]["name"] in matching
        and any(d["name"] == provisioner for d in n["spec"].get("drivers") or [])
    }


def guest(arch, disk, tolerate):
    selector = {"kubernetes.io/arch": arch}
    cpu = {"cores": 1}
    resources = {"requests": {"memory": "512Mi", "cpu": "100m"}}
    if arch == "arm64":
        selector["kubevirt.io/cpumanager"] = "true"
        cpu.update(dedicatedCpuPlacement=True)
        resources["requests"]["cpu"] = "1"
        resources["limits"] = resources["requests"].copy()
    script = """#!/bin/sh
(while true; do echo "DESK $(uname -m) $(cat /proc/sys/kernel/random/boot_id)" >/dev/console; sleep 2; done) &
"""
    volumes = [
        {"name": "root", "containerDisk": {"image": IMAGE}},
        {"name": "init", "cloudInitNoCloud": {"userData": script}},
    ]
    if disk:
        volumes.append({"name": "data", "persistentVolumeClaim": {"claimName": "data"}})
    devices = {
        "disks": [{"name": v["name"], "disk": {"bus": "virtio"}} for v in volumes],
        "interfaces": [{"name": "default", "masquerade": {}}],
    }
    spec = {
        "architecture": arch,
        "nodeSelector": selector,
        "domain": {
            "cpu": cpu,
            "memory": {"guest": "512Mi"},
            "resources": resources,
            "devices": devices,
        },
        "volumes": volumes,
        "networks": [{"name": "default", "pod": {}}],
    }
    if tolerate:
        key, value = tolerate.split("=", 1)
        spec["tolerations"] = [
            {"key": key, "value": value, "operator": "Equal", "effect": "NoSchedule"}
        ]
    return {
        "apiVersion": "kubevirt.io/v1",
        "kind": "VirtualMachine",
        "metadata": {"name": SOURCE},
        "spec": {"runStrategy": "Manual", "template": {"spec": spec}},
    }


def check_grant(grant, uid, instance):
    require(
        grant.get("uid") == uid and grant.get("instanceUID") == instance,
        "Console identity mismatch",
    )
    return grant["ticket"]


def copied_disk(volumes):
    claims = [
        v.get("persistentVolumeClaim", {}).get("claimName")
        for v in volumes
        if v["name"] == "data"
    ]
    require(
        len(claims) == 1 and claims[0] and claims[0] != "data",
        "Expected an independent restored disk",
    )
    return claims[0]


def request(port, path, uid, body=None, instance=None, expected=200):
    headers = {
        "X-ClusterDesk-Request": "1",
        "Content-Type": "application/json",
        "X-ClusterDesk-VM-UID": uid,
    }
    if instance:
        headers["X-ClusterDesk-Instance-UID"] = instance
    req = urllib.request.Request(
        f"http://127.0.0.1:{port}" + path,
        headers=headers,
        data=json.dumps(body).encode() if body is not None else None,
    )
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            code, raw = r.status, r.read()
    except urllib.error.HTTPError as e:
        code, raw = e.code, e.read()
    require(code == expected, f"{path} returned {code}, expected {expected}")
    return json.loads(raw) if raw else {}


def connect(port, ids, path, mode, timeout):
    from websocket import create_connection

    path += "/consoles/" + mode
    grant = request(port, path + "/tickets", ids[0], {}, ids[1], 201)
    ticket = check_grant(grant, *ids)
    host = f"127.0.0.1:{port}"
    return create_connection(
        f"ws://{host}{path}/stream?" + urllib.parse.urlencode({"ticket": ticket}),
        subprotocols=["binary"],
        timeout=timeout,
        origin="http://" + host,
    )


class Trial(NamespaceTrial):
    prefix = "desk-virt-"
    mark = "clusterdesk.local/virtualization-trial"

    def create(self, kind, obj):
        self.guard()
        meta = json.loads(self.k("create", "-f", "-", "-o", "json", body=obj))[
            "metadata"
        ]
        self.state["objects"][kind + "/" + meta["name"]] = meta["uid"]
        self.save()

    def exists(self, kind, name):
        return bool(self.k("get", kind, name, "--ignore-not-found", "-o", "name"))

    def remove(self, kind, name):
        key = kind + "/" + name
        if key not in self.state["objects"] or not self.exists(kind, name):
            return
        obj = self.owned(kind, name)
        version = obj["apiVersion"]
        base = "/apis/" if "/" in version else "/api/"
        self.delete(
            f"{base}{version}/namespaces/{self.ns}/{kind.split('.')[0]}/{name}",
            obj["metadata"]["uid"],
        )
        wait("Removed " + key, lambda: not self.exists(kind, name))

    def target(self, name):
        return f"/api/v1/namespaces/{self.ns}/vms/{name}", self.owned(VM, name)[
            "metadata"
        ]["uid"]

    def call(self, name, suffix, body=None, expected=200):
        path, uid = self.target(name)
        return request(self.args.port, path + suffix, uid, body, expected=expected)

    def setup(self):
        if self.args.disk:
            sc = self.get("storageclass", self.args.storage_class)
            nodes = json.loads(self.k("get", "nodes", "-o", "json"))["items"]
            drivers = json.loads(self.k("get", "csinodes", "-o", "json"))["items"]
            require(
                storage_hosts(nodes, drivers, self.args.arch, sc["provisioner"]),
                "No host of the requested architecture advertises this CSI driver",
            )
        self.setup_namespace()
        self.state.update(arch=self.args.arch, disk=self.args.disk)
        self.save()
        if self.args.disk:
            require(
                sc.get("reclaimPolicy") == "Delete",
                "Need disposable storage with Delete reclamation",
            )
            self.create(
                PVC,
                {
                    "apiVersion": "v1",
                    "kind": "PersistentVolumeClaim",
                    "metadata": {"name": "data"},
                    "spec": {
                        "storageClassName": self.args.storage_class,
                        "accessModes": ["ReadWriteOnce"],
                        "volumeMode": "Filesystem",
                        "resources": {"requests": {"storage": "1Gi"}},
                    },
                },
            )
            self.marker("data", "A", write=True, initialize=True)
        self.create(
            VM, guest(self.state["arch"], self.state["disk"], self.args.tolerate)
        )

    def marker(self, claim, value, write=False, initialize=False):
        self.owned(PVC, claim)
        require(
            not self.k("get", "vmi", "-o", "name"),
            "Stop trial guests before mounting a claim",
        )
        require(not write or claim == "data", "Only seed the original trial disk")
        marker = self.ns + "-" + value
        digest = hashlib.sha256(marker.encode() + bytes(4096 - len(marker))).hexdigest()
        cmd = "cd /disk\n"
        if initialize:
            cmd += "test ! -e disk.img\ndd if=/dev/zero of=disk.img bs=1M count=1 seek=799\nchown 107:107 disk.img\n"
        if write:
            cmd += f"test -f disk.img && test ! -L disk.img || exit 1\nprintf %s {marker} | dd of=disk.img conv=notrunc\n"
        cmd += f'test "$(dd if=disk.img bs=4096 count=1 | sha256sum | cut -d" " -f1)" = {digest}'
        cmd += "\nsha256sum disk.img"
        container = {
            "name": "check",
            "image": READER,
            "command": ["sh", "-ec", cmd],
            "volumeMounts": [
                {"name": "data", "mountPath": "/disk", "readOnly": not write}
            ],
            "securityContext": {
                "allowPrivilegeEscalation": False,
                "readOnlyRootFilesystem": True,
            },
        }
        spec = {
            "automountServiceAccountToken": False,
            "restartPolicy": "Never",
            "containers": [container],
            "volumes": [
                {
                    "name": "data",
                    "persistentVolumeClaim": {
                        "claimName": claim,
                        "readOnly": not write,
                    },
                }
            ],
        }
        self.create(
            POD,
            {
                "apiVersion": "v1",
                "kind": "Pod",
                "metadata": {"name": "marker"},
                "spec": spec,
            },
        )
        phase = wait(
            "Marker reader finished",
            lambda: (
                p
                if (p := self.owned(POD, "marker")["status"]["phase"])
                in ("Succeeded", "Failed")
                else None
            ),
        )
        require(phase == "Succeeded", "Disk checksum check failed")
        self.owned(POD, "marker")
        full = self.k("logs", "marker").splitlines()[-1].split()[0]
        require(re.fullmatch("[0-9a-f]{64}", full), "Missing disk digest")
        print(claim, value, "disk SHA-256", full, flush=True)
        self.remove(POD, "marker")
        return full

    def power(self, name, action):
        self.call(name, "/" + action, {}, 202)
        if action == "stop":
            wait("Stopped", lambda: not self.exists("vmi", name))
        else:
            wait(
                "Ready",
                lambda: (
                    self.owned(VM, name).get("status", {}).get("ready")
                    and self.exists("vmi", name)
                ),
            )

    def console(self, name):
        path, uid = self.target(name)
        vmi = self.get("vmi", name)["metadata"]
        require(
            any(
                o.get("controller") and o["uid"] == uid for o in vmi["ownerReferences"]
            ),
            "Unexpected guest owner",
        )
        instance = vmi["uid"]
        previous = self.state.get("instance-" + name)
        if previous and previous != instance:
            request(
                self.args.port,
                path + "/consoles/serial/tickets",
                uid,
                {},
                previous,
                409,
            )
            print("Previous instance rejected")
        ids = (uid, instance)
        ws = connect(self.args.port, ids, path, "serial", 100)
        buf = b""
        try:
            end = time.monotonic() + 100
            while time.monotonic() < end:
                chunk = ws.recv()
                require(isinstance(chunk, bytes) and chunk, "Serial stream closed")
                buf = (buf + chunk)[-16384:]
                m = re.search(rb"DESK (aarch64|x86_64) ([a-f0-9-]{36})", buf)
                if m:
                    break
            else:
                raise TimeoutError("Guest boot marker")
        finally:
            ws.close()
        arch, boot = [s.decode() for s in m.groups()]
        require(
            arch == {"arm64": "aarch64", "amd64": "x86_64"}[self.state["arch"]],
            "Guest architecture mismatch",
        )
        print(arch, boot, flush=True)
        probe(self.args.port, ids, path, boot, 45, connect=connect)
        self.state["instance-" + name] = instance
        self.save()
        return instance, boot

    def destinations(self):
        report = self.call(SOURCE, "/runtime")
        print("Source", report["node"], report.get("migrationReason", ""), flush=True)
        for node in report["targets"]:
            print(node["name"], node.get("reason") or "candidate", flush=True)
        return report

    def migrate(self):
        require(
            self.args.to,
            "Select an explicit --to destination after reviewing destinations",
        )
        before = self.console(SOURCE)
        old = self.destinations().get("migration", {}).get("uid")

        def move(target, stale=False, expected=409):
            r = self.call(SOURCE, "/runtime")
            require(r["instanceUID"] == before[0], "Running instance changed")
            node = next(n for n in r["targets"] if n["name"] == target)
            if expected == 202:
                require(
                    not r.get("migrationReason") and not node.get("reason"),
                    "Blocked destination",
                )
            body = {
                k: r[k] for k in ("resourceVersion", "instanceUID", "instanceVersion")
            }
            body.update(node=target, nodeUID="stale" if stale else node["uid"])
            self.call(SOURCE, "/migrate", body, expected)

        review = self.call(SOURCE, "/runtime")
        for node in review["targets"]:
            if node["architecture"] and node["architecture"] != self.state["arch"]:
                require(node.get("reason"), "Cross-architecture destination advertised")
                move(node["name"])
                print("Cross-architecture request rejected")
                break
        move(self.args.to, stale=True)
        print("Stale destination rejected")
        move(self.args.to, expected=202)
        last = None

        def finished():
            nonlocal last
            r = self.call(SOURCE, "/runtime")
            m = r.get("migration", {})
            if not m.get("uid") or m["uid"] == old:
                return None
            if m["phase"] != last:
                last = m["phase"]
                print(last, m.get("stage"), m.get("nextStep"), flush=True)
            return r if last in ("Succeeded", "Failed", "Cancelled") else None

        final = wait("Migration finished", finished, 600)
        require(self.console(SOURCE) == before, "Guest identity or boot changed")
        require(
            last == "Succeeded" and final["node"] == self.args.to,
            "Migration did not reach requested node",
        )

    def snapshot(self):
        require(not self.exists("vmi", SOURCE), "Stop before snapshot")
        self.state["digest"] = self.marker("data", "A")
        self.save()
        self.call(SOURCE, "/recovery", {"action": "snapshot", "name": "point"}, 202)
        snap = self.remember(SNAP, "point")
        require(
            snap["metadata"]["annotations"]["clusterdesk.local/source-vm-uid"]
            == self.target(SOURCE)[1],
            "Snapshot source mismatch",
        )
        wait(
            "Snapshot ready",
            lambda: self.owned(SNAP, "point").get("status", {}).get("readyToUse"),
            600,
        )

    def coverage(self):
        uid = self.owned(SNAP, "point")["metadata"]["uid"]
        path = "/recovery/point/disks?snapshotUID="
        self.call(SOURCE, path + "stale", expected=409)
        report = self.call(SOURCE, path + uid)
        print(
            report["coverage"],
            [(v["name"], v["state"]) for v in report["volumes"]],
            flush=True,
        )
        require(
            report["snapshotUID"] == uid
            and any(
                v["name"] == "data" and v["state"] == "ready" for v in report["volumes"]
            ),
            "Snapshot disk unverified",
        )
        return uid

    def restore(self):
        uid = self.coverage()
        self.marker("data", "B", write=True)
        body = {
            "action": "restore",
            "name": "copy",
            "snapshot": "point",
            "snapshotUID": "stale",
        }
        self.call(SOURCE, "/recovery", body, 409)
        body["snapshotUID"] = uid
        self.call(SOURCE, "/recovery", body, 202)
        self.remember(CLONE, "copy")
        wait("Copy created", lambda: self.exists(VM, "copy"), 600)
        self.identify_copy()

    def identify_copy(self):
        clone = self.owned(CLONE, "copy")
        require(
            clone["spec"]["source"]["name"] == "point"
            and clone["metadata"]["annotations"][
                "clusterdesk.local/source-snapshot-uid"
            ]
            == self.owned(SNAP, "point")["metadata"]["uid"],
            "Wrong clone source",
        )
        obj = self.get(VM, "copy")
        require(
            clone.get("status", {}).get("targetName") == "copy",
            "No clone target evidence",
        )
        claim = copied_disk(obj["spec"]["template"]["spec"]["volumes"])
        self.remember(VM, "copy")
        self.remember(PVC, claim)
        return claim

    def verify(self):
        claim = self.identify_copy()
        require(
            self.marker(claim, "A") == self.state["digest"],
            "Restored disk differs from snapshot source",
        )
        require(
            self.marker("data", "B") != self.state["digest"], "Source change was lost"
        )
        self.coverage()

    def cleanup(self):
        self.remove(POD, "marker")
        for kind, name in [
            (CLONE, "copy"),
            (VM, "copy"),
            (SNAP, "point"),
            (VM, SOURCE),
        ]:
            self.remove(kind, name)
        for key in list(self.state["objects"]):
            if key.startswith(PVC + "/"):
                self.remove(*key.split("/"))
        super().cleanup()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument(
        "stage",
        choices=[
            "setup",
            "start",
            "stop",
            "console",
            "snapshot",
            "destinations",
            "migrate",
            "coverage",
            "restore",
            "verify",
            "cleanup",
        ],
    )
    p.add_argument("--work", type=Path, required=True)
    p.add_argument("--kubeconfig", required=True)
    p.add_argument("--port", type=int, required=True)
    p.add_argument("--arch", choices=["amd64", "arm64"])
    p.add_argument("--disk", action="store_true")
    p.add_argument("--storage-class", default="longhorn")
    p.add_argument("--to")
    p.add_argument("--tolerate")
    p.add_argument("--name", default=SOURCE, choices=[SOURCE, "copy"])
    args = p.parse_args()
    if args.stage == "setup" and not args.arch:
        p.error("setup requires --arch")
    t = Trial(args)
    if args.stage in ("start", "stop"):
        t.power(args.name, args.stage)
    elif args.stage == "console":
        t.console(args.name)
    else:
        getattr(t, args.stage)()


if __name__ == "__main__":
    main()
