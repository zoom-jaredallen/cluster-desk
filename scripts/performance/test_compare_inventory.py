import unittest

from compare_inventory import compare, parse


def report(size=100, calls=20, repeats=3):
    return ("goos: linux\ngoarch: arm64\npkg: example\ncpu: Pi\n" +
            f"BenchmarkNetworkInventory/500-2  8  1000 ns/op  {calls} lists/op  {size} B/op  5 allocs/op\n" * repeats +
            "PASS\n")


class CompareInventory(unittest.TestCase):
    def test_median_and_budget(self):
        before = parse(report())
        after = parse(report(110, 12).replace("110 B/op", "200 B/op", 1))
        self.assertEqual(compare(before, after)[1], [])
        self.assertTrue(compare(before, parse(report(111)))[1])
        self.assertTrue(compare(before, parse(report(calls=21)))[1])

    def test_invalid_pair(self):
        for output in [report(repeats=1), report().replace("PASS", "FAIL"),
                       report().replace("Pi", "Other"), report().replace("500", "300"),
                       report().replace("B/op", "bytes")]:
            with self.subTest(output=output), self.assertRaises(ValueError):
                compare(parse(report()), parse(output))
