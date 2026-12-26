import hashlib
import json
import unittest
from types import SimpleNamespace
from unittest.mock import Mock, patch

import image_deployment as trial


class ImageDeploymentTests(unittest.TestCase):
    def test_index_must_match_digest_and_include_both_linux_architectures(self):
        manifest = {
            "schemaVersion": 2,
            "mediaType": "application/vnd.oci.image.index.v1+json",
            "manifests": [
                {"platform": {"os": "linux", "architecture": arch},
                 "digest": "sha256:" + ("a" if arch == "arm64" else "b") * 64}
                for arch in ("arm64", "amd64")
            ],
        }
        raw = json.dumps(manifest).encode()
        image = "docker.io/library/busybox@sha256:" + hashlib.sha256(raw).hexdigest()
        trial.verify_index(image, raw)
        with self.assertRaisesRegex(RuntimeError, "digest"):
            trial.verify_index(image, raw + b" ")
        manifest["manifests"].pop()
        raw = json.dumps(manifest).encode()
        image = image.split("@")[0] + "@sha256:" + hashlib.sha256(raw).hexdigest()
        with self.assertRaisesRegex(RuntimeError, "amd64"):
            trial.verify_index(image, raw)

    def test_wrong_target_or_read_only_candidate_never_mutates(self):
        options = SimpleNamespace(context="k3s-lab", expect_server=trial.SERVER, port=8077)
        lab = trial.Lab(options)
        lab.k = Mock(return_value="https://wrong:6443")
        lab.api = Mock()
        with self.assertRaisesRegex(RuntimeError, "API server"):
            lab.check_target()
        lab.api.assert_not_called()

        lab.k = Mock(return_value=trial.SERVER)
        lab.api = Mock(return_value={"mode": "local", "authenticated": True, "writable": False})
        with self.assertRaisesRegex(RuntimeError, "writable"):
            lab.check_target()
        lab.k.assert_called_once()

    def test_wrong_uid_or_owner_blocks_cleanup(self):
        fixture = trial.Fixture(Mock(), "arm64", {}, "local-path", False)
        fixture.uid = "old"
        for uid, label in (("replacement", fixture.ns), ("old", "foreign")):
            fixture.lab.get.return_value = {"metadata": {
                "name": fixture.ns, "uid": uid, "labels": {trial.MARK: label},
            }}
            with self.assertRaisesRegex(RuntimeError, "identity"):
                fixture.cleanup()
        fixture.lab.delete.assert_not_called()

    def test_provider_absence_fails_closed(self):
        lab = trial.Lab(SimpleNamespace(context="k3s-lab", expect_server=trial.SERVER, port=8077))
        lab.get = Mock(return_value=None)
        with self.assertRaisesRegex(RuntimeError, "StorageClass"):
            lab.check_storage("longhorn", "arm64", True)

    def test_wait_is_bounded(self):
        with patch.object(trial.time, "monotonic", side_effect=[0, 2]),                 patch.object(trial.time, "sleep") as sleep:
            with self.assertRaisesRegex(RuntimeError, "Timed out.*fixture"):
                trial.wait_for(Mock(return_value=None), "fixture", timeout=1)
        sleep.assert_not_called()

    def test_amd64_worker_toleration_is_exact_and_control_plane_is_excluded(self):
        node = {
            "metadata": {"uid": "node", "labels": {
                "kubernetes.io/arch": "amd64", "kubernetes.io/os": "linux",
                "kubernetes.io/hostname": "worker",
            }},
            "spec": {"taints": [trial.AMD64_TAINT.copy()]},
            "status": {"conditions": [{"type": "Ready", "status": "True"}] + [
                {"type": key, "status": "False"}
                for key in ("DiskPressure", "MemoryPressure", "PIDPressure")
            ]},
        }
        self.assertTrue(trial.eligible(node, "amd64"))
        node["spec"]["taints"][0]["value"] = "unexpected"
        self.assertFalse(trial.eligible(node, "amd64"))
        node["spec"]["taints"][0]["value"] = "virtualization"
        node["metadata"]["labels"]["node-role.kubernetes.io/master"] = ""
        self.assertFalse(trial.eligible(node, "amd64"))

    def test_cleanup_uses_uid_precondition_and_waits_for_pv(self):
        fixture = trial.Fixture(Mock(), "arm64", {}, "local-path", False)
        fixture.uid, fixture.pv = "same-uid", "fixture-pv"
        fixture.lab.get.side_effect = [{"metadata": {
            "name": fixture.ns, "uid": fixture.uid, "labels": {trial.MARK: fixture.ns},
        }}, None, None]
        fixture.cleanup()
        fixture.lab.delete.assert_called_once_with(f"/api/v1/namespaces/{fixture.ns}", fixture.uid)
        fixture.lab.get.assert_any_call("pv", "fixture-pv", missing=True)

    def test_failed_apply_response_reopens_receipt_without_second_write(self):
        fixture = trial.Fixture(Mock(), "arm64", {}, "local-path", False)
        fixture.guard = Mock()
        fixture.references = Mock()
        review = {"state": "reviewed", "reviewId": "token", "requestId": fixture.request,
                  "namespace": fixture.ns, "name": trial.APP, "deploymentUID": "verified"}
        observed = {**review, "state": "pending", "serviceUID": "private"}
        fixture.lab.api.side_effect = [review, TimeoutError(), observed]
        draft = {"namespace": fixture.ns, "name": trial.APP}
        result, apply = fixture.step("resume", draft, "verified")
        self.assertEqual(result, observed)
        self.assertEqual(apply["confirm"], f"{fixture.ns}/{trial.APP}")
        self.assertEqual([call.args[0].rsplit("/", 1)[1] for call in fixture.lab.api.call_args_list],
                         ["review", "apply", fixture.request])

    def test_denied_review_stops_before_apply(self):
        fixture = trial.Fixture(Mock(), "arm64", {}, "local-path", False)
        fixture.guard = Mock()
        fixture.references = Mock()
        fixture.lab.api.side_effect = RuntimeError("HTTP 403")
        with self.assertRaisesRegex(RuntimeError, "403"):
            fixture.step("create", {})
        self.assertEqual(fixture.lab.api.call_count, 1)

    def test_explicit_local_path_works_for_both_architectures(self):
        lab = trial.Lab(SimpleNamespace(context="k3s-lab", expect_server=trial.SERVER, port=8077))
        storage = {"provisioner": "rancher.io/local-path", "reclaimPolicy": "Delete",
                   "volumeBindingMode": "WaitForFirstConsumer"}
        lab.get = Mock(return_value=storage)
        for arch in ("arm64", "amd64"):
            lab.check_storage("local-path", arch, False)
        with self.assertRaisesRegex(RuntimeError, "StorageClass"):
            lab.check_storage("x86-local-ssd", "amd64", False)
        storage["reclaimPolicy"] = "Retain"
        with self.assertRaisesRegex(RuntimeError, "Delete reclamation"):
            lab.check_storage("local-path", "amd64", False)
