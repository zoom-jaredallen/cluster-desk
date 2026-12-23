"""Compare repeated, matched Go benchmarks. Time is diagnostic on shared runners."""
import argparse
import math
import statistics
from pathlib import Path


def parse(text):
    host, cases = {}, {}
    if "PASS" not in text.splitlines() or "FAIL" in text:
        raise ValueError("expected a successful test run")
    for line in text.splitlines():
        key, _, value = line.partition(": ")
        if key in {"goos", "goarch", "pkg", "cpu"}:
            host[key] = value
        if not line.startswith("Benchmark"):
            continue
        name, iterations, *fields = line.split()
        if len(fields) % 2 or int(iterations) < 1:
            raise ValueError("incomplete benchmark row")
        row = dict(zip(fields[1::2], map(float, fields[::2])))
        if not {"B/op", "ns/op", "allocs/op"} <= row.keys() or any(
            not math.isfinite(x) or x < 0 for x in row.values()
        ):
            raise ValueError("expected -benchmem results")
        if name.startswith("BenchmarkNetworkInventory/") and "lists/op" not in row:
            raise ValueError("missing list count")
        cases.setdefault((name, int(iterations)), []).append(row)
    if not cases or not {"goos", "goarch", "pkg"} <= host.keys():
        raise ValueError("missing environment or benchmarks")
    return host, cases


def compare(before, after):
    if before[0] != after[0] or before[1].keys() != after[1].keys():
        raise ValueError("different environment, cases or iteration count")
    results, failures = [], []
    for case, baseline in before[1].items():
        candidate = after[1][case]
        if len(baseline) < 3 or len(baseline) != len(candidate):
            raise ValueError("use equal sample counts of at least three")
        if any(row.keys() != baseline[0].keys() for row in baseline + candidate):
            raise ValueError("metrics differ")
        for metric in sorted(baseline[0]):
            old, new = (statistics.median(r[metric] for r in group)
                        for group in (baseline, candidate))
            line = f"{case[0]} {metric} {old:g} -> {new:g} (n={len(candidate)})"
            results.append(line)
            if ((metric == "B/op" and new * 10 > old * 11)
                    or (metric == "lists/op" and new > old)):
                failures.append(line)
    return results, failures


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("candidate", type=Path)
    args = parser.parse_args()
    try:
        report, failures = compare(parse(args.baseline.read_text()), parse(args.candidate.read_text()))
    except ValueError as exc:
        parser.error(str(exc))
    print(*report, sep="\n")
    if failures:
        raise SystemExit("Regression requires review\n" + "\n".join(failures))
