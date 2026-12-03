import unittest
from unittest.mock import Mock

from connectivity import read_marker, guest_spec


class Connectivity(unittest.TestCase):
    def test_marker_survives_fragmentation_and_ignores_other_guests(self):
        boot = b"12345678-abcd-4abc-9abc-123456789012"
        conn = Mock()
        conn.recv.side_effect = [b"other-" + boot + b"\nfixture-", boot[:18], boot[18:] + b"\r\n"]
        self.assertEqual(read_marker(conn, "fixture", 2), "fixture-" + boot.decode())

    def test_closed_console_cannot_pass(self):
        conn = Mock()
        conn.recv.return_value = b""
        with self.assertRaises(RuntimeError):
            read_marker(conn, "fixture", 2)

    def test_guest_keeps_placement_and_only_publishes_http(self):
        spec = dict(template=dict(spec=dict(architecture="arm64", nodeSelector={"host": "edge"}, domain={})))
        guest_spec(spec, "fixture", "example.org/disk")
        guest = spec["template"]["spec"]
        self.assertEqual(guest["nodeSelector"], {"host": "edge"})
        self.assertEqual(guest["domain"]["devices"]["interfaces"][0]["ports"], [{"port": 8080}])
        self.assertEqual(guest["volumes"][-1]["configMap"]["name"], "fixture")
        self.assertIn("boot_id", guest["volumes"][1]["cloudInitNoCloud"]["userData"])

    def test_move_uses_only_explicit_eligible_destination_and_current_instance(self):
        from connectivity import move_request
        review = dict(resourceVersion="1", instanceUID="guest", instanceVersion="2",
                      targets=[dict(name="other", uid="unselected", architecture="arm64"),
                               dict(name="blocked", uid="x", architecture="arm64", reason="taint"),
                               dict(name="wrong", uid="y", architecture="amd64"),
                               dict(name="chosen", uid="z", architecture="arm64")])
        result = move_request(review, "guest", "arm64", ["blocked", "wrong", "chosen"])
        self.assertEqual(result, dict(resourceVersion="1", instanceUID="guest", instanceVersion="2",
                                      node="chosen", nodeUID="z"))
        for uid, names in [("changed", ["chosen"]), ("guest", ["blocked", "wrong"])]:
            with self.assertRaises(RuntimeError):
                move_request(review, uid, "arm64", names)

    def test_both_continuity_checks_run_even_on_failure(self):
        from connectivity import check_continuity
        serial = Mock(return_value="rebooted")
        with self.assertRaisesRegex(RuntimeError, "HTTP failed.*serial failed"):
            check_continuity("original", serial, Mock(side_effect=TimeoutError()))
        serial.assert_called_once()

    def test_cancel_matches_exact_instance_transfer_and_destination(self):
        from connectivity import cancellation
        move = dict(name="move", uid="m", resourceVersion="7", active=True,
                    mode="PreCopy", target="dst", cancelReason="")
        def request(**changes):
            return cancellation(dict(instanceUID="guest", migration=dict(move, **changes)), "guest", "m", "dst")
        self.assertEqual(request(), dict(instanceUID="guest", name="move", uid="m", resourceVersion="7"))
        for changes in [dict(uid="other"), dict(target="other"), dict(mode="PostCopy"),
                        dict(active=False), dict(cancelReason="blocked"), dict(resourceVersion="")]:
            self.assertIsNone(request(**changes))
        self.assertIsNone(cancellation(dict(instanceUID="new", migration=move), "guest", "m", "dst"))

    def test_cancellation_requires_confirmation_on_original_host(self):
        from connectivity import verify_outcome
        verify_outcome(True, True, "cancelled", "src", "src", "dst")
        verify_outcome(False, False, "moved", "dst", "src", "dst")
        for args in [(True, True, "failed", "src"), (True, False, "cancelled", "src"),
                     (True, True, "cancelled", "dst"), (True, True, "moved", "dst"),
                     (False, False, "moved", "src"), (False, False, "failed", "src")]:
            with self.assertRaises(RuntimeError):
                verify_outcome(*args, "src", "dst")

    def test_replaced_instance_stops_observation(self):
        from connectivity import instance_status
        box = Mock()
        box.owned.return_value = None
        with self.assertRaisesRegex(RuntimeError, "disappeared"):
            instance_status(box, "guest", "old")

    def test_conflict_refreshes_revision_and_waits_for_abort_result(self):
        from connectivity import await_move
        from unittest.mock import patch
        box = Mock()
        box.args.timeout = 5
        box.args.cancel_migration = True
        def state(**changes):
            return dict(status=dict(migrationState=dict(migrationUid="m", **changes)))
        box.owned.side_effect = [state(), state(), state(), state(failed=True, abortStatus="Succeeded")]
        box.api.side_effect = [dict(instanceUID="i", migration=dict(name="move", uid="m", resourceVersion=rv,
                                    mode="PreCopy", active=True, target="dst", cancelReason="")) for rv in ("1", "2")]
        box.try_cancel.side_effect = [False, True]
        with patch("connectivity.time.sleep"):
            self.assertEqual(await_move(box, "vm", "uid", "i", "dst"), ("m", True, "cancelled"))
        self.assertEqual([c.args[2]["resourceVersion"] for c in box.try_cancel.call_args_list], ["1", "2"])
        self.assertEqual(box.owned.call_count, 4)
