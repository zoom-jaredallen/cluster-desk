"""Offline checks for the managed release rehearsal."""
import unittest
from operations import check_classes, check_history, values


class Operations(unittest.TestCase):
    def test_rejects_retained_or_mismatched_storage(self):
        storage = dict(provisioner="example", reclaimPolicy="Delete")
        snapshot = dict(driver="example", deletionPolicy="Delete")
        check_classes(storage, snapshot)
        for sc, snap in [(dict(storage, reclaimPolicy="Retain"), snapshot),
                         (storage, dict(snapshot, deletionPolicy="Retain")),
                         (storage, dict(snapshot, driver="other"))]:
            with self.assertRaises(RuntimeError):
                check_classes(sc, snap)

    def test_history_requires_exact_ordered_records(self):
        records = [dict(requestId="second", status=403), dict(requestId="first", status=403)]
        check_history(records, ["second", "first"])
        for expected in [[], ["first"], ["first", "second"], ["second", ""]]:
            with self.assertRaises(RuntimeError):
                check_history(records, expected)
        with self.assertRaises(RuntimeError):
            check_history([dict(requestId="first", status=202)], ["first"])

    def test_rehearsal_has_no_write_profile(self):
        config = values("test", "unique", "restored")
        self.assertFalse(config["allowWrites"])
        self.assertEqual(config["managed"]["roles"], {"observer": "viewer"})
        self.assertEqual(config["managed"]["activityClaim"], "restored")
        self.assertTrue(config["networkPolicy"]["enabled"])
