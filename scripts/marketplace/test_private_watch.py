import copy
import unittest
from datetime import UTC, datetime, timedelta
from unittest.mock import Mock

from private_watch import authorize, evidence_key, promote, validate_policy


class PrivateWatchTests(unittest.TestCase):
    def setUp(self):
        self.now = datetime.now(UTC)
        self.sha = "a" * 40
        self.row = {
            "state": "candidate",
            "app": "headlamp",
            "proof": "sha256:" + "b" * 64,
            "base": "1.0.0",
            "version": "1.0.1",
        }
        self.run = {
            "event": "schedule",
            "head_sha": self.sha,
            "head_branch": "main",
            "path": ".github/workflows/helm-watch.yml",
            "conclusion": "success",
            "repository": {"full_name": "zoom-jaredallen/cluster-desk-apps"},
            "created_at": self.now.isoformat(),
            "run_attempt": 1,
            "id": 40,
        }
        self.jobs = [
            {
                "name": f"verify headlamp {arch} " + "b" * 64,
                "conclusion": "success",
                "head_sha": self.sha,
                "run_id": 40,
                "run_attempt": 1,
            }
            for arch in ["amd64", "arm64"]
        ]

    def test_both_architectures(self):
        authorize(self.row, self.run, self.jobs, self.sha, self.now)
        for jobs in (
            [],
            self.jobs[:1],
            self.jobs * 2,
            [self.jobs[0]] * 2,
            [self.jobs[0], dict(self.jobs[1], conclusion="skipped")],
        ):
            with self.assertRaises(ValueError):
                authorize(self.row, self.run, jobs, self.sha, self.now)

    def test_replay_or_wrong_workflow(self):
        for changes in (
            {"event": "workflow_dispatch"},
            {"head_branch": "other"},
            {"head_sha": "0" * 40},
            {"path": "other.yml"},
            {"run_attempt": 2},
            {"conclusion": "failure"},
            {"created_at": (self.now - timedelta(days=3)).isoformat()},
        ):
            with self.assertRaises(ValueError):
                authorize(
                    self.row, dict(self.run, **changes), self.jobs, self.sha, self.now
                )
        for changes in (
            {"state": "rehearsal"},
            {"version": "2.0.0"},
            {"app": "plex"},
            {"version": "1.0.0"},
            {"proof": "sha256:" + "c" * 64},
        ):
            with self.assertRaises(ValueError):
                authorize(
                    dict(self.row, **changes), self.run, self.jobs, self.sha, self.now
                )

    def test_no_implicit_upgrade_or_stable_policy(self):
        for policy in (
            {},
            {"automaticUpgrades": True},
            {"stable": True},
            {"target": "public"},
        ):
            with self.assertRaises(ValueError):
                validate_policy(policy)
        validate_policy({"target": "lab", "automaticUpgrades": False, "stable": False})

    def test_per_package_reuse(self):
        q = {
            "grant": {"package": {"digest": "a"}, "namespaceUID": "n", "signer": "s"},
            "snapshot": {"kubernetes": "a"},
            "rootDigest": "old",
            "rootRevision": 1,
            "renderer": "xyz",
        }
        key = evidence_key(q)
        self.assertEqual(key, evidence_key(dict(q, rootDigest="new", rootRevision=2)))
        for field in ("signer", "package", "namespaceUID"):
            changed = copy.deepcopy(q)
            changed["grant"][field] = "different"
            self.assertNotEqual(key, evidence_key(changed))
        self.assertNotEqual(key, evidence_key(dict(q, renderer="other")))

    def test_rejected_evidence_cannot_publish(self):
        publish = Mock()
        with self.assertRaises(ValueError):
            promote(self.row, self.run, self.jobs[:1], self.sha, self.now, publish)
        publish.assert_not_called()

    def test_admission_extension_changes_only_archive_selector_and_parameter_name(self):
        import tempfile
        from pathlib import Path

        from private_delivery import ADMISSION, extend_pins
        from render import canonical, digest

        with tempfile.TemporaryDirectory() as folder:
            current = Path(folder)
            target = current / "next"
            target.mkdir()
            original = {
                "kind": "ConfigMap",
                "metadata": {"name": "original", "namespace": "cluster-desk"},
                "immutable": True,
                "data": {"headlamp.archive": "old", "headlamp.values": "{}"},
            }
            (current / "limits.json").write_bytes(canonical(original))
            text = "spec == dyn({ 'chartContent': old,\n 'valuesContent': same })\nname: original\n"
            (current / ADMISSION).write_text(text)
            (current / "new.tgz").write_bytes(b"new")
            row = dict(self.row, archive=digest(b"new"))
            (current / "values.json").write_text('{"hostNetwork":true}')
            with self.assertRaises(ValueError):
                extend_pins(current, target, row, current)
            (current / "values.json").write_text("{}")
            updated = extend_pins(current, target, row, current)
            self.assertEqual(len(updated["data"]), 3)
            for key, value in original["data"].items():
                self.assertEqual(updated["data"][key], value)
            policy = (target / ADMISSION).read_text()
            self.assertIn(
                "request.namespace == 'headlamp' && dyn(object).spec.chartContent == ",
                policy,
            )
            self.assertIn(": old),\n 'valuesContent': same })", policy)
            self.assertEqual((current / ADMISSION).read_text(), text)

    def test_untrusted_jobs_never_read_keys_or_issue_install_commands(self):
        import tempfile
        from pathlib import Path
        from unittest.mock import patch

        from private_watch import POLICY, cycle
        from render import canonical

        with tempfile.TemporaryDirectory() as directory:
            home = Path(directory)
            (home / "policy.json").write_bytes(canonical(POLICY))
            (home / "revision").write_text(self.sha)
            with (
                patch(
                    "private_watch.gh",
                    side_effect=[{"sha": self.sha}, {"workflow_runs": []}],
                ),
                patch("private_snapshot.keys") as keys,
                patch("private_delivery.publish") as publish,
            ):
                cycle(home)
                keys.assert_not_called()
                publish.assert_not_called()

    def test_admission_rollback_restores_prior_policy(self):
        from pathlib import Path
        from unittest.mock import call, patch

        from private_delivery import ADMISSION, activate_pins

        current, target = Path("1"), Path("2")
        cm = {"immutable": True, "data": {}}
        with (
            patch("private_delivery.check_pins"),
            patch("private_delivery.preflight_pins"),
            patch("private_delivery.kube", return_value=cm),
            patch("private_delivery.read", return_value=cm),
            patch("private_delivery.push_mounts") as push,
            patch("private_delivery.verify", side_effect=ValueError("rejected")),
        ):
            with self.assertRaises(ValueError):
                activate_pins(Path.cwd(), current, target)
            self.assertEqual(
                push.call_args_list,
                [call(current, target, ADMISSION), call(target, current, ADMISSION)],
            )


