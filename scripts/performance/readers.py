"""Run prebuilt inventory test binaries on Linux; no cluster access required."""
import argparse
import os
from pathlib import Path
from statistics import median
import subprocess


def measure(binary, case):
    args = [
        str(binary.resolve()), "-test.run=^$",
        f"-test.bench=^BenchmarkInventoryReaders$/^{case}$",
        "-test.benchtime=100x", "-test.benchmem",
    ]
    with subprocess.Popen(args, stdout=subprocess.PIPE, text=True) as child:
        output = child.stdout.read()
        _, status, usage = os.wait4(child.pid, 0)
        child.returncode = os.waitstatus_to_exitcode(status)
        if child.returncode:
            raise RuntimeError(output)
    row = next(line.split() for line in output.splitlines()
               if line.startswith("BenchmarkInventoryReaders/"))
    metrics = dict(zip(row[3::2], map(float, row[2::2])))
    return {
        "cpu_ms": (usage.ru_utime + usage.ru_stime) * 1000 / int(row[1]),
        "peak_mib": usage.ru_maxrss / 1024,
        "elapsed_ms": metrics["ns/op"] / 1e6,
        "lists": metrics["lists/op"],
        "bytes": metrics["B/op"],
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("before", type=Path)
    parser.add_argument("after", type=Path)
    args = parser.parse_args()
    if os.uname().sysname != "Linux":
        parser.error("Linux required for ru_maxrss in KiB")
    for case in ("solo", "shared", "distinct"):
        trials = {"before": [], "after": []}
        for i in range(3):
            for name in (reversed(trials) if i == 1 else trials):
                trials[name].append(measure(getattr(args, name), case))
        for name, rows in trials.items():
            print(case, name, {k: round(median(r[k] for r in rows), 3) for k in rows[0]})


if __name__ == "__main__":
    main()
