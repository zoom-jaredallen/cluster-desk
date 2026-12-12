"""Summarize full-length Pi inventory runs. Partial captures are diagnostic only."""
from datetime import datetime
import json
from math import ceil
import sys


def timestamp(value):
    return datetime.fromisoformat(value.replace("Z", "+00:00")).timestamp()


def report(rows):
    header, *body = rows
    issues = []
    if not header.get("image") or not header.get("start"):
        issues.append("missing start record")
    if body and body[-1].get("complete") is True:
        if body.pop().get("failures") != 0:
            issues.append("sampler reported failures")
    else:
        issues.append("incomplete capture")
    result = dict(start=header.get("start"), image=header.get("image"), issues=issues)
    expected = []
    for phase in ("idle", "shared", "distinct", "soak"):
        interval, duration = (60, 86400) if phase == "soak" else (15, 600)
        samples = [r for r in body if r.get("phase") == phase]
        expected.extend([phase] * len(samples))
        if not samples:
            issues.append(phase + " missing")
            continue
        elapsed = [r["elapsed"] for r in samples]
        if (elapsed[0] > 1 or elapsed[-1] < duration or
                len(samples) < duration // interval + 1 or
                any(not 0 < b-a <= interval*1.5 for a, b in zip(elapsed, elapsed[1:]))):
            issues.append(phase + " coverage")
        errors = sum("error" in r for r in samples)
        reads = [q for r in samples for q in r.get("reads", [])]
        if errors or any(len(r.get("reads", [])) !=
                         (0 if phase == "idle" or i == duration // interval else 5)
                         for i, r in enumerate(samples)):
            issues.append(phase + " failed or missing batch")
        if any(q["warnings"] != 2 or q["objects"] for q in reads):
            issues.append(phase + " unexpected inventory")
        metrics = [r for r in samples if "cpu_at" in r]
        stats = result[phase] = dict(seconds=elapsed[-1], samples=len(samples),
                                    errors=errors, reads=len(reads))
        if reads:
            stats["p95_ms"] = sorted(q["ms"] for q in reads)[ceil(.95*len(reads))-1]
            stats["warnings"] = sum(q["warnings"] for q in reads)
        if len(metrics) != len(samples) or not metrics:
            issues.append(phase + " missing metrics")
        if not metrics:
            continue
        for k in ("rss", "working_set"):
            stats[k + "_peak_mib"] = round(max(r[k] for r in metrics) / 2**20, 2)
        points = [(timestamp(r["cpu_at"]), r["cpu_ns"]) for r in metrics]
        if any(t < s or t-s > interval*3 or n < m or (s == t and n != m)
               for (s, m), (t, n) in zip(points, points[1:])):
            issues.append(phase + " discontinuous CPU counters")
        first = next((i for i, r in enumerate(metrics)
                      if phase != "idle" or r["elapsed"] >= 300), -1)
        dt = points[-1][0] - points[first][0]
        if dt > 0:
            stats["mean_mcpu"] = round((points[-1][1]-points[first][1])/dt/1e6, 3)
        else:
            issues.append(phase + " insufficient CPU data")
    if expected != [r.get("phase") for r in body]:
        issues.append("unexpected phase order")
    times = [timestamp(r["at"]) for r in body if "at" in r]
    if len(times) != len(body) or any(not 0 < b-a <= 90 for a, b in zip(times, times[1:])):
        issues.append("wall clock gap")
    return result


if __name__ == "__main__":
    with open(sys.argv[1]) as stream:
        summary = report([json.loads(line) for line in stream])
    print(json.dumps(summary, indent=2))
    sys.exit(int(bool(summary["issues"])))
