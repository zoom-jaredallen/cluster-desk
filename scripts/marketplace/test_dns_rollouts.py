import unittest

from verify_dns_rollouts import verify


class DNSRolloutTest(unittest.TestCase):
    def test_distinguishes_replacement_from_restart(self):
        events = [
            "ADDED one",
            "MODIFIED one external-dns=0:true",
            "DELETED one external-dns=0:false",
            "ADDED two",
            "MODIFIED two external-dns=0:true",
            "DELETED two",
        ]
        self.assertEqual(verify(events, "qaaws"), 2)
        with self.assertRaisesRegex(ValueError, "restarted"):
            verify(events[:2] + ["MODIFIED one external-dns=1:true"] + events[2:], "qaaws")
        with self.assertRaisesRegex(ValueError, "Incomplete"):
            verify(events[:-1], "qaaws")
        with self.assertRaisesRegex(ValueError, "Overlapping"):
            verify(events[:2] + events[3:], "qaaws")
        with self.assertRaisesRegex(ValueError, "before all containers"):
            verify(events, "qaunifi")

    def test_recreate_can_delay_object_deletion(self):
        events = [
            "ADDED one",
            "MODIFIED one external-dns=0:true",
            "MODIFIED one external-dns=0:false",
            "ADDED two",
            "DELETED one",
            "MODIFIED two external-dns=0:true",
            "DELETED two",
        ]
        self.assertEqual(verify(events, "qaaws"), 2)
