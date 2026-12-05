import unittest
from unittest.mock import Mock

import storage_management as sm


class StorageTrialTests(unittest.TestCase):
    def test_recreated_namespace_is_rejected(self):
        trial = sm.Trial.__new__(sm.Trial)
        trial.ns = "desk-storage-0123456789ab"
        trial.state = {"uid": "old"}
        trial.get = Mock(
            return_value={"metadata": {"uid": "new", "labels": {sm.MARK: trial.ns}}}
        )
        with self.assertRaisesRegex(RuntimeError, "identity"):
            trial.guard()

    def test_only_disposable_longhorn_classes(self):
        cls = {
            "driver": "driver.longhorn.io",
            "deletionPolicy": "Delete",
            "parameters": {"type": "snap"},
        }
        sm.check_class(cls, "snap")
        with self.assertRaises(RuntimeError):
            sm.check_class(cls, "bak")
        sm.check_class(dict(cls, parameters={}), "bak")
        with self.assertRaises(RuntimeError):
            sm.check_class(dict(cls, deletionPolicy="Retain"), "snap")

    def test_mismatch_and_missing_hash_fail(self):
        source = "f" * 64
        sm.compare(source, source)
        for original, copy in [(source, "0" * 64), ("", ""), ("bad", "bad")]:
            with self.assertRaises(RuntimeError):
                sm.compare(original, copy)

    def test_cleanup_refuses_unknown_objects_or_incomplete_inventory(self):
        for extra in ["configmap/foreign", RuntimeError("denied")]:
            t = sm.Trial.__new__(sm.Trial)
            t.ns = "desk-storage-0123456789ab"
            t.state = {
                "uid": "ns",
                "objects": {
                    "configmap/kube-root-ca.crt": "cm",
                    "serviceaccount/default": "sa",
                },
            }
            t.guard = Mock()
            t.owned = Mock()
            t.delete = Mock()

            def response(*args, extra=extra):
                if args[0] == "api-resources":
                    return "configmaps\nserviceaccounts\nsecrets\npods\npersistentvolumeclaims"
                if args[0] == "get" and "configmaps" in args[1]:
                    if isinstance(extra, Exception):
                        raise extra
                    return extra
                return ""

            t.k = Mock(side_effect=response)
            with self.assertRaises(RuntimeError):
                t.cleanup()
            t.delete.assert_not_called()
