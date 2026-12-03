#!/usr/bin/env python3
"""Sample one Cluster Desk pod via kubelet summary. Does not create workloads."""
import argparse
import csv
import datetime
import json
import subprocess
import sys
import time


def kube(*args):
    return json.loads(subprocess.check_output(["kubectl", "--request-timeout=10s", *args]))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("namespace")
    parser.add_argument("pod")
    parser.add_argument("--seconds", type=int, default=600)
    parser.add_argument("--interval", type=int, default=10)
    args = parser.parse_args()
    if args.seconds < 0 or args.interval < 1:
        parser.error("duration must be nonnegative and interval positive")
    pod = kube("-n", args.namespace, "get", "pod", args.pod, "-o", "json")
    uid = pod["metadata"]["uid"]
    node = pod["spec"]["nodeName"]
    writer = csv.writer(sys.stdout)
    writer.writerow(["utc", "node", "pod_uid", "rss_bytes", "working_set_bytes", "cpu_core_ns", "cpu_sample_utc"])
    start = time.monotonic()
    while True:
        summary = kube("get", "--raw", "/api/v1/nodes/" + node + "/proxy/stats/summary")
        match = next((p for p in summary["pods"] if p["podRef"]["uid"] == uid), None)
        if not match:
            sys.exit("Pod disappeared or kubelet has no statistics for this UID")
        cpu, mem = match["cpu"], match["memory"]
        for obj, key in [(mem, "rssBytes"), (mem, "workingSetBytes"), (cpu, "usageCoreNanoSeconds")]:
            if key not in obj:
                sys.exit("Kubelet did not report " + key)
        now = datetime.datetime.now(datetime.timezone.utc)
        writer.writerow([now.isoformat(), node, uid, mem["rssBytes"], mem["workingSetBytes"],
                         cpu["usageCoreNanoSeconds"], cpu["time"]])
        sys.stdout.flush()
        remaining = start + args.seconds - time.monotonic()
        if remaining <= 0:
            break
        time.sleep(min(args.interval, remaining))


if __name__ == "__main__":
    main()
