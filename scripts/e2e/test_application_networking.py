import unittest
from unittest.mock import Mock

import application_networking as net


class ApplicationNetworkingTests(unittest.TestCase):
    def setUp(self):
        t = self.t = net.Trial.__new__(net.Trial)
        t.ns, t.uid = "desk-route-000000000000", "original"
        self.meta = {"uid": t.uid, "labels": {net.LABEL: t.ns}}
        t.get = Mock(return_value={"metadata": self.meta})
        t.k = Mock()

    def test_guard_rejects_replacement_or_missing_marker(self):
        for uid, label in [("replacement", self.t.ns), ("original", "other")]:
            self.meta.update(uid=uid, labels={net.LABEL: label})
            with self.assertRaisesRegex(RuntimeError, "identity"):
                self.t.cleanup()
        self.t.k.assert_not_called()

    def test_no_cleanup_with_routes_or_services(self):
        self.t.get.side_effect = lambda *args: (
            {"metadata": self.meta} if args[0] == "namespace" else {"items": [{}]}
        )
        with self.assertRaisesRegex(RuntimeError, "Withdraw"):
            self.t.cleanup()
        self.t.k.assert_not_called()

    def test_cleanup_sends_uid_precondition(self):
        self.t.get.side_effect = lambda *args: (
            {"metadata": self.meta} if args[0] == "namespace" else {"items": []}
        )
        self.t.cleanup()
        deletion = self.t.k.call_args_list[0]
        self.assertEqual(deletion.args[0], "delete")
        self.assertEqual(deletion.kwargs["body"]["preconditions"], {"uid": "original"})

    def test_two_replies_must_be_from_the_expected_pods(self):
        self.t.get.return_value = {
            "items": [{"metadata": {"name": name}} for name in ("one", "two")]
        }
        self.t.probe = Mock(side_effect=[(200, "aarch64 one"), (200, "x86_64 foreign")])
        with self.assertRaisesRegex(RuntimeError, "Foreign backend"):
            self.t.samples()
        self.t.probe = Mock(side_effect=[(200, "aarch64 one"), (200, "x86_64 two")])
        self.t.samples()
