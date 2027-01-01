"""Validate private Phase 40B numeric counters and report only aggregate values."""

import argparse
import json
from pathlib import Path
from statistics import median

MIB = 1024**2
COUNTERS = (
    "live objects unused free released stacks allocated freed collections forced "
    "goal object_count total buckets scan goroutines"
).split()
SITES = "probe regex catalog kubernetes json app crypto http runtime other".split()
STEPS = (
    "prime idle signin dashboard refresh scoped all paging reconnect discover installed"
).split()


def require(valid, message):
    if not valid:
        raise ValueError(message)


def parse(line, expected):
    fields = line.split()
    require(fields[:2] == ["P40B", expected], "Unexpected event")
    require(all(s.isascii() and s.isdecimal() for s in fields[2:]), "Expected integers")
    values = list(map(int, fields[2:]))
    if expected == "sites":
        return dict(zip(SITES, zip(values[::2], values[1::2], strict=True), strict=True))
    return dict(zip(["time", *COUNTERS], values, strict=True))


def window(lines, start):
    require(lines, "Missing trace")
    parse(lines[0], "start")
    ticks = [parse(line, "tick") for line in lines[1:]]
    first = start * 1000
    end = first + 7_200_000
    rows = [tick for tick in ticks if first <= tick["time"] <= end]
    require(479 <= len(rows) <= 481, "Incomplete diagnostic trace")
    require(rows[0]["time"] - first <= 17_000 and end - rows[-1]["time"] <= 17_000,
            "Missing endpoint")
    for a, b in zip(rows, rows[1:]):
        require(13_000 <= b["time"] - a["time"] <= 17_000, "Unexpected cadence")
        require(b["collections"] >= a["collections"], "Collection counter reset")
    require(not any(row["forced"] for row in rows), "Forced GC during endurance")
    idle = [row for row in rows if row["time"] > end - 600_000]
    keys = ("live", "objects", "unused", "free", "released", "stacks", "scan")
    return {
        "ticks": len(rows),
        "collections": rows[-1]["collections"] - rows[0]["collections"],
        "idle_MiB": {k: median(row[k] for row in idle) / MIB for k in keys},
    }


def replay(lines, end):
    require(len(lines) == len(STEPS) * 5, "Incomplete replay")
    results = {}
    last = None
    for i, name in enumerate(STEPS):
        step, before, collected, sites, done = lines[5*i:5*i+5]
        require(step == name, "Unexpected step")
        b = parse(before, "before")
        c = parse(collected, "collected")
        s = parse(sites, "sites")
        d = parse(done, "done")
        require(end * 1000 < b["time"] <= c["time"] <= d["time"], "Invalid profile time")
        require(c["forced"] == b["forced"] + 3 and d["forced"] == c["forced"] + 1,
                "Missing collection at checkpoint")
        if last:
            prev, old = last
            require(prev["time"] < b["time"] and prev["forced"] == b["forced"],
                    "Invalid profile sequence")
            require(b["allocated"] >= prev["allocated"], "Allocation counter reset")
            results[name] = {
                "allocated_KiB": (b["allocated"] - prev["allocated"]) / 1024,
                "live_delta_KiB": (c["live"] - prev["live"]) / 1024,
                "live_after_KiB": c["live"] / 1024,
                "raw_sample_delta_KiB": {k: (s[k][0] - old[k][0]) / 1024 for k in SITES},
            }
        last = d, s
    return results


def analyse(path):
    # Run the independent endurance gate first. Its checks are separate.
    verdict = json.loads((path / "window/verdict.json").read_text())
    require(verdict["status"] == "Passed", "Check the endurance result first")
    summary = window((path / "ticks").read_text().splitlines(), verdict["start"])
    summary["steps"] = replay((path / "replay/sites").read_text().splitlines(),
                              verdict["start"] + 7200)
    return summary


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    print(json.dumps(analyse(parser.parse_args().directory), indent=2))
