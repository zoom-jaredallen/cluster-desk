import json
import unittest
from contextlib import ExitStack
from unittest.mock import Mock

from recovery import grant_snapshot_reads


class RecoveryGrantTest(unittest.TestCase):
    def setUp(self):
        self.box = Mock()
        self.snap = {
            "metadata": {"namespace": "lab", "name": "point", "uid": "s"},
            "status": {
                "sourceUID": "vm",
                "virtualMachineSnapshotContentName": "vmsnapshot-content-s",
            },
        }
        self.content = {
            "metadata": {
                "namespace": "lab",
                "name": "vmsnapshot-content-s",
                "uid": "k",
            },
            "spec": {
                "virtualMachineSnapshotName": "point",
                "source": {
                    "virtualMachine": {
                        "metadata": {"namespace": "lab", "name": "guest", "uid": "vm"}
                    }
                },
                "volumeBackups": [
                    {
                        "volumeName": "root",
                        "persistentVolumeClaim": {
                            "metadata": {"name": "original", "uid": "p"}
                        },
                        "volumeSnapshotName": "csi",
                    }
                ],
            },
        }
        self.csi = {
            "metadata": {
                "namespace": "lab",
                "name": "csi",
                "uid": "v",
                "ownerReferences": [
                    {
                        "controller": True,
                        "kind": "VirtualMachineSnapshotContent",
                        "uid": "k",
                        "name": "vmsnapshot-content-s",
                    }
                ],
            },
            "spec": {"source": {"persistentVolumeClaimName": "original"}},
            "status": {"boundVolumeSnapshotContentName": "binding"},
        }
        self.binding = {
            "metadata": {"name": "binding"},
            "spec": {
                "volumeSnapshotRef": {"namespace": "lab", "name": "csi", "uid": "v"}
            },
        }
        self.reads = {
            "virtualmachinesnapshotcontent/vmsnapshot-content-s": self.content,
            "volumesnapshot/csi": self.csi,
            "volumesnapshotcontent/binding": self.binding,
        }
        self.box.kube.side_effect = self.read

    def read(self, *args, **kwargs):
        if "get" not in args:
            self.fail("Unexpected RBAC operation")
        return json.dumps(self.reads[args[args.index("get") + 1]])

    def denied(self, snaps):
        with ExitStack() as cleanup, self.assertRaises(RuntimeError):
            grant_snapshot_reads(self.box, "lab", snaps, cleanup)
        self.box.create.assert_not_called()

    def test_empty_never_expands_to_cluster_access(self):
        self.denied([])
        self.content["spec"]["volumeBackups"] = []
        self.denied([self.snap])

    def test_unrelated_binding(self):
        self.binding["spec"]["volumeSnapshotRef"]["uid"] = "other"
        self.denied([self.snap])

    def test_unrelated_claim(self):
        self.csi["spec"]["source"]["persistentVolumeClaimName"] = "other"
        self.denied([self.snap])
