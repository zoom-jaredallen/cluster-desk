"""Report repeated G4/G5 comparisons using one browser harness and clean local worktrees."""
import argparse
import json
import os
from pathlib import Path
import shutil
from statistics import median
import tempfile

from baseline import benchmarks, parse_profile, run
from static import ROOT


def needs_review(name, old, new):
    if name == "dashboard bytes":
        return new >= 150_000 or new - old >= 1_000
    if name.endswith(" p95"):
        return new * 10 > old * 11
    if name == "RemoteS3Sync/87600 B/op":
        return new > 300_000_000 or new * 100 > old * 105
    if name.endswith((" B/op", " allocs/op")):
        return new * 100 > old * 105
    return False


def compare(before, after):
    if len(before) < 5 or len(before) != len(after):
        raise ValueError("expected at least five complete pairs")
    first = before[0]
    for row in before + after:
        if (row["chrome"] != first["chrome"] or row["host"] != first["host"]
                or row["values"].keys() != first["values"].keys()):
            raise ValueError("host, browser or case mismatch")
    medians, review = {}, []
    for name in sorted(first["values"]):
        old, new = medians[name] = [median(row["values"][name] for row in rows)
                                    for rows in (before, after)]
        changed_reads = name.endswith((" lists/op", " requests")) and any(
            row["values"][name] != old for row in after)
        warm_poll = name.startswith("SettingsPoll/remote-") and name.endswith(" allocs/op")
        poll_spike = warm_poll and any(row["values"][name] > 18 for row in after)
        if changed_reads or poll_spike or needs_review(name, old, new):
            review.append(name)
    return dict(medians=medians, review=review)


def revision_of(root):
    if run("git", "status", "--porcelain", cwd=root):
        raise ValueError(f"expected clean worktree at {root}")
    return run("git", "rev-parse", "HEAD", cwd=root)


def prepare(root, work):
    run("npm", "ci", cwd=root / "web")
    run("npm", "run", "build", cwd=root / "web")
    work.mkdir()
    # Use identical test code even when the earlier revision predates the counters.
    tests = ROOT / "web/tests"
    shutil.copytree(tests / "fixtures", work / "tests/fixtures")
    shutil.copyfile(tests / "browser.test.mjs", work / "tests/browser.test.mjs")
    (work / "tests/offline").mkdir()
    shutil.copy(tests / "offline/performance.suite.mjs", work / "tests/offline")
    (work / "dist").symlink_to(root / "web/dist")
    (work / "node_modules").symlink_to(ROOT / "web/node_modules")
    run("go", "test", "-c", "-o", str(work / "app.test"), "./internal/app", cwd=root)


def measure(root, work):
    web = parse_profile(run("node", "--test", "--test-reporter=spec",
                            "--test-name-pattern=^performance budget |^table profile ", "tests/browser.test.mjs",
                            cwd=work, DESK_TABLE_PROFILE="1", DESK_QUALITY_PROFILE="1"))
    go = benchmarks(run(str(work / "app.test"), "-test.run=^$", "-test.benchmem",
                        "-test.bench=^Benchmark(SettingsPoll|ManagedWorkloads|RemoteS3Sync)$",
                        "-test.benchtime=3x", cwd=root / "internal/app"), samples=1)
    chrome, = {row["chrome"] for row in web.values() if "chrome" in row}
    values = {f"{case} {metric}": value for case, row in web.items()
              for metric, value in row.items() if metric != "chrome"}
    for name, (row,) in go["samples"].items():
        case = name.removeprefix("Benchmark").removesuffix("-2")
        values.update({f"{case} {key}": value for key, value in row.items()})
    return dict(host=go["host"], chrome=chrome, values=values)


def collect(roots, count, tmp):
    works = [tmp / str(i) for i in range(len(roots))]
    commits = [revision_of(root) for root in roots]
    if len(set(commits)) != len(commits):
        raise ValueError("use distinct revisions")
    for root, work in zip(roots, works):
        prepare(root, work)
    samples = {commit: [] for commit in commits}
    for i in range(count):
        # Rotate who runs first to spread warmup and drift across revisions.
        for offset in range(len(roots)):
            j = (i + offset) % len(roots)
            samples[commits[j]].append(measure(roots[j], works[j]))
    if commits != [revision_of(root) for root in roots]:
        raise ValueError("a checkout changed during the comparison")
    comparisons = {key: compare(samples[key], samples[commits[0]]) for key in commits[1:]}
    return dict(candidate=commits[0], go=run("go", "version"), node=run("node", "-v"),
                comparisons=comparisons, samples=samples)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("controls", type=Path, nargs="+", help="trusted local comparison checkouts")
    cli.add_argument("--count", type=int, default=6)
    args = cli.parse_args()
    if args.count < 5:
        cli.error("use at least five rounds")
    os.environ.update(CGO_ENABLED="0", GOMAXPROCS="2")
    with tempfile.TemporaryDirectory() as folder:
        report = collect([ROOT, *(p.resolve() for p in args.controls)], args.count, Path(folder))
    print(json.dumps(report, indent=2))
