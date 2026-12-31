"""Qualification rules use complete paired observations, never a best run."""
import unittest

from paired import compare


def point(p95=20, large=333_000_000, small=38_000_000, poll=18, lists=60):
    return dict(chrome="Chrome", host={"cpu": "fixture"}, values={
        "hosts-5000 p95": p95, "hosts-100 p95": 14, "hosts-1000 p95": 16,
        "RemoteS3Sync/87600 B/op": large, "RemoteS3Sync/10001 B/op": small,
        "SettingsPoll/remote-87600 allocs/op": poll, "ManagedWorkloads/parallelism=1 lists/op": lists,
        "dashboard bytes": 149_000})


class Paired(unittest.TestCase):
    def test_inclusive_limits_and_outlier(self):
        after = [point(22, 300_000_000, 39_900_000) for _ in range(5)]
        after[0] = point(500, 440_000_000)
        report = compare([point()] * 5, after)
        self.assertEqual(report["review"], [])
        self.assertEqual(report["medians"]["hosts-5000 p95"], [20, 22])

    def test_flag_each_missed_goal(self):
        after = point(22.1, 300_000_001, 39_900_001, 19, 61)
        after["values"]["dashboard bytes"] = 150_000
        self.assertEqual(len(compare([point()] * 5, [after] * 5)["review"]), 6)

    def test_single_poll_or_read_spike_is_visible(self):
        after = [point(large=298_000_000) for _ in range(5)]
        after[-1] = point(large=298_000_000, poll=19, lists=61)
        self.assertEqual(compare([point()] * 5, after)["review"], [
            "ManagedWorkloads/parallelism=1 lists/op", "SettingsPoll/remote-87600 allocs/op"])

    def test_refuse_unmatched_rounds(self):
        before = [point()] * 5
        for bad in [dict(point(), chrome="other"), dict(point(), host={}), dict(point(), values={})]:
            with self.assertRaises(ValueError):
                compare(before, before[:-1] + [bad])
        for a, b in [(before, before[:-1]), (before[:-1], before[:-1])]:
            with self.assertRaises(ValueError):
                compare(a, b)
