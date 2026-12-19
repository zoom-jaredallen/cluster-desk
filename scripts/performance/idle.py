"""Measure ten idle minutes of a local read-only host with no cluster.

Run on macOS with kubectl and ps installed. RSS here is for the host process,
excluding the kubectl proxy, and differs from a container working set.
"""
import argparse
import json
import os
from pathlib import Path
import socket
import statistics
import subprocess
import tempfile
import time


def sample(proc):
    if proc.poll() is not None:
        raise RuntimeError("Host exited during idle observation")
    raw = subprocess.check_output(["ps", "-p", str(proc.pid), "-o", "time=,rss="], text=True)
    duration, kib = raw.split()
    seconds = 0
    for part in duration.split(":"):
        seconds = seconds * 60 + float(part)
    return seconds, int(kib) / 1024


def observe(binary):
    with tempfile.TemporaryDirectory() as folder, socket.socket() as upstream:
        # Reserve the address without accepting connections. Never inherit an
        # operator's cluster context, proxy, extensions or desk database.
        upstream.bind(("127.0.0.1", 0))
        server = "http://127.0.0.1:" + str(upstream.getsockname()[1])
        config = Path(folder) / "fixture"
        config.write_text(json.dumps({
            "apiVersion": "v1", "kind": "Config", "current-context": "fake",
            "clusters": [{"name": "fake", "cluster": {"server": server}}],
            "contexts": [{"name": "fake", "context": {"cluster": "fake", "user": "fake"}}],
            "users": [{"name": "fake", "user": {}}],
        }))
        env = dict(PATH=os.environ["PATH"], HOME=folder, KUBECONFIG=str(config),
                   CLUSTERDESK_PREVIEW="off", CLUSTERDESK_DATABASE=folder + "/desk.db",
                   GOMAXPROCS="2")
        command = [str(binary.resolve()), "-mode=local", "-listen=127.0.0.1:0",
                   "-kubeconfig=" + str(config)]
        with subprocess.Popen(command, env=env, cwd=folder) as proc:
            try:
                time.sleep(15)
                start = time.monotonic()
                baseline, initial = sample(proc)
                memory = [initial]
                for i in range(1, 61):
                    time.sleep(max(0, start + 10 * i - time.monotonic()))
                    cpu, rss = sample(proc)
                    memory.append(rss)
                    elapsed = time.monotonic() - start
                    if i % 6 == 0:
                        print(f"{elapsed:.1f}s mean={(cpu - baseline) * 1000 / elapsed:.3f} mCPU, "
                              f"median={statistics.median(memory):.2f} MiB, "
                              f"max={max(memory):.2f} MiB, last={rss:.2f} MiB", flush=True)
            finally:
                proc.terminate()
                proc.wait(timeout=30)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path, help="local Cluster Desk executable")
    observe(parser.parse_args().binary)
