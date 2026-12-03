"""Offline checks for administration qualification. No network or real credentials."""

import json
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock, patch

from administration import Application, Fixtures, activity_matches, delete_payload, revision
from sandbox import Sandbox


class AdministrationTests(unittest.TestCase):
    def test_delete_uses_api_uid_precondition_and_foreground_collection(self):
        box = Mock()
        Sandbox.delete_owned(box, "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines/demo", "mine")
        args, opts = box.kube.call_args
        self.assertEqual(
            args, ("delete", "--raw=/apis/kubevirt.io/v1/namespaces/lab/virtualmachines/demo", "-f", "-")
        )
        self.assertEqual(opts["manifest"]["preconditions"], {"uid": "mine"})
        self.assertEqual(opts["manifest"]["propagationPolicy"], "Foreground")
        with self.assertRaises(ValueError):
            Sandbox.delete_owned(box, "/example", "")

    def test_cleanup_never_deletes_namespace_or_replacement(self):
        box = Mock()
        fixtures = Fixtures(box, "lab", 3)
        fixtures.record_disk("fixture", "mine")
        box.kube.return_value = json.dumps({"metadata": {"uid": "replacement"}})
        with self.assertRaisesRegex(RuntimeError, "identity"):
            fixtures.cleanup()
        box.delete_owned.assert_not_called()

    def test_cleanup_preserves_disks_when_vm_replaced(self):
        box = Mock()
        fixtures = Fixtures(box, "lab", 3)
        fixtures.record_disk("fixture", "mine")
        fixtures.vm = ("guest", "original")
        box.kube.return_value = json.dumps({"metadata": {"uid": "replacement"}})
        with self.assertRaisesRegex(RuntimeError, "identity"):
            fixtures.cleanup()
        box.delete_owned.assert_not_called()

    def test_cleanup_only_removes_recorded_resources(self):
        box = Mock()
        fixtures = Fixtures(box, "lab", 3)
        fixtures.record_disk("fixture", "mine")
        box.kube.side_effect = [json.dumps({"metadata": {"uid": "mine"}}), "", "", ""]
        fixtures.cleanup()
        box.delete_owned.assert_called_once_with(
            "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes/fixture", "mine"
        )

    def test_cleanup_refuses_changed_claim_owner(self):
        box = Mock()
        fixtures = Fixtures(box, "lab", 3)
        fixtures.record_disk("fixture", "mine")
        box.kube.side_effect = [
            json.dumps({"metadata": {"uid": "mine"}}),
            json.dumps({"metadata": {"uid": "claim", "ownerReferences": [{"uid": "other"}]}}),
        ]
        with self.assertRaisesRegex(RuntimeError, "owner"):
            fixtures.cleanup()
        box.delete_owned.assert_not_called()

    def test_cleanup_removes_only_recorded_orphan_revision_with_atomic_preconditions(self):
        fixtures, box, name = self.revision_fixture()
        box.kube.side_effect = [
            "controllerrevision.apps/" + name,
            json.dumps(
                {
                    "metadata": {"uid": "mine", "resourceVersion": "42"},
                }
            ),
            "",
            "",
        ]
        fixtures.cleanup_revisions()
        self.assertEqual(
            box.kube.call_args_list[2].args,
            ("delete", "--raw=/apis/apps/v1/namespaces/lab/controllerrevisions/" + name, "-f", "-"),
        )
        opts = box.kube.call_args_list[2].kwargs["manifest"]
        self.assertEqual(opts["preconditions"], {"uid": "mine", "resourceVersion": "42"})
        self.assertEqual(opts["propagationPolicy"], "Orphan")

    def revision_fixture(self, owner_uid="vm-uid"):
        box = Mock()
        fixtures = Fixtures(box, "lab", 3)
        fixtures.vm = ("guest", "vm-uid")
        name = "revision-start-vm-vm-uid-3"
        owner = {
            "apiVersion": "kubevirt.io/v1",
            "kind": "VirtualMachine",
            "name": "guest",
            "uid": owner_uid,
            "controller": True,
        }
        box.kube.side_effect = [
            "controllerrevision.apps/unrelated\ncontrollerrevision.apps/" + name,
            json.dumps({"metadata": {"uid": "mine", "ownerReferences": [owner]}}),
        ]
        fixtures.record_revisions()
        self.assertEqual(box.kube.call_count, 2)
        box.kube.reset_mock()
        return fixtures, box, name

    def test_refuses_unverified_replaced_or_adopted_revision(self):
        for owner, uid, owners in (
            ("other", "mine", []),
            ("vm-uid", "other", []),
            ("vm-uid", "mine", [{"uid": "new-owner"}]),
        ):
            with self.subTest(owner=owner, uid=uid, owners=owners):
                fixtures, box, name = self.revision_fixture(owner)
                box.kube.side_effect = [
                    "controllerrevision.apps/" + name,
                    json.dumps(
                        {"metadata": {"uid": uid, "resourceVersion": "42", "ownerReferences": owners}}
                    ),
                ]
                with self.assertRaisesRegex(RuntimeError, "UID " + uid):
                    fixtures.cleanup_revisions()
                self.assertEqual(box.kube.call_count, 2)

    def test_keep_request_copies_review_and_preserves_disks(self):
        review = {
            "resourceVersion": "12",
            "instanceUID": "i",
            "instanceVersion": "8",
            "deleteReview": "digest",
            "ownedDisks": [],
            "retainedDisks": ["boot"],
            "deleteReason": "",
        }
        self.assertEqual(
            revision(review), {"resourceVersion": "12", "instanceUID": "i", "instanceVersion": "8"}
        )
        payload = delete_payload(review, "guest")
        self.assertEqual(payload["deleteReview"], "digest")
        self.assertEqual(payload["retainedDisks"], ["boot"])
        self.assertEqual(payload["confirmName"], "guest")
        self.assertFalse(payload["deleteOwnedDisks"])

    def test_activity_requires_exact_successful_fixture_action(self):
        row = {
            "namespace": "lab",
            "actor": "operator",
            "resource": "guest",
            "status": 202,
            "requestId": "rid",
            "time": "2026-12-03T00:00:00Z",
            "action": "POST /api/v1/namespaces/{ns}/vms/{name}/restart",
        }

        def matches(entry):
            return activity_matches(entry, "lab", "operator", "guest", "restart")

        self.assertTrue(matches(row))
        for field, value in (
            ("namespace", "other"),
            ("actor", "other"),
            ("resource", "other"),
            ("status", 409),
            ("requestId", ""),
            ("action", "POST /other/restart"),
        ):
            self.assertFalse(matches(dict(row, **{field: value})), field)

    def test_requires_https_before_loading_credentials(self):
        with patch.object(Path, "read_text") as read:
            with self.assertRaises(ValueError):
                Application(SimpleNamespace(ingress=None), "operator", Path("absent"))
            read.assert_not_called()


if __name__ == "__main__":
    unittest.main()
