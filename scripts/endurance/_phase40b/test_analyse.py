import unittest

from analyse import COUNTERS, SITES, STEPS, parse, replay, window


def line(event, ms, **values):
    return f"P40B {event} {ms} " + " ".join(str(values.get(k, 0)) for k in COUNTERS)


def trace():
    return [line("start", 0)] + [
        line("tick", 7500 + i * 15000, live=1048576, collections=i // 8)
        for i in range(480)
    ]


def checkpoints():
    rows = []
    for i, step in enumerate(STEPS):
        ms = 7200001 + i * 1000
        rows.extend([
            step,
            line("before", ms, forced=i*4, allocated=i*2048),
            line("collected", ms+1, forced=i*4+3, live=4096),
            "P40B sites" + " 0 0" * len(SITES),
            line("done", ms+2, forced=i*4+4, live=5120, allocated=i*2048+1024),
        ])
    return rows


class DiagnosticsTests(unittest.TestCase):
    def test_units_and_counts(self):
        r = window(trace(), 0)
        self.assertEqual(r["collections"], 59)
        self.assertEqual(r["idle_MiB"]["live"], 1)

    def test_gap(self):
        rows = trace()
        del rows[110]
        with self.assertRaises(ValueError):
            window(rows, 0)

    def test_forced_collection(self):
        rows = trace()
        rows[1] = line("tick", 7500, forced=1)
        with self.assertRaises(ValueError):
            window(rows, 0)

    def test_malformed_data(self):
        for value in ["P40B tick 1", "P40B sites 0 1 0", "P40B tick text", "log 1"]:
            with self.assertRaises(ValueError):
                parse(value, value.split()[1])

    def test_exclude_profile_work_and_preserve_negative_deltas(self):
        data = replay(checkpoints(), 7200)
        self.assertNotIn("prime", data)
        self.assertEqual(data["dashboard"]["allocated_KiB"], 1)
        self.assertEqual(data["dashboard"]["live_delta_KiB"], -1)

    def test_reject_overlap_or_reordered_workflows(self):
        rows = checkpoints()
        with self.assertRaises(ValueError):
            replay(rows, 7201)
        rows[5] = "installed"
        with self.assertRaises(ValueError):
            replay(rows, 7200)

    def test_missing_sample(self):
        rows = checkpoints()
        rows[-1] = line("done", 8000000, forced=43)
        with self.assertRaises(ValueError):
            replay(rows, 7200)


if __name__ == "__main__":
    unittest.main()
