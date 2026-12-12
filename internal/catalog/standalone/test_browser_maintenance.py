"""Exercise the private browser protocol without a cluster or subprocesses."""

import argparse
from copy import deepcopy
import json
import tempfile
import time
from pathlib import Path
from unittest import TestCase
from unittest.mock import patch

from lifecycle import DEPENDENTS, OCI_DIGEST, Operation, execute_review
from maintenance import CURRENT, PREVIOUS


class BrowserMaintenance(TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.args = argparse.Namespace(kubeconfig="unused", context="test", helm="helm",
                                       operation="serve", approve_controller_removal=True,
                                       chart_dir=Path(tmp.name), keyring=Path(tmp.name)/"keyring")
        for version in [CURRENT, PREVIOUS]:
            (self.args.chart_dir / ("cert-manager-" + version.version + ".tgz.prov")).write_bytes(b"test")
        self.actual = CURRENT
        self.revision = 3
        self.status = "deployed"
        self.marker = {"metadata": {"uid": "m", "resourceVersion": "8"}, "data": {
            "state": "installed", "revision": "3", "release": "cert-manager",
            "namespaceUID": "ns", "markerUID": "m", **CURRENT.fields()}}
        self.changes = []
        self.writes = []
        self.progress = []

    def run_tool(self, cmd, stdin=None, timeout=60):
        if "values" in cmd:
            return json.dumps(self.actual.values())
        if "--dry-run=server" in cmd:
            return ""
        if "replace" in cmd:
            marker = json.loads(stdin)
            self.assertEqual(marker["metadata"], self.marker["metadata"])
            marker["metadata"]["resourceVersion"] = str(int(marker["metadata"]["resourceVersion"])+1)
            self.marker = marker
            self.writes.append(marker["data"]["state"])
            return json.dumps(marker)
        if "upgrade" in cmd:
            self.assertIn("--verify", cmd)
            self.actual = CURRENT if self.actual == PREVIOUS else PREVIOUS
            self.revision += 1
            self.changes.append("upgrade")
            return ""
        if "uninstall" in cmd:
            self.assertIn("--keep-history", cmd)
            self.status = "uninstalled"
            self.changes.append("uninstall")
            return ""
        self.fail("unexpected tool request")

    def get(self, kind, name, ns=None):
        if name == "kube-system":
            return {"metadata": {"uid": "lab"}}
        if kind == "namespace":
            return {"metadata": {"uid": "ns", "resourceVersion": "4"}}
        if kind == "configmap":
            return deepcopy(self.marker)
        if kind == "crd" and name in DEPENDENTS:
            return {"metadata": {"annotations": {"helm.sh/resource-policy": "keep",
                    "meta.helm.sh/release-name": "cert-manager", "meta.helm.sh/release-namespace": "cert-manager"}}}

    def request(self, action, **patches):
        op = Operation(self.args)
        op.get = self.get
        op.run = self.run_tool
        op.release = lambda: dict(description="clusterdesk:" + self.actual.chart_hash, status=self.status,
                                  version=self.actual.version, revision=self.revision)
        op.base_preflight = lambda: None
        op.health = lambda: op.progress("verifying")
        op.actor = lambda: "fixture"
        op.dependents = lambda: dict.fromkeys(DEPENDENTS, 0)
        request = dict(action=action, marker="m", markerRevision=self.marker["metadata"]["resourceVersion"],
                       helmRevision=str(self.revision), sourceVersion=self.actual.version,
                       namespace="ns", revision="4", cluster="lab", operation="a"*64,
                       version=CURRENT.version, digest=OCI_DIGEST, values="sha256:"+CURRENT.values_hash,
                       deadline=int(time.time())+120)
        request.update(patches)
        with patch("maintenance.checked", side_effect=lambda path, digest: (
                path.read_bytes() if path.exists() else b"fixture")):
            execute_review(op, request, self.progress.append)
        self.assertEqual(self.args.operation, "serve")

    def test_browser_transitions_retain_operation(self):
        for action, target in [("rollback", PREVIOUS), ("upgrade", CURRENT), ("remove", CURRENT)]:
            self.request(action)
            self.assertEqual(self.progress[-1], "ready")
            self.assertIn("applying", self.progress)
            self.assertEqual(self.marker["data"]["operation"], "a"*64)
            self.assertEqual(self.marker["data"]["version"], target.version)
            self.assertEqual(self.marker["data"]["revision"], str(self.revision))
        self.assertEqual(self.writes, ["changing", "installed", "changing", "installed", "removing", "retained"])
        self.assertEqual(self.changes, ["upgrade", "upgrade", "uninstall"])

    def test_stale_review(self):
        for patch in [{"marker":"replacement"}, {"markerRevision":"9"}, {"helmRevision":"1"},
                      {"sourceVersion":PREVIOUS.version}, {"chart":"override"}, {"action":"install"}]:
            with self.assertRaises(ValueError):
                self.request(**dict({"action":"rollback"}, **patch))
        self.assertFalse(self.writes)

    def test_remove_permission(self):
        self.args.approve_controller_removal = False
        self.request("remove")
        self.assertEqual(self.progress, ["removal-disabled"])
        self.assertFalse(self.writes)
        self.request("rollback")
        self.assertEqual(self.progress[-1], "ready")
