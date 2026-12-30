import json
import unittest

from baseline import benchmarks, coverage, parse_profile, test_counts as count_go


class Measurements(unittest.TestCase):
    def test_count_go_cases_once_without_outputs(self):
        events = [dict(Action="pass"), dict(Action="pass", Test="TestOne"),
                  dict(Action="pass", Test="TestOne/sub"), dict(Action="skip", Test="TestTwo"),
                  dict(Action="output", Test="TestOne", Output="private")]
        self.assertEqual(count_go("\n".join(map(json.dumps, events))),
                         {"passed": 1, "skipped": 1, "packages": 1})
        with self.assertRaises(ValueError):
            count_go('{"Action":"pass"}')

    def test_statement_weighting_and_race_counts(self):
        sample = "mode: atomic\na.go:2.5,9.1 3 14\na.go:12.1,14.2 5 0\n"
        self.assertEqual(coverage(sample), {"covered": 3, "statements": 8, "percent": 37.5})
        for bad in ["mode: set\n", "mode: set\nmissing", "mode: set\na.go:1 2 -1"]:
            with self.assertRaises(ValueError):
                coverage(bad)

    def test_skip_or_partial_baselines_are_rejected(self):
        for text in ["PASS", "goos: darwin\ngoarch: arm64\npkg: demo\nBenchmarkA 3 2 ns/op 5 B/op 2 allocs/op\nPASS"]:
            with self.assertRaises(ValueError):
                benchmarks(text)
        with self.assertRaises(ValueError):
            parse_profile("✔ unrelated\nℹ pass 1")

    def test_require_real_measurements_for_every_route(self):
        routes = ["dashboard", "fallback", "signed", "installed"]
        rows = [dict(name=name, bytes=100, requests=1) for name in routes]
        rows.extend(dict(name=f"hosts-{count}", commits=4, heapBytes=3000, p50=2, p95=4, chrome="test")
                    for count in (100, 1000, 5000))

        def parse():
            return parse_profile("\n".join("ℹ desk-profile " + json.dumps(row) for row in rows))

        self.assertEqual(parse()["dashboard"]["bytes"], 100)
        for row, key, value in [(0, "requests", 0), (1, "bytes", True), (4, "p95", 1), (5, "commits", 0)]:
            before = rows[row][key]
            rows[row][key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                parse()
            rows[row][key] = before
