import argparse
import json
import socket
import subprocess
import tempfile
import time
from pathlib import Path
from unittest import TestCase, main
from unittest.mock import Mock, patch

from lifecycle import CHART, OCI_DIGEST, VALUES_HASH, VERSION, Operation, TAG, handle_connection


class LifecycleTests(TestCase):
    def setUp(self):
        self.op = Operation(argparse.Namespace(kubeconfig="fixture", context="test", helm="helm",
                                               resume_interrupted=False))
        self.marker = {"data": {"state": "installed", "revision": "1"}}
        self.op.marker = Mock(return_value=self.marker)
        self.op.release = Mock(return_value={"status": "deployed", "description": TAG, "revision": 1})
        self.op.get = Mock(return_value={"metadata": {"annotations": {
            "helm.sh/resource-policy": "keep", "meta.helm.sh/release-name": "cert-manager",
            "meta.helm.sh/release-namespace": "cert-manager"}}})
        self.op.base_preflight = Mock()
        self.op.health = Mock()
        self.op.run = Mock(side_effect=AssertionError("unexpected mutation"))
        self.op.write = Mock(side_effect=AssertionError("unexpected marker write"))

    def test_repeated_install_rechecks_health_without_writing(self):
        self.assertEqual(self.op.install()["revision"], "1")
        self.op.health.assert_called_once()

    def test_ensure_reuses_existing_crds_without_adoption(self):
        self.op.marker.return_value = None
        self.op.get.return_value = {"spec": {"versions": [{"name": "v1", "served": True}]}}
        self.assertEqual(self.op.ensure()["state"], "reused")
        self.op.health.assert_called_once()
        self.op.write.assert_not_called()

    def test_ensure_partial_or_incompatible_never_installs(self):
        self.op.marker.return_value = None
        self.op.install = Mock(side_effect=AssertionError("unexpected install"))
        self.op.get.side_effect = lambda resource, name, ns=None: {} if name.startswith("issuers.") else None
        with self.assertRaisesRegex(ValueError, "incomplete"):
            self.op.ensure()
        self.op.get.side_effect = None
        self.op.get.return_value = {"spec": {"versions": [{"name": "v1", "served": False}]}}
        with self.assertRaisesRegex(ValueError, "incompatible"):
            self.op.ensure()
        self.op.health.assert_not_called()

    def test_ensure_absent_uses_verified_installer(self):
        self.op.marker.return_value = None
        self.op.get.return_value = None
        self.op.install = Mock(return_value={"state": "installed"})
        self.assertEqual(self.op.ensure()["state"], "installed")
        self.op.install.assert_called_once()

    def test_ensure_denial_cannot_trigger_install(self):
        self.op.marker.return_value = None
        self.op.get.side_effect = subprocess.CalledProcessError(1, ["kubectl"])
        self.op.install = Mock(side_effect=AssertionError("unexpected install"))
        with self.assertRaises(subprocess.CalledProcessError):
            self.op.ensure()
        self.op.install.assert_not_called()

    def test_socket_rejects_wrong_cluster_before_install(self):
        self.op.get.return_value = {"metadata": {"uid": "another-cluster"}}
        self.op.install = Mock(side_effect=AssertionError("unexpected installation"))
        with self.assertRaises(ValueError):
            self.op.check_target("lab-uid", "", "")
        self.op.install.assert_not_called()

    def request(self, **patches):
        body = dict(cluster="lab", namespace="", revision="", operation="a" * 64, version=VERSION, digest=OCI_DIGEST,
                    values="sha256:" + VALUES_HASH, deadline=int(time.time()) + 60)
        body.update(patches)
        client, worker = socket.socketpair()
        with client, worker:
            client.sendall(json.dumps(body).encode() + b"\n")
            handle_connection(self.op, worker)
            worker.shutdown(socket.SHUT_WR)
            with client.makefile("rb") as result:
                return result.read().decode().splitlines()

    def test_socket_recipe_and_scope_are_fixed(self):
        self.op.install = Mock(side_effect=AssertionError("unexpected installation"))
        for change in ({"chart": "publisher"}, {"operation": "invalid"}, {"version": "later"}, {"digest": "changed"},
                       {"values": "changed"}, {"deadline": 1}, {"deadline": int(time.time())+3600}):
            self.assertEqual(self.request(**change), ["rejected"])
        self.op.get.assert_not_called()
        self.op.install.assert_not_called()

    def test_socket_progress_and_sanitized_errors(self):
        self.op.get.side_effect = lambda resource, name, ns=None: (
            {"metadata": {"uid": "lab"}} if name == "kube-system" else None)
        def install():
            self.op.progress("applying")
            self.op.progress("verifying")
        self.op.install = install
        self.assertEqual(self.request(), ["checking", "applying", "verifying", "ready"])
        self.op.install = Mock(side_effect=subprocess.CalledProcessError(1, ["helm"], stderr="private data"))
        self.assertEqual(self.request(), ["checking", "failed"])

    def test_socket_namespace_change_fails_closed(self):
        self.op.get.side_effect = lambda resource, name, ns=None: (
            {"metadata": {"uid": "lab"}} if name == "kube-system" else
            {"metadata": {"uid": "old", "resourceVersion": "2"}})
        self.op.install = Mock(side_effect=AssertionError("unexpected installation"))
        self.assertEqual(self.request(namespace="old", revision="1"), ["checking", "failed"])
        self.assertEqual(self.request(namespace="new", revision="2"), ["checking", "failed"])
        self.op.install.assert_not_called()

    @patch("lifecycle.checked", return_value=b"verified fixture")
    def test_socket_fresh_install_checks_both_dry_runs_and_marker(self, _checked):
        # Exercise the complete recipe without running kubectl or Helm.
        op = Operation(argparse.Namespace(operation="serve", kubeconfig="fixture", context="lab",
                                         helm="helm", resume_interrupted=False))
        self.op = op
        calls = []
        namespace = None
        marker = None

        def run(cmd, stdin=None, timeout=60):
            nonlocal namespace, marker
            calls.append(cmd)
            if "version" in cmd:
                return '{"serverVersion":{"major":"1","minor":"35"}}'
            if "nodes" in cmd:
                return '{"items":[{"status":{"nodeInfo":{"operatingSystem":"linux","architecture":"arm64"}}}]}'
            if "get" in cmd:
                if "kube-system" in cmd:
                    return '{"metadata":{"uid":"lab"}}'
                return json.dumps(namespace) if namespace and "namespace" in cmd else ""
            if "whoami" in cmd:
                return '{"status":{"userInfo":{"username":"fixture"}}}'
            if "list" in cmd:
                return "[]" if marker is None else '[{"chart":"cert-manager-' + VERSION + '"}]'
            if cmd[0] == "helm" and "status" in cmd:
                return json.dumps({"version": 1, "info": {"status": "deployed", "description": TAG}})
            if "create" in cmd and "namespace" in cmd:
                namespace = {"metadata": {"uid": "fixture-ns", "resourceVersion": "2"}}
                return json.dumps(namespace)
            if "template" in cmd:
                return "rendered"
            if "--dry-run=server" in cmd:
                return ""
            if "create" in cmd or "replace" in cmd:
                marker = json.loads(stdin)
                marker["metadata"]["uid"] = "fixture-marker"
                return json.dumps(marker)
            if "install" in cmd or "rollout" in cmd:
                return ""
            self.fail("unexpected tool request")

        op.run = run
        with tempfile.TemporaryDirectory() as tmp:
            op.args.chart_dir = Path(tmp)
            op.args.keyring = Path(tmp) / "keyring"
            (Path(tmp) / (CHART + ".prov")).write_bytes(b"fixture")
            self.assertEqual(self.request(), ["checking", "applying", "verifying", "ready"])
        apply = next(i for i, cmd in enumerate(calls) if "install" in cmd and "--wait" in cmd)
        self.assertEqual(sum("--dry-run=server" in cmd for cmd in calls[:apply]), 2)
        self.assertIn("--verify", calls[apply])
        self.assertEqual(sum("rollout" in cmd for cmd in calls[apply:]), 3)
        self.assertEqual(marker["data"]["state"], "installed")
        self.assertEqual(marker["data"]["revision"], "1")
        self.assertEqual(marker["data"]["operation"], "a" * 64)
        self.assertEqual(marker["data"]["namespaceUID"], "fixture-ns")
        self.assertEqual(marker["data"]["markerUID"], "fixture-marker")

    def test_ensure_rejects_orphaned_webhook_before_install(self):
        self.op.marker.return_value = None
        self.op.get.side_effect = lambda resource, name, ns=None: (
            {"metadata": {"name": name}} if resource == "deployment" and name == "cert-manager-webhook" else None)
        self.op.release.return_value = None
        self.op.args.chart_dir = None
        with self.assertRaisesRegex(ValueError, "deployment/cert-manager-webhook"):
            self.op.ensure()
        self.op.write.assert_not_called()

    @patch("lifecycle.checked", return_value=b"verified fixture")
    def test_ensure_namespace_only_after_chart_validation(self, _checked):
        self.op.args.operation = "ensure"
        self.op.actor = Mock(return_value="operator")
        self.op.marker.return_value = None
        self.op.release.return_value = None
        self.op.get.return_value = None
        with tempfile.TemporaryDirectory() as tmp:
            self.op.args.chart_dir = Path(tmp)
            self.op.args.keyring = Path(tmp) / "keyring"
            (Path(tmp) / (CHART + ".prov")).write_bytes(b"fixture")
            self.op.run = Mock(side_effect=subprocess.CalledProcessError(1, ["helm"]))
            with self.assertRaises(subprocess.CalledProcessError):
                self.op.ensure()
            self.assertEqual(self.op.run.call_count, 1)
            self.assertIn("--verify", self.op.run.call_args.args[0])
            self.op.run = Mock(side_effect=["rendered", "", subprocess.CalledProcessError(1, ["kubectl"])])
            with self.assertRaises(subprocess.CalledProcessError):
                self.op.ensure()
            self.assertEqual(self.op.run.call_args_list[1].args[0][-5:], ["create", "namespace", "cert-manager", "-o", "json"])
            self.assertIn("--dry-run=server", self.op.run.call_args_list[2].args[0])
            self.op.write.assert_not_called()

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
        self.op.get.side_effect = lambda kind, name: None if "toolkit.fluxcd.io" in name else self.op.get.return_value
        self.op.dependents = Mock(return_value={"certificates.cert-manager.io": 1})
        with self.assertRaisesRegex(ValueError, "Live dependent"):
            self.op.remove()

    def test_external_release_blocks_removal(self):
        self.op.release.return_value["description"] = "other owner"
        with self.assertRaisesRegex(ValueError, "Unexpected release"):
            self.op.remove()

    def test_missing_retention_policy_blocks_removal(self):
        self.op.get.side_effect = lambda kind, name: None if "toolkit.fluxcd.io" in name else self.op.get.return_value
        self.op.get.return_value = {"metadata": {}}
        with self.assertRaisesRegex(ValueError, "retention annotation"):
            self.op.remove()


if __name__ == "__main__":
    main()
