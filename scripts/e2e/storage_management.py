"""Run reviewed storage workflows against a disposable namespace in a mixed lab.

Use the release binary on loopback against the exact same cluster. The backup
stage sends synthetic bytes to the configured Longhorn backup store.
"""

import argparse
import json
import re
import secrets
import subprocess as sp
import time
import urllib.error
import urllib.request
from pathlib import Path

from security_groups import READER

MARK = "clusterdesk.local/storage-trial"
DRIVER = "driver.longhorn.io"


def require(ok, why):
    if not ok:
        raise RuntimeError(why)


def wait(label, fn, seconds=300):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        if result := fn():
            print(label, flush=True)
            return result
        time.sleep(3)
    raise TimeoutError(label)


def check_class(cls, kind):
    actual = cls.get("parameters", {}).get("type", "bak")
    require(
        cls["driver"] == DRIVER
        and cls["deletionPolicy"] == "Delete"
        and actual == kind,
        "Unexpected snapshot driver, type or retention",
    )


def compare(source, copy):
    require(
        re.fullmatch("[a-f0-9]{64}", source) and source == copy,
        "Restored checksum differs or is missing",
    )


class Trial:
    def __init__(self, args):
        self.args = args
        self.file = args.work / "trial.json"
        if args.stage == "setup":
            args.work.mkdir(mode=0o700, parents=True, exist_ok=False)
            self.ns = "desk-storage-" + secrets.token_hex(6)
            self.state = {"name": self.ns, "objects": {}, "volumes": {}, "contents": {}}
        else:
            self.state = json.loads(self.file.read_text())
            self.ns = self.state["name"]
            require(re.fullmatch("desk-storage-[a-f0-9]{12}", self.ns), "Invalid trial")
            self.guard()

    def save(self):
        tmp = self.file.with_suffix(".tmp")
        tmp.write_text(json.dumps(self.state))
        tmp.replace(self.file)

    def k(self, *args, body=None):
        return sp.check_output(
            ["kubectl", "--kubeconfig", self.args.kubeconfig, "-n", self.ns, *args],
            text=True,
            timeout=360,
            input=json.dumps(body) if body else None,
        ).strip()

    def get(self, kind, name):
        return json.loads(self.k("get", kind, name, "-o", "json"))

    def guard(self):
        meta = self.get("namespace", self.ns)["metadata"]
        require(
            meta["uid"] == self.state["uid"]
            and meta.get("labels", {}).get(MARK) == self.ns,
            "Trial namespace identity changed",
        )

    def remember(self, kind, name):
        obj = self.get(kind, name)
        key = kind + "/" + name
        uid = obj["metadata"]["uid"]
        require(self.state["objects"].setdefault(key, uid) == uid, "Fixture replaced")
        self.save()
        return obj

    def owned(self, kind, name):
        self.guard()
        obj = self.get(kind, name)
        require(
            self.state["objects"].get(kind + "/" + name) == obj["metadata"]["uid"],
            "Fixture identity changed",
        )
        return obj

    def delete(self, path, uid):
        self.guard()
        self.k(
            "delete",
            "--raw",
            path,
            "-f",
            "-",
            body={
                "apiVersion": "v1",
                "kind": "DeleteOptions",
                "preconditions": {"uid": uid},
            },
        )

    def api(self, path, body=None, expected=(200, 202)):
        self.guard()
        req = urllib.request.Request(
            f"http://127.0.0.1:{self.args.port}/api/v1/" + path,
            headers={"Content-Type": "application/json", "X-ClusterDesk-Request": "1"},
            data=json.dumps(body).encode() if body is not None else None,
        )
        try:
            with urllib.request.urlopen(req, timeout=45) as r:
                code, data = r.status, json.load(r)
        except urllib.error.HTTPError as e:
            code, data = e.code, json.load(e)
        require(
            code in expected,
            f"{path} HTTP {code}: " + str(data.get("message", ""))[:200],
        )
        return data

    @property
    def root(self):
        return "namespaces/" + self.ns + "/storage/"

    def reviewed(self, path, body):
        review = self.api(path, body, expected=(200,))
        confirm = {
            "name": body.get("destinationClaim", body["name"]),
            "token": review["token"],
            "expires": review["expires"],
        }
        return self.api(path, {**body, "confirm": confirm})

    def setup(self):
        check_class(self.get("volumesnapshotclass", self.args.snap), "snap")
        check_class(self.get("volumesnapshotclass", self.args.backup), "bak")
        sc = self.get("storageclass", "longhorn")
        require(
            sc["provisioner"] == DRIVER
            and sc["reclaimPolicy"] == "Delete"
            and sc.get("allowVolumeExpansion"),
            "Need disposable expandable Longhorn storage",
        )
        meta = json.loads(
            self.k(
                "create",
                "-f",
                "-",
                "-o",
                "json",
                body={
                    "apiVersion": "v1",
                    "kind": "Namespace",
                    "metadata": {"name": self.ns, "labels": {MARK: self.ns}},
                },
            )
        )["metadata"]
        self.state["uid"] = meta["uid"]
        self.save()
        for kind, name in [
            ("serviceaccount", "default"),
            ("configmap", "kube-root-ca.crt"),
        ]:
            wait(
                name,
                lambda kind=kind, name=name: self.k(
                    "get", kind, name, "--ignore-not-found", "-o", "name"
                ),
            )
            self.remember(kind, name)
        print("Created", self.ns)

    def create_claim(self, name, storage_class):
        self.reviewed(
            self.root + "claims/change",
            {
                "action": "create",
                "name": name,
                "storageClass": storage_class,
                "capacity": "1Gi",
                "accessMode": "ReadWriteOnce",
                "volumeMode": "Filesystem",
            },
        )
        self.remember("pvc", name)

    def bound(self, name):
        pvc = wait(name + " bound", lambda: self.bound_claim(name))
        pv = self.get("pv", pvc["spec"]["volumeName"])
        require(
            pv["spec"]["claimRef"]["uid"] == pvc["metadata"]["uid"]
            and pv["spec"]["persistentVolumeReclaimPolicy"] == "Delete",
            "Binding or reclaim mismatch",
        )
        self.state["volumes"][name] = pv["metadata"]["name"]
        self.save()
        return pv

    def bound_claim(self, name):
        obj = self.owned("pvc", name)
        return obj if obj.get("status", {}).get("phase") == "Bound" else None

    def mount(self, name, write=False, local=False, remount=False):
        self.owned("pvc", name)
        # Do not overwrite an existing file, including on a restored claim.
        command = (
            "test ! -e /data/source && dd if=/dev/urandom of=/data/source bs=1M count=4 2>/dev/null && sync && "
            if write
            else ""
        )
        command += "sha256sum /data/source && touch /tmp/ready && sleep 3600"
        pod = {
            "apiVersion": "v1",
            "kind": "Pod",
            "metadata": {"name": name, "labels": {MARK: self.ns}},
            "spec": {
                "automountServiceAccountToken": False,
                "restartPolicy": "Never",
                "terminationGracePeriodSeconds": 1,
                "nodeSelector": {"kubernetes.io/arch": "amd64" if local else "arm64"},
                "securityContext": {
                    "fsGroup": 65534,
                    "seccompProfile": {"type": "RuntimeDefault"},
                },
                "volumes": [
                    {
                        "name": "data",
                        "persistentVolumeClaim": {
                            "claimName": name,
                            "readOnly": not (write or remount),
                        },
                    },
                    {"name": "tmp", "emptyDir": {}},
                ],
                "containers": [
                    {
                        "name": "check",
                        "image": READER,
                        "command": ["sh", "-ec", command],
                        "securityContext": {
                            "runAsUser": 65534,
                            "runAsNonRoot": True,
                            "allowPrivilegeEscalation": False,
                            "readOnlyRootFilesystem": True,
                            "capabilities": {"drop": ["ALL"]},
                        },
                        "resources": {
                            "requests": {"cpu": "5m", "memory": "8Mi"},
                            "limits": {"memory": "32Mi"},
                        },
                        "volumeMounts": [
                            {
                                "name": "data",
                                "mountPath": "/data",
                                "readOnly": not (write or remount),
                            },
                            {"name": "tmp", "mountPath": "/tmp"},
                        ],
                        "readinessProbe": {
                            "exec": {"command": ["test", "-f", "/tmp/ready"]},
                            "periodSeconds": 2,
                        },
                    }
                ],
            },
        }
        if local:
            pod["spec"]["tolerations"] = [
                {
                    "key": "j4red4llen.com/workload",
                    "operator": "Equal",
                    "value": "virtualization",
                    "effect": "NoSchedule",
                }
            ]
        self.k("create", "-f", "-", body=pod)
        self.remember("pod", name)
        self.k("wait", "--for=condition=Ready", "pod/" + name, "--timeout=300s")
        digest = self.k("logs", name).split()[0]
        require(re.fullmatch("[0-9a-f]{64}", digest), "Invalid checksum")
        print(name, digest, flush=True)
        return digest

    def unmount(self, name):
        pod = self.owned("pod", name)
        self.delete(
            "/api/v1/namespaces/" + self.ns + "/pods/" + name, pod["metadata"]["uid"]
        )
        self.k("wait", "--for=delete", "pod/" + name, "--timeout=120s")

    def classes(self):
        name = self.ns + "-local"
        path = "storage/classes/change"
        self.reviewed(
            path,
            {
                "action": "create",
                "name": name,
                "profile": "local-path",
                "storageClass": "local-path",
                "reclaimPolicy": "Delete",
            },
        )
        sc = self.remember("storageclass", name)
        require(
            sc["provisioner"] == "rancher.io/local-path"
            and sc["volumeBindingMode"] == "WaitForFirstConsumer",
            "Unexpected class profile",
        )
        require(
            not any(
                k.endswith("/is-default-class")
                for k in sc["metadata"].get("annotations", {})
            ),
            "Trial class became a default",
        )
        self.owned("storageclass", name)
        self.reviewed(
            path, {"action": "delete", "name": name, "targetUid": sc["metadata"]["uid"]}
        )
        self.k("wait", "--for=delete", "storageclass/" + name, "--timeout=90s")
        print("Non-default class created and removed")

    def retain(self):
        # Restore the original policy only on this disposable bound PV.
        self.owned("pvc", "local")
        pv = self.bound("local")
        name = pv["metadata"]["name"]
        uid = pv["metadata"]["uid"]
        self.reviewed(
            "storage/volumes/change",
            {"action": "retain", "name": name, "targetUid": uid},
        )
        live = self.get("pv", name)
        require(
            live["metadata"]["uid"] == uid
            and live["spec"]["persistentVolumeReclaimPolicy"] == "Retain",
            "Retention was not applied",
        )
        self.owned("pvc", "local")
        self.k(
            "patch",
            "pv",
            name,
            "--type=merge",
            "-p",
            json.dumps(
                {
                    "metadata": {
                        "uid": uid,
                        "resourceVersion": live["metadata"]["resourceVersion"],
                    },
                    "spec": {"persistentVolumeReclaimPolicy": "Delete"},
                }
            ),
        )
        self.bound("local")
        print("Verified Retain and restored trial reclaim policy")

    def trace(self):
        pv = self.bound("source")
        name = pv["metadata"]["name"]
        handle = pv["spec"]["csi"]["volumeHandle"]
        details = self.api(self.root + "claims/source")
        require(
            details["volume"]["uid"] == pv["metadata"]["uid"]
            and details["longhornVolume"] == handle,
            "Missing verified CSI link",
        )
        require(
            any(
                c["name"] == "source" and c["kind"] == "Pod"
                for c in details["consumers"]["items"]
            ),
            "Missing consumer",
        )
        require(
            any(a["attached"] for a in details["attachments"]["items"]),
            "Missing attachment",
        )
        self.api("storage/volumes/" + name)
        cap = self.api("storage/capacity?namespace=" + self.ns)
        require(cap["totals"]["claims"] >= 1, "Missing claim capacity")
        path = "storage/longhorn/" + handle
        detail = self.api(path + "?namespace=" + self.ns)
        require(
            detail["volume"]["pv"] == name and detail["replicas"],
            "Missing replica trace",
        )
        print("Claim, PV, Pod, attachment and Longhorn replicas verified", flush=True)
        if self.args.metrics:

            def observed():
                result = self.api(
                    path
                    + "/metrics?namespace="
                    + self.ns
                    + "&uid="
                    + detail["volume"]["uid"]
                    + "&window=1h"
                )
                return (
                    len({v["metric"] for v in result.get("series", []) if v["samples"]})
                    >= 6
                )

            wait("Observed six Longhorn I/O series", observed, 240)

    def source(self):
        self.create_claim("source", "longhorn")
        self.bound("source")
        self.state["sha256"] = self.mount("source", write=True)
        self.save()

    def grow(self):
        self.owned("pvc", "source")
        self.reviewed(
            self.root + "claims/change",
            {
                "action": "grow",
                "name": "source",
                "targetUid": self.state["objects"]["pvc/source"],
                "capacity": "2Gi",
            },
        )
        self.finish_growth()

    def finish_growth(self):
        def expanded():
            return (
                self.owned("pvc", "source")["status"].get("capacity", {}).get("storage")
                == "2Gi"
            )

        try:
            wait("Expanded filesystem", expanded, 110)
        except TimeoutError:
            conditions = self.owned("pvc", "source")["status"].get("conditions", [])
            require(
                any(
                    c["type"] == "FileSystemResizePending" and c["status"] == "True"
                    for c in conditions
                ),
                "Expansion stalled before filesystem resize",
            )
            print("Remounting the disposable writer for filesystem resize", flush=True)
            self.unmount("source")
            del self.state["objects"]["pod/source"]
            self.save()
            compare(self.state["sha256"], self.mount("source", remount=True))
            wait("Filesystem resized after remount", expanded)
        blocks = (
            self.k("exec", "source", "--", "df", "-Pk", "/data")
            .splitlines()[-1]
            .split()
        )
        require(
            int(blocks[-5]) > 1024 * 1024, "Filesystem still fits in original request"
        )
        compare(
            self.state["sha256"],
            self.k("exec", "source", "--", "sha256sum", "/data/source").split()[0],
        )

    def local(self):
        self.create_claim("local", "local-path")
        self.mount("local", write=True, local=True)
        self.bound("local")
        self.negative()

    def negative(self):
        self.api(
            self.root + "snapshots",
            {
                "operation": "snapshot",
                "sourceClaim": "local",
                "snapshotClass": self.args.snap,
                "name": "unsupported",
            },
            expected=(400, 409, 422),
        )
        require(
            not self.k(
                "get",
                "volumesnapshot",
                "unsupported",
                "--ignore-not-found",
                "-o",
                "name",
            ),
            "Unexpected local-path snapshot",
        )
        self.api(
            self.root + "claims/change",
            {
                "action": "delete",
                "name": "local",
                "targetUid": self.state["objects"]["pvc/local"],
            },
            expected=(400, 409, 422),
        )
        print("Rejected local-path snapshot and deletion of a mounted claim")

    def protect(self, kind, cls):
        self.owned("pvc", "source")
        check_class(
            self.get("volumesnapshotclass", cls),
            "snap" if kind == "snapshot" else "bak",
        )
        self.reviewed(
            self.root + "snapshots",
            {
                "operation": kind,
                "name": kind,
                "sourceClaim": "source",
                "sourceClaimUid": self.state["objects"]["pvc/source"],
                "snapshotClass": cls,
            },
        )
        self.remember("volumesnapshot", kind)
        wait(
            kind + " ready",
            lambda: (
                self.owned("volumesnapshot", kind).get("status", {}).get("readyToUse")
            ),
            600,
        )
        snap = self.owned("volumesnapshot", kind)
        content = snap["status"]["boundVolumeSnapshotContentName"]
        c = self.get("volumesnapshotcontent", content)
        require(
            c["spec"]["volumeSnapshotRef"]["uid"] == snap["metadata"]["uid"]
            and c["spec"]["deletionPolicy"] == "Delete",
            "Snapshot binding mismatch",
        )
        if kind == "backup":
            backup = c["status"]["snapshotHandle"].rsplit("/", 1)[-1]
            require(
                re.fullmatch(r"backup-[a-z0-9-]+", backup),
                "Unexpected backup identifier",
            )
            self.k(
                "-n",
                "longhorn-system",
                "get",
                "backups.longhorn.io",
                backup,
                "-o",
                "name",
            )
            self.state["backup"] = backup
        self.state["contents"][kind] = content
        self.save()

    def snapshot(self):
        self.protect("snapshot", self.args.snap)

    def backup(self):
        self.protect("backup", self.args.backup)

    def restore(self, kind):
        self.owned("volumesnapshot", kind)
        name = "restored-" + kind
        self.reviewed(
            self.root + "snapshots",
            {
                "operation": "restore",
                "name": kind,
                "destinationClaim": name,
                "snapshotUid": self.state["objects"]["volumesnapshot/" + kind],
                "storageClass": "longhorn",
                "size": "2Gi",
            },
        )
        self.remember("pvc", name)
        self.api(
            self.root + "snapshots",
            {
                "operation": "restore",
                "name": kind,
                "destinationClaim": name,
                "snapshotUid": self.state["objects"]["volumesnapshot/" + kind],
                "storageClass": "longhorn",
                "size": "2Gi",
            },
            expected=(409,),
        )
        self.owned("pvc", name)
        self.bound(name)
        compare(self.state["sha256"], self.mount(name))
        print("Restored bytes match", kind)

    def restore_snapshot(self):
        self.restore("snapshot")

    def restore_backup(self):
        self.restore("backup")

    def remove_claim(self, name):
        self.owned("pvc", name)
        pv = self.state["volumes"][name]
        wait(
            "Detached " + name,
            lambda: (
                not any(
                    v["spec"]["source"].get("persistentVolumeName") == pv
                    for v in json.loads(
                        self.k("get", "volumeattachments", "-o", "json")
                    )["items"]
                )
            ),
        )
        self.reviewed(
            self.root + "claims/change",
            {
                "action": "delete",
                "name": name,
                "targetUid": self.state["objects"]["pvc/" + name],
            },
        )
        self.k("wait", "--for=delete", "pvc/" + name, "--timeout=240s")
        self.k(
            "wait",
            "--for=delete",
            "pv/" + self.state["volumes"][name],
            "--timeout=240s",
        )

    def withdraw(self):
        # A Bound destination can still be copying. Never discard the recovery
        # point while its restored claim references it.
        self.api(
            self.root + "snapshots",
            {
                "operation": "delete",
                "name": "snapshot",
                "snapshotUid": self.state["objects"]["volumesnapshot/snapshot"],
            },
            expected=(409,),
        )
        for name in ["restored-backup", "restored-snapshot", "local", "source"]:
            self.unmount(name)
            if name != "source":
                self.remove_claim(name)
        wait(
            "Source detached",
            lambda: (
                not any(
                    v["spec"]["source"].get("persistentVolumeName")
                    == self.state["volumes"]["source"]
                    for v in json.loads(
                        self.k("get", "volumeattachments", "-o", "json")
                    )["items"]
                )
            ),
        )
        self.api(
            self.root + "claims/change",
            {
                "action": "delete",
                "name": "source",
                "targetUid": self.state["objects"]["pvc/source"],
            },
            expected=(409,),
        )
        for kind in ["backup", "snapshot"]:
            self.owned("volumesnapshot", kind)
            self.reviewed(
                self.root + "snapshots",
                {
                    "operation": "delete",
                    "name": kind,
                    "snapshotUid": self.state["objects"]["volumesnapshot/" + kind],
                },
            )
            self.k("wait", "--for=delete", "volumesnapshot/" + kind, "--timeout=240s")
            self.k(
                "wait",
                "--for=delete",
                "volumesnapshotcontent/" + self.state["contents"][kind],
                "--timeout=240s",
            )
        self.k(
            "-n",
            "longhorn-system",
            "wait",
            "--for=delete",
            "backups.longhorn.io/" + self.state["backup"],
            "--timeout=300s",
        )
        self.remove_claim("source")
        for pv in self.state["volumes"].values():
            self.k(
                "-n",
                "longhorn-system",
                "wait",
                "--for=delete",
                "volumes.longhorn.io/" + pv,
                "--timeout=240s",
            )

    def cleanup(self):
        self.guard()
        kinds = set(
            self.k(
                "api-resources", "--namespaced", "--verbs=list", "-o", "name"
            ).split()
        )
        require(
            {
                "configmaps",
                "serviceaccounts",
                "secrets",
                "pods",
                "persistentvolumeclaims",
            }
            <= kinds,
            "Incomplete API discovery",
        )
        # Events are ephemeral controller records. Check identity even for
        # the two objects Kubernetes populated when the namespace was new.
        remaining = sorted(kinds - {"events", "events.events.k8s.io"})
        expected = {"serviceaccount/default", "configmap/kube-root-ca.crt"}
        for i in range(0, len(remaining), 15):
            names = self.k(
                "get", ",".join(remaining[i : i + 15]), "-o", "name"
            ).splitlines()
            require(
                set(names) <= expected,
                "Unexpected objects remain. Inspect the trial namespace.",
            )
        for key in expected:
            self.owned(*key.split("/"))
        self.delete("/api/v1/namespaces/" + self.ns, self.state["uid"])
        self.k("wait", "--for=delete", "namespace/" + self.ns, "--timeout=300s")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument(
        "stage",
        choices=[
            "setup",
            "classes",
            "trace",
            "retain",
            "source",
            "grow",
            "local",
            "snapshot",
            "restore_snapshot",
            "backup",
            "restore_backup",
            "withdraw",
            "cleanup",
        ],
    )
    p.add_argument("--work", required=True, type=Path)
    p.add_argument("--kubeconfig", required=True)
    p.add_argument("--port", type=int, default=18812)
    p.add_argument("--snap", default="longhorn-local-snapshot")
    p.add_argument("--backup", default="longhorn")
    p.add_argument("--metrics", action="store_true")
    args = p.parse_args()
    getattr(Trial(args), args.stage)()


if __name__ == "__main__":
    main()
