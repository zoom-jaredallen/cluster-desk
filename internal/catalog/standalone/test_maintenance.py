from unittest import TestCase
from unittest.mock import Mock
from types import SimpleNamespace
import json

from lifecycle import Operation, DEPENDENTS, TAG
from maintenance import transition, CURRENT, PREVIOUS


class Maintenance(TestCase):
    def setUp(self):
        self.op = Mock()
        self.op.args = SimpleNamespace(operation="rollback", expected_revision=3)
        self.op.helm = ["helm"]
        self.op.kubectl = ["kubectl"]
        self.op.get.side_effect = lambda resource, name, *args: (
            {"metadata": {"uid": "ns", "annotations": {"helm.sh/resource-policy": "keep",
              "meta.helm.sh/release-name": "cert-manager", "meta.helm.sh/release-namespace": "cert-manager"}}}
            if name in DEPENDENTS or resource == "namespace" else None)
        self.marker = {"metadata":{"uid":"m","resourceVersion":"4"}, "data":{
            "release":"cert-manager","state":"installed","revision":"3","namespaceUID":"ns",
            "markerUID":"m",**CURRENT.fields()}}
        self.op.marker.return_value = self.marker
        self.op.release.return_value = {"description":TAG,"status":"deployed","revision":3}
        self.op.dependents.return_value = dict.fromkeys(DEPENDENTS, 0)
        self.op.check_retention = lambda: Operation.check_retention(self.op)
        self.op.run.return_value = json.dumps(CURRENT.values())

    def test_declines_drift(self):
        self.op.args.expected_revision = 1
        with self.assertRaisesRegex(ValueError, "revision"):
            transition(self.op)
        self.op.write.assert_not_called()

    def test_refuses_live_dependents(self):
        self.op.dependents.return_value[DEPENDENTS[-1]] = 1
        with self.assertRaisesRegex(ValueError, "dependent"):
            transition(self.op)
        self.op.write.assert_not_called()

    def test_marker_replacement(self):
        self.marker["metadata"]["uid"] = "replacement"
        with self.assertRaisesRegex(ValueError, "identity"):
            transition(self.op)
        self.op.write.assert_not_called()

    def test_values_drift(self):
        self.op.run.return_value = "{}"
        with self.assertRaisesRegex(ValueError, "values"):
            transition(self.op)
        self.op.write.assert_not_called()

    def test_accepts_only_pinned_archives(self):
        self.assertEqual(CURRENT.values()["crds"], PREVIOUS.values()["crds"])
        self.assertNotEqual(CURRENT.chart_hash, PREVIOUS.chart_hash)

    def test_recover_completed_change_without_replay(self):
        from maintenance import reconcile
        self.marker["data"].update(state="changing", change="rollback")
        self.op.args.expected_revision = 4
        self.op.release.return_value = {
            "version": PREVIOUS.version, "description": "clusterdesk:" + PREVIOUS.chart_hash,
            "status": "deployed", "revision": 4}
        self.op.run.return_value = json.dumps(PREVIOUS.values())
        self.op.write.return_value = self.marker
        result = reconcile(self.op)
        self.assertEqual(result["version"], PREVIOUS.version)
        self.op.health.assert_called_once()
        self.op.write.assert_called_once_with(self.marker, "installed", revision=4)
        self.assertEqual(self.op.run.call_count, 1)
        self.assertIn("get", self.op.run.call_args.args[0])

    def test_incomplete_inventory(self):
        self.op.dependents.return_value.pop(DEPENDENTS[-1])
        with self.assertRaisesRegex(ValueError, "Incomplete dependent"):
            transition(self.op)
        self.op.write.assert_not_called()

    def test_foreign_crd(self):
        self.op.get.side_effect = None
        self.op.get.return_value = {"metadata": {"annotations": {"helm.sh/resource-policy": "keep"}}}
        with self.assertRaisesRegex(ValueError, "owner"):
            self.op.check_retention()

    def test_block_removal_after_flux_bootstrap(self):
        self.op.get.side_effect = None
        self.op.get.return_value = {"metadata": {"uid": "ns"}}
        with self.assertRaisesRegex(ValueError, "Flux"):
            Operation.remove(self.op)
        self.op.write.assert_not_called()
