"""Opt-in Docker Desktop qualification of the exported rule, webhook and lost silence reply.

Uses synthetic data, localhost listeners, disposable container storage and a dummy kubeconfig.
Allow about eleven minutes for a real five-minute silence and the ten-minute counter window.
"""
import argparse
import json
import os
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request
from contextlib import ExitStack
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def wait_for(check, seconds=30):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        try:
            if check():
                return
        except urllib.error.URLError:
            pass
        time.sleep(1)
    raise RuntimeError(f"Timed out after {seconds}s waiting for the fixture")


def run(binary):
    received = []
    counter = 0
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def call(url, body=None):
        headers = {"Content-Type": "application/json", "X-ClusterDesk-Request": "1"}
        data = None if body is None else json.dumps(body).encode()
        with opener.open(urllib.request.Request(url, data=data, headers=headers), timeout=15) as response:
            raw = response.read()
            return json.loads(raw) if raw else None

    class Fixture(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_GET(self):
            if self.path != "/metrics":
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header("Content-Type", "text/plain; version=0.0.4")
            self.end_headers()
            self.wfile.write(('kube_pod_container_status_restarts_total{namespace="lab",pod="worker",'
                              'uid="fixture-uid"} ' + str(counter) + '\n').encode())

        def do_POST(self):
            data = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            if self.path != "/notify" or data["commonLabels"].get("uid") != "fixture-uid":
                self.send_error(400)
                return
            received.append((time.monotonic(), data["status"]))
            self.send_response(200)
            self.end_headers()

    class LostReply(BaseHTTPRequestHandler):
        posts = 0

        def log_message(self, *args):
            pass

        def do_GET(self):
            if self.path not in ("/api/v2/alerts", "/api/v2/silences"):
                self.send_error(404)
                return
            body = call(manager + self.path)
            self.send_response(200)
            self.end_headers()
            self.wfile.write(json.dumps(body).encode())

        def do_POST(self):
            if self.path != "/api/v2/silences":
                self.send_error(404)
                return
            LostReply.posts += 1
            data = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            call(manager + self.path, data)
            self.send_error(502)

    with ExitStack() as stack:
        root = Path(stack.enter_context(tempfile.TemporaryDirectory()))

        def listen(handler):
            server = stack.enter_context(ThreadingHTTPServer(("127.0.0.1", 0), handler))
            threading.Thread(target=server.serve_forever, daemon=True).start()
            stack.callback(server.shutdown)
            return server.server_port

        def start(image, port, config, *args):
            mounts = []
            for name, destination in config.items():
                mounts.extend(["-v", f"{root / name}:{destination}:ro"])
            cid = subprocess.check_output(["docker", "run", "--rm", "-d", "-p", f"127.0.0.1::{port}",
                                           *mounts, image, *args], text=True).strip()
            stack.callback(subprocess.run, ["docker", "stop", "-t", "3", cid],
                           stdout=subprocess.DEVNULL, check=True)
            host = subprocess.check_output(["docker", "port", cid, str(port)], text=True).strip()
            require(host.startswith("127.0.0.1:"), "Expected a local Docker port")
            return "http://" + host

        port = listen(Fixture)
        (root / "manager.yml").write_text(f"""route:
  receiver: local-test
  group_wait: 1s
  group_interval: 2s
  repeat_interval: 10s
receivers:
  - name: local-test
    webhook_configs:
      - url: 'http://host.docker.internal:{port}/notify'
        send_resolved: true
""")
        manager = start("prom/alertmanager:v0.28.1", 9093, {"manager.yml": "/etc/alertmanager/config.yml"},
                        "--config.file=/etc/alertmanager/config.yml", "--cluster.listen-address=")
        proxy = listen(LostReply)
        (root / "kubeconfig").write_text("""apiVersion: v1
kind: Config
current-context: isolated
contexts: [{name: isolated, context: {cluster: fake, user: fixture}}]
clusters: [{name: fake, cluster: {server: 'http://127.0.0.1:1'}}]
users: [{name: fixture, user: {}}]
""")

        def desk(prometheus=""):
            with socket.socket() as s:
                s.bind(("127.0.0.1", 0))
                address = "127.0.0.1:" + str(s.getsockname()[1])
            env = {k: v for k, v in os.environ.items() if not k.startswith("CLUSTERDESK_")}
            env.update(CLUSTERDESK_ALERTMANAGER_URL=f"http://127.0.0.1:{proxy}",
                       CLUSTERDESK_ALERT_SILENCES="true", CLUSTERDESK_PROMETHEUS_URL=prometheus)
            process = subprocess.Popen([binary, "-mode=local", "-allow-writes", "-listen=" + address,
                                        "-kubeconfig=" + str(root / "kubeconfig")], env=env,
                                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            stack.callback(process.wait, timeout=15)
            stack.callback(process.terminate)
            url = "http://" + address + "/api/v1/operations/alerts/"
            wait_for(lambda: process.poll() is None and call(url + "delivery")["state"] == "available")
            return url

        rule = {"namespace": "lab", "threshold": 3, "minutes": 1}
        draft = call(desk() + "rules/preview", rule)
        (root / "rules.yml").write_text(draft["manifest"].split("spec:\n", 1)[1])
        manager_port = manager.rsplit(":", 1)[1]
        (root / "prom.yml").write_text(f"""global:
  scrape_interval: 2s
  evaluation_interval: 2s
rule_files: [/etc/prometheus/rules.yml]
scrape_configs:
  - job_name: fixture
    static_configs:
      - targets: ['host.docker.internal:{port}']
alerting:
  alertmanagers:
    - static_configs:
        - targets: ['host.docker.internal:{manager_port}']
""")
        prometheus = start("prom/prometheus:v3.5.0", 9090, {"prom.yml": "/etc/prometheus/prometheus.yml",
                                                           "rules.yml": "/etc/prometheus/rules.yml"})
        api = desk(prometheus)
        wait_for(lambda: call(api + "rules/preview", rule)["metricState"] == "available")
        time.sleep(5)
        started = time.monotonic()
        counter = 5
        wait_for(lambda: received, 100)
        require(received[0][1] == "firing" and received[0][0] - started >= 59, "Premature notification")
        alert, = call(api + "delivery")["items"]
        require(alert["receiver"] == "local-test" and alert["canSilence"], "Wrong receiver or permissions")
        print("Exported rule fired and reached the local receiver", flush=True)
        review = call(api + "silences/review", {"fingerprint": alert["fingerprint"],
                                               "minutes": 5, "reason": "maintenance"})
        confirm = {"reviewId": review["reviewId"], "confirm": alert["rule"]}
        receipt = call(api + "silences/apply", confirm)
        require(receipt["state"] == "accepted" and call(api + "silences/apply", confirm) == receipt,
                "Failed to reconcile an accepted write after a lost reply")
        require(LostReply.posts == 1 and len(call(manager + "/api/v2/silences")) == 1, "Repeated silence")
        wait_for(lambda: call(api + "delivery")["items"][0]["silenced"])
        print("One silence after lost reply and retry", flush=True)
        count = len(received)
        wait_for(lambda: not call(api + "delivery")["items"][0]["silenced"], 330)
        wait_for(lambda: len(received) > count)
        when, state = received[count]
        require(state == "firing" and when - received[0][0] >= 299, "Unexpected notification during silence")
        print("Notifications resumed after five minutes", flush=True)
        wait_for(lambda: received[-1][1] == "resolved", 340)
        print("Resolved notification received after the restart window closed", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    run(parser.parse_args().binary.resolve())
