#!/usr/bin/env python3
"""Read-only single-node soak. Run on the K3s node in a dedicated test namespace."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
import http.client
import ipaddress
import json
import subprocess
import time


def kube(*args):
    return subprocess.check_output(
        ["kubectl", "--request-timeout=15s", *args], text=True, timeout=20
    ).strip()


def current(ns, name):
    pod = json.loads(kube("-n", ns, "get", "pod", name, "-o", "json"))
    status = pod["status"]["containerStatuses"][0]
    if not status["ready"] or status["restartCount"]:
        raise RuntimeError("Test container restarted or is not ready")
    return (pod["metadata"]["uid"], pod["spec"]["nodeName"],
            str(ipaddress.ip_address(pod["status"]["podIP"])), status["imageID"])


def sample(node, uid):
    stats = json.loads(kube("get", "--raw", f"/api/v1/nodes/{node}/proxy/stats/summary"))
    pod = next(p for p in stats["pods"] if p["podRef"]["uid"] == uid)
    return dict(cpu_ns=pod["cpu"]["usageCoreNanoSeconds"], cpu_at=pod["cpu"]["time"],
                rss=pod["memory"]["rssBytes"], working_set=pod["memory"]["workingSetBytes"])


def read(host, namespace, token):
    # Never log request headers or inventory data. Do not follow redirects.
    conn = http.client.HTTPConnection(host, 8080, timeout=10)
    try:
        start = time.monotonic()
        conn.request("GET", "/api/v1/inventory?namespace=" + namespace,
                     headers={"Authorization": "Bearer " + token})
        response = conn.getresponse()
        if response.status != 200:
            raise RuntimeError("inventory HTTP " + str(response.status))
        data = json.load(response)
        return dict(ms=round((time.monotonic() - start) * 1000, 2),
                    warnings=len(data["warnings"]),
                    objects=sum(len(data[k]) for k in ("vms", "disks", "nodes")))
    finally:
        conn.close()


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("namespace")
    cli.add_argument("pod")
    cli.add_argument("uid")
    cli.add_argument("image")
    cli.add_argument("--phase-seconds", type=int, default=600)
    cli.add_argument("--soak-seconds", type=int, default=86400)
    args = cli.parse_args()
    ns = args.namespace
    initial = current(ns, args.pod)
    uid, node, host, image = initial
    if uid != args.uid or image != args.image:
        raise SystemExit("Unexpected pod UID or image")
    print(json.dumps(dict(start=datetime.now(timezone.utc).isoformat(), image=image)), flush=True)
    issued = -float("inf")
    failures = 0
    with ThreadPoolExecutor(max_workers=5) as pool:
        for phase in ("idle", "shared", "distinct", "soak"):
            seconds = args.soak_seconds if phase == "soak" else args.phase_seconds
            interval = 60 if phase == "soak" else 15
            start = time.monotonic()
            while True:
                tick = time.monotonic()
                elapsed = tick - start
                row = dict(at=datetime.now(timezone.utc).isoformat(),
                           phase=phase, elapsed=round(elapsed, 2))
                try:
                    if current(ns, args.pod) != initial:
                        raise SystemExit("Pod identity or placement changed")
                    row.update(sample(node, uid))
                    if phase != "idle" and elapsed < seconds:
                        if tick - issued >= 1500:
                            tokens = [kube("-n", ns, "create", "token", f"reader-{i}",
                                           "--duration=35m") for i in range(1, 6)]
                            issued = tick
                        users = [tokens[0]] * 5 if phase == "shared" else tokens
                        row["reads"] = list(pool.map(lambda t: read(host, ns, t), users))
                except Exception as exc:
                    failures += 1
                    row["error"] = type(exc).__name__
                print(json.dumps(row), flush=True)
                if elapsed >= seconds:
                    break
                time.sleep(max(0, min(interval, seconds - elapsed) - (time.monotonic() - tick)))
    print(json.dumps(dict(complete=True, failures=failures)), flush=True)
    if failures:
        raise SystemExit(1)


if __name__ == "__main__":
    main()
