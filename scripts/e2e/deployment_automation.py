"""Opt-in test for a loopback Cluster Desk connected to one disposable test namespace."""
import argparse
import json
import secrets
import subprocess
import time
import urllib.error
import urllib.request


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def run(args):
    ns = "desk-scaling-" + secrets.token_hex(6)
    base = f"http://127.0.0.1:{args.port}/api/v1"
    client = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def command(*params, obj=None):
        result = subprocess.run(["kubectl", "--context", args.context, "--request-timeout=45s", *params],
                                capture_output=True, text=True, timeout=110,
                                input=json.dumps(obj) if obj else None)
        require(result.returncode == 0, f"kubectl {params[0]} failed for the fixture")
        return result.stdout

    def get(*params):
        return json.loads(command("get", *params, "-o", "json"))

    def api(path, obj=None):
        req = urllib.request.Request(base + path,
            data=json.dumps(obj).encode() if obj else None,
            headers={"Content-Type": "application/json", "X-ClusterDesk-Request": "1"})
        try:
            with client.open(req, timeout=45) as resp:
                return json.load(resp)
        except urllib.error.HTTPError as error:
            message = json.load(error).get("error", "request rejected")
            raise RuntimeError(f"Fixture request {error.code} {message}") from None

    def wait(test, seconds, label):
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            if test():
                return
            time.sleep(6)
        raise RuntimeError(label + " timed out")

    def scope(path, obj=None):
        return api(f"/namespaces/{ns}/" + path, obj)

    def policy(arch, action):
        view = scope("autoscalers?deployment=" + arch)
        require(view["target"]["uid"] == identities[arch], "Console Deployment UID mismatch")
        require(action in view["actions"], f"{arch} {action} unavailable, metrics {view['metricsState']}")
        draft = {"target": view["target"], "action": action}
        if action != "create":
            draft["policy"] = view["policies"][0]["identity"]
        if action != "remove":
            draft.update(minReplicas=1, maxReplicas=2, targetCPU=70)
        review = scope("autoscalers/review", draft)
        draft["reviewToken"] = review["reviewToken"]
        scope("autoscalers/apply", draft)
        print(arch, action, "accepted")

    def publish(arch):
        path = "workload-publishing/" + arch + "?uid=" + identities[arch]
        network = scope(path)
        require(not network["services"] and network["ports"][0]["port"] == 8080, "Unexpected Service state")
        draft = {"name": arch, "target": network["target"], "ports": network["ports"],
                 "type": "ClusterIP", "affinity": "None"}
        review = scope("load-balancers", draft)
        draft.update(token=review["token"], expires=review["expires"], confirmName=arch)
        scope("load-balancers", draft)
        def routed():
            rows = scope(path)["services"]
            return len(rows) == 1 and rows[0]["ready"] > 0 and rows[0]["managed"]
        wait(routed, 65, "Service readiness")
        reply = command("get", "--raw", f"/api/v1/namespaces/{ns}/services/http:{arch}:http/proxy/")
        require(reply.strip() == arch, "Unexpected Service response")
        print(arch, "ClusterIP served expected response")

    def check_nodes():
        result = {}
        for node in get("nodes")["items"]:
            labels = node["metadata"]["labels"]
            arch = labels["kubernetes.io/arch"]
            if "node-role.kubernetes.io/control-plane" in labels or "node-role.kubernetes.io/master" in labels:
                continue
            if arch == "arm64" and "node-role.kubernetes.io/project-runtime" not in labels:
                continue
            if arch in args.arch and not node["spec"].get("unschedulable") and any(
                c["type"] == "Ready" and c["status"] == "True" for c in node["status"]["conditions"]):
                result.setdefault(arch, node["metadata"]["name"])
        require(set(result) == set(args.arch), "Required worker unavailable")
        return result

    require(command("config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}") ==
            args.expect_server, "Unexpected Kubernetes server")
    session = api("/session")
    require(session["mode"] == "local" and session["writable"], "Use a write-enabled local console")
    workers = check_nodes()
    identities = {}
    fixture = json.loads(command("create", "namespace", ns, "-o", "json"))
    print("Created test namespace", ns)
    try:
        for arch, worker in workers.items():
            labels = {"app": arch}
            pod = {"automountServiceAccountToken": False, "terminationGracePeriodSeconds": 2,
                   "nodeSelector": {"kubernetes.io/arch": arch, "kubernetes.io/hostname": worker},
                   "securityContext": {"runAsNonRoot": True, "runAsUser": 10001,
                                       "seccompProfile": {"type": "RuntimeDefault"}},
                   "containers": [{"image": "busybox:1.36.1", "name": "web",
                                   "ports": [{"name": "http", "containerPort": 8080}],
                                   "command": ["sh", "-c", f"echo {arch} >/tmp/index.html; exec httpd -f -p 8080 -h /tmp"],
                                   "securityContext": {"allowPrivilegeEscalation": False,
                                                       "capabilities": {"drop": ["ALL"]}},
                                   "resources": {"requests": {"cpu": "20m", "memory": "8Mi"},
                                                 "limits": {"cpu": "60m", "memory": "32Mi"}}}]}
            if arch == "amd64":
                pod["tolerations"] = [{"key": "j4red4llen.com/workload", "operator": "Equal",
                                       "value": "virtualization", "effect": "NoSchedule"}]
            obj = {"apiVersion": "apps/v1", "kind": "Deployment", "metadata": {"name": arch},
                   "spec": {"replicas": 1, "selector": {"matchLabels": labels},
                            "template": {"metadata": {"labels": labels}, "spec": pod}}}
            made = json.loads(command("create", "-n", ns, "-f", "-", "-o", "json", obj=obj))
            identities[arch] = made["metadata"]["uid"]

        def placed(arch, count):
            pods = get("pods", "-n", ns, "-l", "app="+arch)["items"]
            require(all(p["spec"].get("nodeName", workers[arch]) == workers[arch] for p in pods),
                    "Unexpected Pod placement")
            return len(pods) == count and all(any(c["type"] == "Ready" and c["status"] == "True"
                for c in p.get("status", {}).get("conditions", [])) for p in pods)

        for arch in workers:
            wait(lambda: placed(arch, 1), 120, "worker placement")
            print(arch, "verified worker placement")
            publish(arch)
            wait(lambda: scope("autoscalers?deployment="+arch)["metricsState"] == "available",
                 160, "Pod metrics")
            policy(arch, "create")
        loads = []
        for arch in workers:
            pod = get("pods", "-n", ns, "-l", "app="+arch)["items"][0]["metadata"]["name"]
            loads.append(subprocess.Popen(["kubectl", "--context", args.context, "exec", "-n", ns, pod,
                "--", "sh", "-c", "timeout 90 sh -c 'while :; do :; done' || true"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        for arch in workers:
            wait(lambda: placed(arch, 2), 165, "scale up")
            print(arch, "2 ready")
        for load in loads:
            load.wait(timeout=105)
        for arch in workers:
            wait(lambda: placed(arch, 1), 510, "scale down")
            row = scope("autoscalers?deployment="+arch)["policies"][0]
            print(arch, "1 ready, scaling events", len(row["events"]))
            require(row["desiredReplicas"] == 1 and row["events"], "Missing scale-down evidence")
            policy(arch, "remove")
            wait(lambda: not scope("autoscalers?deployment="+arch)["policies"], 90, "policy removal")
            dep = get("deployment", arch, "-n", ns)
            require(dep["metadata"]["uid"] == identities[arch] and dep["spec"]["replicas"] == 1 and
                    placed(arch, 1), "Deployment changed after policy removal")
            print(arch, "Deployment survived removal")
    finally:
        require(get("namespace", ns)["metadata"]["uid"] == fixture["metadata"]["uid"], "Namespace replaced")
        command("delete", "namespace", ns, "--timeout=90s")
        print("Fixture removed")


if __name__ == "__main__":
    cli = argparse.ArgumentParser()
    cli.add_argument("--context", required=True)
    cli.add_argument("--expect-server", required=True)
    cli.add_argument("--port", type=int, required=True)
    cli.add_argument("--arch", nargs="+", default=["arm64", "amd64"], choices=["arm64", "amd64"])
    run(cli.parse_args())
