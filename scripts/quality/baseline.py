"""Capture reviewable G1–G9 evidence without uploading logs or changing a baseline."""
import argparse
import json
import math
import os
from pathlib import Path
import platform
import subprocess
import sys
import tempfile

from history import history
import static

sys.path.insert(0, str(static.ROOT / "scripts/performance"))
from compare_inventory import parse


def run(*cmd, cwd=static.ROOT, **env):
    return subprocess.check_output(cmd, cwd=cwd, text=True, env={**os.environ, **env}).strip()


def coverage(text):
    total = covered = 0
    for row in text.splitlines()[1:]:
        _, size, hits = row.rsplit(" ", 2)
        if int(hits) < 0 or int(size) < 0:
            raise ValueError("negative coverage count")
        total += int(size)
        if int(hits):
            covered += int(size)
    if not total:
        raise ValueError("no instrumented statements")
    return dict(covered=covered, statements=total, percent=round(100 * covered / total, 2))


def test_counts(text):
    """Count top-level test outcomes. Ignore subtests, raw output and packages with no tests."""
    passed = skipped = packages = 0
    for event in map(json.loads, text.splitlines()):
        name = event.get("Test")
        action = event["Action"]
        if not name:
            packages += action == "pass"
        elif "/" not in name:
            passed += action == "pass"
            skipped += action == "skip"
    if not passed or not packages:
        raise ValueError("no completed Go tests")
    return dict(packages=packages, passed=passed, skipped=skipped)


def benchmarks(text, *, samples=3):
    host, cases = parse(text)
    expected = {
        "ManagedWorkloads": ("parallelism=1", "parallelism=2", "parallelism=2/Deployment"),
        "RemoteS3Sync": ("10001", "87600"),
        "SettingsPoll": ("remote-100", "remote-10001", "remote-87600", "activity-10000"),
    }
    names = {f"Benchmark{group}/{key}-2" for group, keys in expected.items() for key in keys}
    if set(cases) != {(name, 3) for name in names} or any(len(rows) != samples for rows in cases.values()):
        raise ValueError(f"expected {samples} 3-iteration samples for each baseline case")
    for (name, _), rows in cases.items():
        if name.startswith("BenchmarkManagedWorkloads/") and any("lists/op" not in row for row in rows):
            raise ValueError("missing request counts")
    return dict(host=host, iterations=3, samples={name: rows for (name, _), rows in cases.items()})


def parse_profile(text):
    expected = {"dashboard", "fallback", "signed", "installed", "hosts-100", "hosts-1000", "hosts-5000"}
    results = {}
    for line in text.splitlines():
        if "desk-profile " in line:
            row = json.loads(line.split("desk-profile ", 1)[1])
            name = row.pop("name")
            if name in results:
                raise ValueError("duplicate browser measurement")
            results[name] = row
    if set(results) != expected:
        raise ValueError("incomplete browser measurements")
    for name, row in results.items():
        table = name.startswith("hosts-")
        for key in (("commits", "heapBytes") if table else ("bytes", "requests")):
            if type(row.get(key)) is not int or row[key] < 1:
                raise ValueError(f"invalid {name} {key}")
        if table and not (row.get("chrome") and 0 <= row["p50"] <= row["p95"] < math.inf):
            raise ValueError(f"invalid {name} timing")
    return results


def measure(tools, base, tmp, output, include_history):
    published = run("git", "rev-parse", "--verify", "--end-of-options", base + "^{commit}")
    web = static.ROOT / "web"
    run("npm", "run", "build", cwd=web)
    run(sys.executable, "-B", "api/generate.py", "--check")
    run(sys.executable, "-B", "sdk/typescript/generate.py", "--check")
    run(sys.executable, "-B", "scripts/check_compatibility.py", "--base", published)
    metrics = parse_profile(run("node", "--test", "--test-reporter=spec",
                                "--test-name-pattern=^performance budget |^table profile ",
                                "tests/browser.test.mjs", cwd=web,
                                DESK_TABLE_PROFILE="1", DESK_QUALITY_PROFILE="1"))
    profiles = {}
    for module in static.MODULES:
        cwd = static.ROOT / module
        profile = output / ((Path(module).name or "root") + ".cover")
        log = run("go", "test", "-json", "-count=1", "-coverprofile=" + str(profile), "./...", cwd=cwd)
        profiles[module] = dict(coverage(profile.read_text()), **test_counts(log))
    bench = benchmarks(run("go", "test", "-p", "1", "-run", "^$", "-bench",
                           "^Benchmark(SettingsPoll|ManagedWorkloads|RemoteS3Sync)$",
                           "-benchtime=3x", "-count=3", "-benchmem", "./internal/app", GOMAXPROCS="2"))
    analysis = static.report(tools, tmp)
    analysis["tools"].update(python=platform.python_version(),
                             npm=run("npm", "-v"), oasdiff=run("oasdiff", "--version"),
                             compiler=run("./node_modules/.bin/tsc", "-v", cwd=web))
    analysis.update(schema=1, G4=metrics,
                    G5=bench, G6=dict(base=published, generated="clean", compatibility="passed"),
                    G7=profiles, G9=history() if include_history else {"pending": "build owner, offline run"})
    return analysis


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--tools", type=Path, required=True)
    cli.add_argument("--base", required=True, help="published Git revision for REST comparison")
    cli.add_argument("--output", type=Path, required=True, help="new private directory under bin/")
    cli.add_argument("--with-history", action="store_true", help="read ten main pushes using gh")
    args = cli.parse_args()
    if not args.output.resolve().is_relative_to(static.ROOT / "bin"):
        cli.error("choose a new directory under bin/")
    args.output.mkdir(parents=True, exist_ok=False, mode=0o700)
    os.environ["CGO_ENABLED"] = "0"
    with tempfile.TemporaryDirectory() as folder:
        report = measure(args.tools.resolve(), args.base, Path(folder), args.output.resolve(), args.with_history)
    for name, value in (("detail", report), ("summary", static.compact(report))):
        (args.output / (name + ".json")).write_text(json.dumps(value, indent=2, sort_keys=True, allow_nan=False) + "\n")
