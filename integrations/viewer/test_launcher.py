import unittest
from unittest.mock import patch
import launcher

URI = "clusterdesk://vnc?namespace=lab&vm=web.one&uid=abc-1"


class Viewer(unittest.TestCase):
    def test_fixed_command_and_context(self):
        with patch.object(launcher, "output", side_effect=["home lab", "abc-1"]) as read, \
                patch.object(launcher, "confirm", return_value=True), patch.object(launcher.subprocess, "run") as run:
            launcher.launch(URI)
            self.assertIn("--context=home lab", read.call_args.args[0])
            self.assertEqual(run.call_args.args[0],
                             ["virtctl", "vnc", "--context=home lab", "-n", "lab", "web.one"])

    def test_decline_or_replacement_never_opens_viewer(self):
        with patch.object(launcher, "output", side_effect=["ctx", "ctx", "new"]), \
                patch.object(launcher, "confirm", side_effect=[False, True]), patch.object(launcher.subprocess, "run") as run:
            launcher.launch(URI)
            with self.assertRaises(ValueError):
                launcher.launch(URI)
            run.assert_not_called()

    def test_only_named_vnc_targets(self):
        for uri in [URI + "&context=other", URI + "&vm=other", URI.replace("web.one", "--help"),
                    URI.replace("lab", "lab%2Ftest"), URI.replace("vnc", "ssh"), URI + "#other"]:
            with self.assertRaises(ValueError):
                launcher.target(uri)
