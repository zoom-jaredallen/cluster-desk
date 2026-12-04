import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import load_balancers as lb


class TrialTests(unittest.TestCase):
    def test_wrong_namespace_uid(self):
        with tempfile.TemporaryDirectory() as d:
            ns = "desk-lb-0123456789"
            Path(d, "uid").write_text("original")
            metadata = dict(uid="replacement", labels={lb.LABEL: ns})
            with (
                patch.multiple(lb, create=True, ns=ns, work=Path(d)),
                patch.object(lb, "get", return_value=dict(metadata=metadata)),
            ):
                with self.assertRaisesRegex(RuntimeError, "identity changed"):
                    lb.guard()

    def test_distinct_guest_boot_ids(self):
        first = "arm64-00000000-0000-0000-0000-000000000001"
        with patch.object(lb, "arch", "arm64", create=True), patch.object(lb, "k") as k:
            k.return_value = first
            with self.assertRaisesRegex(RuntimeError, "Missing replica"):
                lb.samples("host", 80, 2, True)
            k.return_value = first.replace("arm64", "amd64")
            with self.assertRaisesRegex(RuntimeError, "Unexpected greeting"):
                lb.samples("host", 80, 1, True)
            k.side_effect = [first, first, first[:-1] + "2"]
            self.assertEqual(len(lb.samples("host", 80, 2, True)), 2)
