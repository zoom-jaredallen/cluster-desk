import unittest

from traffic_report import measure


class TrafficReport(unittest.TestCase):
    def test_measured_counts_and_invalid_observations(self):
        key = "a" * 64
        cases = [
            {"expected": True, "observed": True},
            {"expected": False, "observed": True},
            {"expected": True, "observed": False},
        ]
        result = measure(key, key, 100, "acceptance", cases)
        self.assertEqual(
            (
                result["allowed"],
                result["denied"],
                result["replies"],
                result["unexpected"],
            ),
            (2, 1, 1, 1),
        )
        for after, samples in [
            ("b" * 64, cases),
            (key, cases[:1]),
            (key, []),
            (key, cases + [{"expected": False, "observed": None}]),
        ]:
            with self.assertRaises(ValueError):
                measure(key, after, 100, "acceptance", samples)
