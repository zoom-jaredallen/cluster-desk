import unittest

from qualify import commands, options


class QualificationTests(unittest.TestCase):
    def args(self, *more):
        return options().parse_args(
            [
                "--kubeconfig",
                "lab.yaml",
                "--app-namespace",
                "desk",
                "--release",
                "preview",
                "--arch",
                "arm64",
                "--local-port",
                "18218",
                "--storage-class",
                "shared",
                "--qcow2",
                "boot.qcow2",
                "--iso",
                "installer.iso",
                "--raw-sha256",
                "a" * 64,
                *more,
            ]
        )

    def test_scoped_suite(self):
        jobs = dict(commands(self.args()))
        self.assertEqual(
            set(jobs), {"rbac", "networks", "recovery", "discard", "vm_management", "advanced", "media"}
        )
        for argv in jobs.values():
            self.assertEqual(argv[argv.index("--release") + 1], "preview")
            self.assertEqual(argv[argv.index("--app-namespace") + 1], "desk")
            self.assertNotIn("--keep", argv)
        self.assertNotIn("--migrate", jobs["advanced"])
        self.assertIn("--hotplug", jobs["advanced"])
        self.assertEqual(jobs["media"][jobs["media"].index("--boot-cycles") + 1], "3")

    def test_separate_local_and_snapshot_classes(self):
        jobs = dict(commands(self.args("--node", "worker", "--guest-storage-class", "local-path")))
        self.assertIn("shared", jobs["recovery"])
        self.assertIn("shared", jobs["vm_management"])
        self.assertIn("local-path", jobs["advanced"])
        self.assertIn("--migrate", dict(commands(self.args("--migrate")))["advanced"])
        self.assertIn("--placement-port", jobs["media"])
        self.assertIn("local-path", jobs["media"])

    def test_failure_is_reported_after_remaining_checks(self):
        from unittest.mock import patch, Mock
        import qualify

        args = self.args()
        results = [Mock(returncode=1)] + [Mock(returncode=0) for _ in range(6)]
        with (
            patch("argparse.ArgumentParser.parse_args", return_value=args),
            patch("pathlib.Path.is_file", return_value=True),
            patch("subprocess.run", side_effect=results) as run,
            patch("builtins.print"),
        ):
            with self.assertRaisesRegex(SystemExit, "rbac"):
                qualify.main()
        self.assertEqual(run.call_count, 7)

    def test_invalid_checksum_stops_before_cluster_changes(self):
        from unittest.mock import patch
        import qualify

        with (
            patch("argparse.ArgumentParser.parse_args", return_value=self.args("--raw-sha256", "bad")),
            patch("pathlib.Path.is_file", return_value=True),
            patch("subprocess.run") as run,
            patch("sys.stderr"),
        ):
            with self.assertRaises(SystemExit):
                qualify.main()
        run.assert_not_called()


class BootTests(unittest.TestCase):
    def test_wait_tracks_replaced_instance_until_running_and_ready(self):
        import json
        from unittest.mock import Mock, patch
        from media import ready_instance

        box = Mock()

        def instance(uid, phase, ready):
            return json.dumps(
                {
                    "metadata": {"uid": uid},
                    "status": {"phase": phase, "conditions": [{"type": "Ready", "status": ready}]},
                }
            )

        box.kube.side_effect = [
            "",
            instance("a", "Failed", "False"),
            "",
            instance("b", "Running", "False"),
            instance("b", "Running", "True"),
        ]
        with patch("sandbox.time.sleep"), patch("builtins.print") as log:
            result = ready_instance(box, "ns", 5)
        self.assertEqual(result["metadata"]["uid"], "b")
        self.assertIn("replacement", str(log.call_args_list))