class ApprovalMountTests(unittest.TestCase):
    def test_reject_lost_or_shadowed_policy(self):
        from private_delivery import verify_mounts

        expected = {
            "env": [{"name": "POLICY", "value": "/policy"}],
            "volumes": [{"name": "grants", "configMap": {"name": "signed"}}],
            "volumeMounts": [
                {"name": "grants", "mountPath": "/policy", "readOnly": True}
            ],
        }
        live = copy.deepcopy(expected)
        live["volumes"][0]["configMap"]["defaultMode"] = 420
        verify_mounts(expected, live, live)
        for key in expected:
            for replacement in ([], live[key] * 2):
                changed = dict(live, **{key: replacement})
                with self.assertRaisesRegex(ValueError, "mount drift"):
                    verify_mounts(expected, changed, changed)
        for key, attr, value in [
            ("env", "value", "/elsewhere"),
            ("volumeMounts", "readOnly", False),
            ("volumeMounts", "mountPath", "/other"),
            ("volumes", "configMap", {"name": "other"}),
        ]:
            changed = copy.deepcopy(live)
            changed[key][0][attr] = value
            with self.assertRaisesRegex(ValueError, "mount drift"):
                verify_mounts(expected, changed, changed)


class SignedInventoryTests(unittest.TestCase):
    def test_only_unblocked_signed_entries_have_grants(self):
        from private_snapshot import expected_grants

        rows = [{"id": app} for app in ("seerr", "plex", "jellyfin")]
        cards = [
            {"id": "seerr", "blocked": "Requires Flux"},
            {"id": "plex", "blocked": "Pending"},
            {"id": "jellyfin"},
        ]
        self.assertEqual(expected_grants(rows, cards), {"jellyfin"})
        del cards[0]["blocked"]
        self.assertEqual(expected_grants(rows, cards), {"seerr", "jellyfin"})
        for invalid in (cards[:2], cards + cards[:1], [{"id": "other"}] + cards[1:]):
            with self.assertRaises(ValueError):
                expected_grants(rows, invalid)
        del cards[1]["blocked"]
        with self.assertRaises(ValueError):
            expected_grants(rows, cards)
