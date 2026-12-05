import unittest
from unittest.mock import Mock

from cluster_operations import Trial, blockers


class OperationsTests(unittest.TestCase):
    def test_same_name_replacement_cannot_be_removed(self):
        t = Trial.__new__(Trial)
        t.ns = "desk-ops-0123456789ab"
        t.state = {"uid": "ns", "objects": {"pod/pending": "old"}}
        t.get = Mock(
            side_effect=[
                {"metadata": {"uid": "ns", "labels": {t.mark: t.ns}}},
                {"metadata": {"uid": "other"}},
            ]
        )
        t.delete = Mock()
        with self.assertRaisesRegex(RuntimeError, "identity"):
            t.remove("pod", "pending")
        t.delete.assert_not_called()

    def test_scheduler_evidence_requires_known_blocker(self):
        data = {
            "candidates": [
                {
                    "architecture": "arm64",
                    "findings": [{"code": "insufficient-cpu", "state": "unknown"}],
                }
            ]
        }
        self.assertFalse(blockers(data, "arm64"))
        data["candidates"][0]["findings"][0]["state"] = "blocker"
        self.assertEqual(blockers(data, "arm64"), {"insufficient-cpu"})
        self.assertFalse(blockers(data, "amd64"))
