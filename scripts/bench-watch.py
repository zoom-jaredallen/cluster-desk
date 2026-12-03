#!/usr/bin/env python3
"""Measure a forwarded Cluster Desk deployment under namespace-scoped reads and SSE."""
import argparse
import http.client
import json
import math
import statistics
import subprocess
import threading
import time
import urllib.parse


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("namespace")
    parser.add_argument("account", help="existing benchmark ServiceAccount in the namespace")
    parser.add_argument("port", type=int, help="local kubectl port-forward to the HTTP service")
    parser.add_argument("--seconds", type=int, default=600)
    parser.add_argument("--sessions", type=int, choices=range(1, 6), default=1)
    args = parser.parse_args()
    if args.seconds < 10 or args.seconds > 1800:
        parser.error("duration must be 10 through 1800 seconds")
    token = subprocess.check_output(["kubectl", "-n", args.namespace, "create", "token", args.account,
                                     "--duration=35m"], text=True).strip()
    headers = {"Authorization": "Bearer " + token}
    scope = "?" + urllib.parse.urlencode({"namespace": args.namespace})
    deadline = time.monotonic() + args.seconds
    failures = []
    streams = []
    latencies = []

    def watch():
        while time.monotonic() < deadline:
            conn = http.client.HTTPConnection("127.0.0.1", args.port, timeout=40)
            try:
                conn.request("GET", "/api/v1/events" + scope, headers=headers)
                with conn.getresponse() as response:
                    if response.status != 200:
                        raise RuntimeError(f"watch HTTP {response.status}")
                    streams.append(time.monotonic())
                    for line in response:
                        if time.monotonic() >= deadline:
                            break
            except Exception as exc:
                failures.append(str(exc))
                return
            finally:
                conn.close()
            time.sleep(1)

    workers = [threading.Thread(target=watch, daemon=True) for _ in range(args.sessions)]
    for worker in workers:
        worker.start()
    counts = {}
    while time.monotonic() < deadline and not failures:
        for _ in workers:
            conn = http.client.HTTPConnection("127.0.0.1", args.port, timeout=20)
            try:
                start = time.monotonic()
                conn.request("GET", "/api/v1/inventory" + scope, headers=headers)
                with conn.getresponse() as response:
                    if response.status != 200:
                        raise RuntimeError(f"inventory HTTP {response.status}")
                    data = json.load(response)
                latencies.append((time.monotonic() - start) * 1000)
                counts = {k: len(data[k]) for k in ("nodes", "vms", "disks")}
                counts["boundClaims"] = sum(row["claims"] for row in data.get("boundStorage", []))
                counts["warnings"] = data["warnings"]
            finally:
                conn.close()
        time.sleep(max(0, min(10, deadline - time.monotonic())))
    if failures or len(streams) < len(workers):
        raise SystemExit(f"watch coverage incomplete: {failures}")
    warm = sorted(latencies[1:] or latencies)
    print(json.dumps(dict(seconds=args.seconds, sessions=args.sessions, streams=len(streams),
                          samples=len(latencies), p50ms=round(statistics.median(warm), 1),
                          p95ms=round(warm[math.ceil(len(warm)*0.95)-1], 1), **counts)))


if __name__ == "__main__":
    main()
