import argparse
from unittest import TestCase, main
from unittest.mock import Mock

from lifecycle import Operation, TAG


class LifecycleTests(TestCase):
    def setUp(self):
        self.op = Operation(argparse.Namespace(kubeconfig="fixture", context="test", helm="helm",
                                               resume_interrupted=False))
        self.marker = {"data": {"state": "installed", "revision": "1"}}
        self.op.marker = Mock(return_value=self.marker)
        self.op.release = Mock(return_value={"status": "deployed", "description": TAG, "revision": 1})
        self.op.get = Mock(return_value={"metadata": {"annotations": {"helm.sh/resource-policy": "keep"}}})
        self.op.base_preflight = Mock()
        self.op.health = Mock()
        self.op.run = Mock(side_effect=AssertionError("unexpected mutation"))
        self.op.write = Mock(side_effect=AssertionError("unexpected marker write"))

    def test_repeated_install_rechecks_health_without_writing(self):
        self.assertEqual(self.op.install()["revision"], "1")
        self.op.health.assert_called_once()

    def test_revision_drift_blocks_install_and_removal(self):
        self.op.release.return_value["revision"] = 2
        for action in (self.op.install, self.op.remove):
            with self.assertRaisesRegex(ValueError, "revision has changed"):
                action()
        self.op.health.assert_not_called()

    def test_interruption_after_helm_completion_repairs_only_marker(self):
        self.marker["data"] = {"state": "installing"}
        self.op.write = Mock(return_value={"data": {"state": "installed"}})
        self.assertEqual(self.op.install()["state"], "installed")
        self.op.write.assert_called_once_with(self.marker, "installed", revision=1)

    def test_interrupted_install_needs_explicit_resume(self):
        self.marker["data"]["state"] = "installing"
        self.op.release.return_value = None
        with self.assertRaisesRegex(ValueError, "Interrupted"):
            self.op.install()

    def test_live_certificate_blocks_removal(self):
        self.op.dependents = Mock(return_value={"certificates.cert-manager.io": 1})
        with self.assertRaisesRegex(ValueError, "Live dependent"):
            self.op.remove()

    def test_external_release_blocks_removal(self):
        self.op.release.return_value["description"] = "other owner"
        with self.assertRaisesRegex(ValueError, "Unexpected release"):
            self.op.remove()

    def test_missing_retention_policy_blocks_removal(self):
        self.op.get.return_value = {"metadata": {}}
        with self.assertRaisesRegex(ValueError, "retention annotation"):
            self.op.remove()


if __name__ == "__main__":
    main()
