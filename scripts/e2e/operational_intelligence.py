"""Opt-in mixed-worker qualification for a read-only, loopback Cluster Desk instance."""
import argparse
import json
import secrets
import subprocess
import time
import urllib.parse
import urllib.request
from contextlib import contextmanager


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def run(options):
    ns = "desk-ops-" + secrets.token_hex(6)
    kubectl = ["kubectl", "--context", options.context, "--request-timeout=25s"]

    def command(*args, body=None, check=True):
        result = subprocess.run(kubectl + list(args), capture_output=True, text=True,
                                input=json.dumps(body) if body else None, timeout=120)
        if check:
            require(result.returncode == 0, f"kubectl {args[0]} failed for the fixture")
        return result

    def read(*args):
        return json.loads(command("get", *args, "-o", "json").stdout)

    def create(kind, name, spec):
        resource = {"apiVersion": "apps/v1" if kind == "Deployment" else "v1",
                    "kind": kind, "metadata": {"name": name}, "spec": spec}
        return json.loads(command("create", "-n", ns, "-f", "-", "-o", "json", body=resource).stdout)

    base = f"http://127.0.0.1:{options.port}/api/v1"
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    calls = 0

    def request(path, body=None):
        nonlocal calls
        calls += 1
        data = json.dumps(body).encode() if body else None
        req = urllib.request.Request(base + path, data=data, headers={
            "Content-Type": "application/json", "X-ClusterDesk-Request": "1"})
        with opener.open(req, timeout=30) as response:
            return json.load(response)

    @contextmanager
    def fixture():
        server = command("config", "view", "--minify", "-o",
                         "jsonpath={.clusters[0].cluster.server}").stdout
        require(server == options.expect_server, "Unexpected API server")
        require(request("/session")["mode"] == "local", "Use a local console")
        created = json.loads(command("create", "namespace", ns, "-o", "json").stdout)
        uid = created["metadata"]["uid"]
        try:
            yield
        finally:
            existing = read("namespace", ns)
            require(existing["metadata"]["uid"] == uid, "Namespace replaced, cleanup refused")
            command("delete", "namespace", ns, "--timeout=90s")
            print("Fixture namespace removed", flush=True)

    def check_worker(obj):
        labels = obj["metadata"]["labels"]
        if obj["spec"].get("unschedulable") or any("node-role.kubernetes.io/" + role in labels
                                                   for role in ("control-plane", "master")):
            return False
        ready = any(c["type"] == "Ready" and c["status"] == "True" for c in obj["status"]["conditions"])
        return ready and labels.get("kubernetes.io/os") == "linux"

    workers = [node for node in read("nodes")["items"] if check_worker(node)]
    placements = {}
    for arch in ["amd64", "arm64"]:
        worker = next((n for n in workers if n["metadata"]["labels"]["kubernetes.io/arch"] == arch
                       and (arch == "amd64" or "node-role.kubernetes.io/project-runtime" in n["metadata"]["labels"])), None)
        require(worker, "Missing eligible " + arch + " worker")
        labels = worker["metadata"]["labels"]
        sel = {"kubernetes.io/hostname": labels["kubernetes.io/hostname"], "kubernetes.io/arch": arch}
        taints = [t for t in worker["spec"].get("taints", []) if t["effect"] == "NoSchedule"]
        require(all(t.get("value") == "virtualization" and arch == "amd64" for t in taints),
                "Worker needs separate taint review")
        tolerations = [{"key": t["key"], "value": t["value"], "effect": "NoSchedule", "operator": "Equal"}
                       for t in taints]
        placements[arch] = (worker["metadata"]["name"], sel, tolerations)

    def pod_spec(arch):
        _, sel, tolerations = placements[arch]
        return {"nodeSelector": dict(sel), "tolerations": tolerations, "automountServiceAccountToken": False,
                "securityContext": {"runAsNonRoot": True, "runAsUser": 10001, "seccompProfile": {"type": "RuntimeDefault"}},
                "containers": [{"image": "busybox:1.36.1", "name": "http",
                                "command": ["sh", "-ec", f"echo {arch} >/tmp/index.html; exec httpd -f -p 8080 -h /tmp"],
                                "securityContext": {"allowPrivilegeEscalation": False, "capabilities": {"drop": ["ALL"]}},
                                "resources": {"requests": {"cpu": "5m", "memory": "8Mi"},
                                              "limits": {"cpu": "50m", "memory": "32Mi"}},
                                "readinessProbe": {"httpGet": {"port": 8080, "path": "/"}, "periodSeconds": 2}}]}

    def preview(draft):
        return request(f"/namespaces/{ns}/operations/capacity/preview", draft)

    def trace(service):
        query = urllib.parse.urlencode(dict(kind="Service", name=service["metadata"]["name"],
                                            uid=service["metadata"]["uid"]))
        return request(f"/namespaces/{ns}/operations/application-trace?{query}")

    def incidents():
        return request("/operations/incidents?namespace=" + ns)["items"]

    def wait_for(check, label, timeout=60):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            if check():
                return
            time.sleep(2)
        raise RuntimeError(label)

    with fixture():
        # An impossible selector exercises Pending without exhausting worker resources.
        blocked = pod_spec("arm64")
        blocked["nodeSelector"]["fixture.clusterdesk.local/run"] = ns
        create("Deployment", "blocked", {"selector": {"matchLabels": {"app": "blocked"}},
               "template": {"metadata": {"labels": {"app": "blocked"}}, "spec": blocked}})
        for arch, (node, sel, tolerations) in placements.items():
            draft = {"architecture": arch, "replicas": 1, "requests": {"cpu": "5m", "memory": "8Mi"},
                     "selectors": {"kubernetes.io/hostname": sel["kubernetes.io/hostname"]}}
            if tolerations:
                require(preview(draft)["placed"] == 0, "Untolerated taint not detected")
            draft["tolerations"] = tolerations
            plan = preview(draft)
            print(arch, "forecast", plan["outcome"], plan["placed"], flush=True)
            require(any(n["name"] == node and n["placed"] == 1 for n in plan["nodes"]), "Preview mismatch")
            deployment = create("Deployment", arch, {"selector": {"matchLabels": {"app": arch}},
                                "template": {"metadata": {"labels": {"app": arch}}, "spec": pod_spec(arch)}})
            service = create("Service", arch, {"selector": {"app": "absent"},
                             "ports": [{"name": "http", "port": 80, "targetPort": 8080}]})
            command("wait", "-n", ns, "--for=condition=available", "deployment/" + arch, "--timeout=90s")
            pods = read("pods", "-n", ns, "-l", "app=" + arch)["items"]
            require(len(pods) == 1 and pods[0]["spec"]["nodeName"] == node, "Wrong actual worker")
            scale = preview({"target": {"kind": "Deployment", "name": arch, "uid": deployment["metadata"]["uid"]},
                             "replicas": 2})
            require(scale["additional"] == 1, "Existing replica counted twice")
            proxy = f"/api/v1/namespaces/{ns}/services/http:{arch}:http/proxy/"
            started, baseline = time.monotonic(), calls
            require(command("get", "--raw", proxy, check=False).returncode != 0, "Broken route answered")
            uid = service["metadata"]["uid"]
            def observed(state):
                return any(r["affected"]["uid"] == uid and r["state"] == state for r in incidents())
            wait_for(lambda: observed("active"), "Missing Service incident")
            before = trace(service)
            require(any(path["health"] == "failed" and path.get("firstFailure") == "Service/" + uid
                        for path in before["paths"]), "Missing broken route")
            print(arch, "first broken Service identified in", round(time.monotonic() - started, 2),
                  "seconds with", calls - baseline, "Desk requests", flush=True)
            command("patch", "service", arch, "-n", ns, "--type=json", "-p", json.dumps([
                {"op": "test", "path": "/metadata/uid", "value": uid},
                {"op": "replace", "path": "/spec/selector/app", "value": arch}]))
            wait_for(lambda: command("get", "--raw", proxy, check=False).stdout.strip() == arch, "HTTP recovery")
            wait_for(lambda: observed("resolved"), "Missing confirmed recovery")
            after = trace(service)
            require(any(path["health"] == "ready" for path in after["paths"]) and
                    any(n["kind"] == "Pod" and n["health"] == "ready" for n in after["nodes"]),
                    "Trace did not follow the ready pod")
            print(arch, "placement, scale, failed HTTP, trace, recovery and incident resolution passed", flush=True)
        rows = [r for r in incidents() if r["state"] == "active"]
        require(len(rows) == 1 and rows[0]["affected"]["kind"] == "Pod" and
                rows[0]["affected"]["name"].startswith("blocked-"), "Unexpected active incidents after repair")
        require(request("/operations/alerts/delivery")["state"] == "disabled", "Use a stock provider configuration")
        require(preview({"architecture": "arm64", "replicas": 1,
                         "selectors": {"fixture.clusterdesk.local/run": ns},
                         "requests": {"cpu": "5m", "memory": "8Mi"}})["placed"] == 0, "Selector mismatch")
        create("ResourceQuota", "cpu", {"hard": {"requests.cpu": "500m"}})
        wait_for(lambda: read("quota", "cpu", "-n", ns).get("status", {}).get("hard"), "Quota status")
        quota = preview({"replicas": 1, "requests": {"cpu": "550m", "memory": "8Mi"}})
        require(any("quota" in f["code"] for f in quota["findings"]), "Missing quota check")
        print("Pending pod, selector and quota checks passed", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--context", required=True)
    parser.add_argument("--expect-server", required=True)
    parser.add_argument("--port", type=int, required=True)
    run(parser.parse_args())
