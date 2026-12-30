import unittest

from history import cache_status, sample


class Timing(unittest.TestCase):
    def setUp(self):
        self.run = dict(databaseId=1, attempt=2, headSha="a" * 40)
        self.job = dict(name="contracts", labels=["ubuntu-24.04"], conclusion="success",
                        started_at="2026-12-30T10:00:00Z", completed_at="2026-12-30T10:05:00Z")
        self.job["steps"] = [dict(self.job, name="Test UI in Chromium", started_at="2026-12-30T10:01:00Z")]

    def test_only_current_attempt_and_timing_fields(self):
        result = sample(self.run, [dict(self.job, name="publish"), self.job])
        self.assertEqual(result["contracts_seconds"], 300)
        self.assertEqual(result["ui_seconds"], 240)
        self.assertEqual(result["attempt"], 2)
        self.assertNotIn("steps", result)

    def test_incomparable(self):
        for change in [dict(conclusion="failure"), dict(labels=["other"]), dict(steps=[]),
                       dict(started_at="2026-12-30T10:05:01Z")]:
            with self.subTest(change=change), self.assertRaises(ValueError):
                sample(self.run, [dict(self.job, **change)])

    def test_cache_status_does_not_expose_keys(self):
        self.assertEqual(cache_status(b"Cache restored from key: setup-go-Linux-x64-private"), "restored")
        self.assertEqual(cache_status(b"Cache not found for input keys: setup-go-Linux-private"), "miss")
        self.assertEqual(cache_status(b"Cache restored from key: unrelated"), "unknown")
