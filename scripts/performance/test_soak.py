from datetime import datetime, timezone
import unittest
from unittest.mock import patch

import soak
from soak_report import report


def iso(sec):
    return datetime.fromtimestamp(sec, timezone.utc).isoformat()


class Capture(unittest.TestCase):
    def setUp(self):
        self.rows = [dict(start=iso(0), image="test")]
        now = 0
        for phase in ("idle", "shared", "distinct", "soak"):
            step, end = (60, 86400) if phase == "soak" else (15, 600)
            for elapsed in range(0, end+1, step):
                self.rows.append(dict(at=iso(now), phase=phase, elapsed=elapsed,
                                      cpu_at=iso(now), cpu_ns=now*2500000,
                                      rss=2**20, working_set=2**21,
                                      reads=[] if phase == "idle" or elapsed >= end else
                                      [dict(ms=i, warnings=2, objects=0) for i in range(5)]))
                now += step if elapsed < end else 1
        self.rows.append(dict(complete=True, failures=0))

    def test_complete(self):
        data = report(self.rows)
        self.assertEqual(data["issues"], [])
        self.assertEqual(data["idle"]["mean_mcpu"], 2.5)
        self.assertEqual(data["distinct"]["reads"], 200)
        self.assertEqual(data["soak"]["reads"], 7200)
        self.assertEqual(data["soak"]["p95_ms"], 4)

    def test_truncated_and_missing(self):
        self.assertIn("incomplete capture", report(self.rows[:-1])["issues"])
        del self.rows[-20]
        self.assertIn("soak coverage", report(self.rows)["issues"])

    def test_reset_and_failed_read(self):
        self.rows[15]["cpu_ns"] = 0
        self.rows[-3]["reads"].pop()
        self.rows[-4]["reads"][0]["warnings"] = 3
        issues = report(self.rows)["issues"]
        self.assertIn("idle discontinuous CPU counters", issues)
        self.assertIn("soak failed or missing batch", issues)
        self.assertIn("soak unexpected inventory", issues)

    @patch("soak.kube", return_value='{"status":{"containerStatuses":[{"ready":true,"restartCount":1}]}}')
    def test_restart(self, kube):
        with self.assertRaises(RuntimeError):
            soak.current("ns", "pod")
