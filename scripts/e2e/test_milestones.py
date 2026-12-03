"""Offline fixture and cleanup checks. Never connect to a cluster."""

import contextlib
import io
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from milestones import UnexpectedStatus, Lab, options, scoped_samples


class Milestones(unittest.TestCase):
    def test_expansion_remounts_only_for_pending_filesystem_resize(self):
        ready = {"capacity": {"storage": "3Gi"}}
        pending = {"conditions": [{"type": "FileSystemResizePending", "status": "True"}]}
        for states, mounts in [([ready], 1), ([pending, ready], 2)]:
            self.lab.owned = Mock(side_effect=[dict(status=s) for s in states])
            self.lab.verify_disk = Mock()
            self.lab.verify_expansion("copy", "disk-uid", "claim-uid", 3)
            self.assertEqual(self.lab.verify_disk.call_count, mounts)
            self.lab.verify_disk.assert_called_with("copy", "disk-uid", "claim-uid", growing=True)
            self.lab.owned.assert_called_with("pvc", "copy", "claim-uid")

    def test_pool_fixture_refreshes_only_unchanged_intent_after_conflict(self):
        first = dict(name="fixture", uid="u", replicas=0, paused=False, resourceVersion="1")
        conflict = UnexpectedStatus("PATCH", "/pools/fixture", 202, 409)
        for changed in ({}, {"uid": "new"}, {"replicas": 2}):
            self.lab.api = Mock(side_effect=[dict(items=[first]), conflict,
                                            dict(items=[dict(first, resourceVersion="2", **changed)]), None])
            if changed:
                with self.assertRaises(RuntimeError):
                    self.lab.change_pool("fixture", "u", replicas=1)
                self.assertEqual(self.lab.api.call_count, 3)
            else:
                self.lab.change_pool("fixture", "u", replicas=1)
                self.assertEqual(self.lab.api.call_args.args[2]["resourceVersion"], "2")

    def setUp(self):
        self.args = ["--binary", "/bin/sh", "--kubeconfig", str(Path(__file__).resolve()),
                     "--namespace", "desk-test", "--arch", "arm64", "--suite", "network"]
        self.lab = Lab(options(self.args))
        self.lab.kube = Mock()

    def test_network_placement_matches_only_reviewed_host(self):
        self.lab.args.placement_node = "worker"
        taint = dict(key="purpose", value="vm", operator="Equal", effect="NoSchedule")
        review = dict(node="worker", expectedNodeUID="node-1", architecture="arm64", tolerations=[taint])
        self.lab.api = Mock(return_value=review)
        self.lab.get = Mock(return_value=dict(metadata=dict(uid="node-1")))
        spec = self.lab.network_guest()["template"]["spec"]
        self.assertEqual(spec["tolerations"], [taint])
        affinity = spec["affinity"]["nodeAffinity"]["requiredDuringSchedulingIgnoredDuringExecution"]
        self.assertEqual(affinity["nodeSelectorTerms"], [
            dict(matchFields=[dict(key="metadata.name", operator="In", values=["worker"])])])
        for field, value in [("architecture", "amd64"), ("node", "other"), ("expectedNodeUID", "stale")]:
            self.lab.api.return_value = dict(review, **{field: value})
            with self.assertRaises(RuntimeError):
                self.lab.network_guest()

    def test_explicit_target_and_suite(self):
        for args in [self.args[:-2], self.args + ["--suite", "pool"],
                     self.args + ["--suite", "storage"], self.args + ["--timeout", "0"]]:
            with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
                options(args)
        for ns in ["default", "kube-system", "other/path", "", "-x"]:
            with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
                options(self.args + ["--namespace", ns])

    def test_delete_only_recorded_uid(self):
        self.lab.get = Mock(side_effect=[{"metadata": {"uid": "mine"}}, None])
        self.lab.remove("vm", "guest", "mine")
        args, kwargs = self.lab.kube.call_args
        self.assertEqual(args, ("delete",
            "--raw=/apis/kubevirt.io/v1/namespaces/desk-test/virtualmachines/guest", "-f", "-"))
        self.assertEqual(kwargs["manifest"]["preconditions"], {"uid": "mine"})
        self.assertEqual(kwargs["manifest"]["propagationPolicy"], "Foreground")

    def test_never_delete_replacements_or_namespace(self):
        self.lab.get = Mock(return_value={"metadata": {"uid": "other"}})
        for kind, uid in [("vm", "mine"), ("pod", ""), ("namespace", "other")]:
            with self.assertRaises((RuntimeError, ValueError)):
                self.lab.remove(kind, "guest", uid)
        self.lab.get.return_value = None
        self.lab.remove("vm", "guest", "mine")
        self.lab.kube.assert_not_called()

    def test_pool_replacement_refuses_mutation(self):
        self.lab.api = Mock(return_value={"items": [dict(name="guest", uid="other")]})
        with self.assertRaises(RuntimeError):
            self.lab.cleanup_pool("guest", "mine")
        self.assertEqual(self.lab.api.call_count, 1)

    def test_metrics_require_target_and_namespace_isolation(self):
        good = ('clusterdesk_vm_status{namespace="desk-test",vm="guest"} 1\n'
                'clusterdesk_node_cpu_used_cores{node="worker"} 1\n'
                'clusterdesk_node_memory_used_bytes{node="worker"} 1\n')
        scoped_samples(good, "desk-test", "guest")
        for bad in ["", good.replace("guest", "other"), good + good.replace("desk-test", "other")]:
            with self.assertRaises(RuntimeError):
                scoped_samples(bad, "desk-test", "guest")

    def test_fixture_cleans_up_after_failed_check(self):
        self.lab.kube.return_value = '{"metadata":{"uid":"mine"}}'
        self.lab.remove = Mock()
        with contextlib.redirect_stdout(io.StringIO()), self.assertRaisesRegex(RuntimeError, "failure"):
            with self.lab.fixture("vm", "guest", {}):
                raise RuntimeError("failure")
        self.lab.remove.assert_called_once_with("vm", "guest", "mine")

    def test_disk_cleanup_requires_original_claim_and_exclusive_owner(self):
        review = dict(uid="mine", resourceVersion="4", claimUid="claim", claimVersion="9")
        self.lab.api = Mock(return_value=review)
        self.lab.get = Mock(return_value={"metadata": {"uid": "claim", "ownerReferences": []}})
        for claim in ["other", "claim"]:
            with self.assertRaises(RuntimeError):
                self.lab.cleanup_disk("disk", "mine", {"disk": claim})
        self.assertEqual(self.lab.api.call_count, 2)
        refs = [dict(uid="mine", kind="DataVolume", name="disk")]
        self.lab.get.side_effect = [{"metadata": {"uid": "claim", "ownerReferences": refs}}, None, None]
        self.lab.cleanup_disk("disk", "mine", {"disk": "claim"})
        self.lab.api.assert_called_with("/disks/disk/management", "DELETE",
                                        dict(review, confirmName="disk"), status=202)

    def test_storage_rejects_private_url_and_unpinned_verifier(self):
        args = self.args + ["--suite", "storage", "--storage-class", "test", "--raw-bytes", "32",
                            "--sha256", "a" * 64, "--verifier-image", "example.org/check@sha256:" + "b" * 64,
                            "--image-url", "https://example.org/test.qcow2"]
        options(args)
        for extra in [["--image-url", "https://example.org/test?private=value"],
                      ["--image-url", "https://user@example.org/test"], ["--verifier-image", "busybox"]]:
            with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
                options(args + extra)

    def test_registry_needs_pinned_input_and_full_raw_expectation(self):
        args = self.args + ["--suite", "registry", "--storage-class", "test", "--raw-bytes", "32",
                            "--sha256", "a" * 64, "--verifier-image", "example.org/check@sha256:" + "b" * 64,
                            "--registry-image", "example.org/disks/demo@sha256:" + "c" * 64]
        self.assertFalse(options(args).expand_registry_copy)
        self.assertTrue(options(args + ["--expand-registry-copy"]).expand_registry_copy)
        with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
            options(self.args + ["--expand-registry-copy"])
        for extra in [["--registry-image", "example.org/disks/demo:latest"],
                      ["--registry-image", "user@host/image@sha256:" + "a" * 64],
                      ["--raw-bytes", "0"], ["--sha256", "unknown"]]:
            with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
                options(args + extra)

    def test_bounded_wait(self):
        with patch("milestones.time.monotonic", side_effect=[0, 1, 9999]), patch("milestones.time.sleep"):
            with self.assertRaisesRegex(TimeoutError, "ready"):
                self.lab.wait("ready", lambda: False)


if __name__ == "__main__":
    unittest.main()
