"""Opt-in disposable K3s check. Uses Docker only, never the host kubeconfig."""

import argparse
import copy
import json
import secrets
import subprocess
import time
from contextlib import ExitStack
from pathlib import Path


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def docker(*args, body=None, check=True, timeout=120):
    result = subprocess.run(
        ["docker", *args], input=body, capture_output=True, text=True, timeout=timeout
    )
    if check and result.returncode:
        raise RuntimeError(
            "Docker fixture failed at " + args[0] + " " + str(result.returncode)
        )
    return result


def until(label, check, timeout=120):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        if value := check():
            print(label, flush=True)
            return value
        time.sleep(2)
    raise TimeoutError(label)


def run(args, resources):
    image = "rancher/k3s:v1.33.5-k3s1"
    worker_image = "busybox:stable"
    ns = "m5-" + secrets.token_hex(5)
    network = docker("network", "create", ns).stdout.strip()
    resources.callback(docker, "network", "rm", network)
    token = secrets.token_hex(32)

    def node(role, *flags):
        name = ns + "-" + role
        cid = docker(
            "run",
            "--privileged",
            "--network",
            ns,
            "-d",
            "--name",
            name,
            "--hostname",
            name,
            "-e",
            "K3S_TOKEN=" + token,
            image,
            role,
            *flags,
        ).stdout.strip()
        resources.callback(docker, "rm", "-fv", cid)
        return cid

    server = node(
        "server",
        "--disable=metrics-server,traefik,servicelb",
        "--node-taint=node-role.kubernetes.io/control-plane=true:NoSchedule",
    )
    worker = node(
        "agent",
        "--server",
        "https://" + ns + "-server:6443",
        "--node-label=project-runtime=true",
    )
    docker("cp", str(args.binary), server + ":/desk")
    for cid in [server, worker]:
        until(
            "Container runtime available",
            lambda: not docker("exec", cid, "ctr", "version", check=False).returncode,
        )
        with subprocess.Popen(
            ["docker", "save", worker_image], stdout=subprocess.PIPE
        ) as stream:
            subprocess.run(
                ["docker", "exec", "-i", cid, "ctr", "images", "import", "-"],
                stdin=stream.stdout,
                stdout=subprocess.DEVNULL,
                check=True,
            )
            require(stream.wait() == 0, "Image export failed")

    def k(*cmd, obj=None, check=True):
        res = docker(
            "exec",
            "-i",
            server,
            "kubectl",
            "-n",
            ns,
            *cmd,
            body=json.dumps(obj) if obj else None,
            check=check,
        )
        if res.returncode and not check:
            return ""
        return res.stdout

    def read(kind, name):
        return json.loads(k("get", kind, name, "-ojson"))

    until(
        "Dedicated worker ready",
        lambda: (
            " Ready " in k("get", "node", ns + "-agent", "--no-headers", check=False)
        ),
    )
    arch = read("node", ns + "-agent")["status"]["nodeInfo"]["architecture"]
    require(arch == args.arch, "Unexpected worker architecture")
    k("create", "namespace", ns)
    labels = {"app": "fieldnotes"}
    container = {
        "name": "api",
        "image": worker_image,
        "imagePullPolicy": "Never",
        "ports": [{"name": "http", "containerPort": 8080}],
        "envFrom": [{"secretRef": {"name": "db-access"}}],
        "command": [
            "sh",
            "-c",
            'mkdir /www && echo "$MARK" >/www/health && exec httpd -f -p 8080 -h /www',
        ],
        "readinessProbe": {
            "httpGet": {"port": 8080, "path": "/health"},
            "periodSeconds": 1,
            "failureThreshold": 1,
        },
    }
    deploy = {
        "apiVersion": "apps/v1",
        "kind": "Deployment",
        "metadata": {"name": "fieldnotes"},
        "spec": {
            "replicas": 1,
            "selector": {"matchLabels": labels},
            "template": {
                "metadata": {"labels": labels},
                "spec": {
                    "containers": [container],
                    "terminationGracePeriodSeconds": 2,
                    "automountServiceAccountToken": False,
                    "nodeSelector": {
                        "kubernetes.io/arch": arch,
                        "project-runtime": "true",
                    },
                },
            },
        },
    }
    service = {
        "apiVersion": "v1",
        "kind": "Service",
        "metadata": {"name": "notes"},
        "spec": {"selector": labels, "ports": [{"port": 80, "targetPort": "http"}]},
    }
    sibling = copy.deepcopy(deploy)
    sibling["metadata"]["name"] = "worker"
    sibling["spec"]["selector"]["matchLabels"]["app"] = "worker"
    sibling["spec"]["template"]["metadata"]["labels"]["app"] = "worker"
    service["spec"]["type"] = "NodePort"
    for doc in [
        {
            "apiVersion": "v1",
            "kind": "Secret",
            "metadata": {
                "name": "db-access",
                "labels": {"clusterdesk.local/managed": "true"},
            },
            "stringData": {"MARK": "previous-marker"},
        },
        deploy,
        sibling,
        service,
    ]:
        k("create", "-f", "-", obj=doc)

    def ready():
        k("rollout", "status", "deployment/fieldnotes", "--timeout=75s")
        pod = json.loads(k("get", "pods", "-l", "app=fieldnotes", "-ojson"))["items"]
        require(
            any(
                x["spec"]["nodeName"] == ns + "-agent"
                and x["status"].get("containerStatuses", [{}])[0].get("ready")
                for x in pod
            ),
            "Unexpected placement",
        )

    ready()
    k("rollout", "status", "deployment/worker", "--timeout=75s")
    sibling_generation = read("deployment", "worker")["metadata"]["generation"]
    print("Ready on dedicated " + arch + " worker", flush=True)
    svc = read("service", "notes")
    ip = svc["spec"]["clusterIP"]
    probes = [
        {
            "id": "inside",
            "label": "Internal",
            "location": "internal",
            "namespace": ns,
            "service": "notes",
            "serviceUID": svc["metadata"]["uid"],
            "url": "http://" + ip + "/health",
            "address": ip,
            "marker": "updated-marker",
        }
    ]
    docker(
        "exec",
        "-d",
        "-e",
        "CLUSTERDESK_DATABASE=/tmp/fixture.db",
        "-e",
        "CLUSTERDESK_CONFIG_ROLLOUTS=true",
        "-e",
        "CLUSTERDESK_ROUTE_PROBES=" + json.dumps(probes),
        server,
        "/desk",
        "-mode=local",
        "-kubeconfig=/etc/rancher/k3s/k3s.yaml",
        "-allow-writes",
    )
    url = "http://127.0.0.1:8077/api/v1/namespaces/" + ns + "/operations/"

    def api(path, body=None, check=True):
        post = (
            [
                "--header",
                "Content-Type: application/json",
                "--header",
                "X-ClusterDesk-Request: 1",
                "--post-data",
                json.dumps(body),
            ]
            if body
            else []
        )
        result = docker(
            "run",
            "--rm",
            "--network",
            "container:" + server,
            worker_image,
            "wget",
            "-T",
            "25",
            "-O",
            "-",
            *post,
            (url.rsplit("operations/", 1)[0] if path.startswith("management/") else url)
            + path,
            check=False,
        )
        if result.returncode:
            if check:
                status = next(
                    (
                        line.split("HTTP/1.1 ")[-1][:3]
                        for line in result.stderr.splitlines()
                        if "HTTP/1.1 " in line
                    ),
                    "unavailable",
                )
                raise RuntimeError("Desk " + path.split("?")[0] + " status " + status)
            return None
        require(
            "previous-marker" not in result.stdout
            and "updated-marker" not in result.stdout,
            "Secret marker appeared in a response",
        )
        return json.loads(result.stdout)

    uid = read("deployment", "fieldnotes")["metadata"]["uid"]
    query = "?kind=Deployment&name=fieldnotes&uid=" + uid
    timeline = "timeline" + query + "&window=1h"
    until(
        "F11 initial workload and endpoints healthy",
        lambda: (api(timeline, check=False) or {}).get("health") == "healthy",
        45,
    )
    route = "route-diagnosis" + query

    def probe():
        option = api(route)["paths"][0]["checks"][0]
        return api(
            "route-checks", {"selection": option["selection"], "vantage": option["id"]}
        )

    secret = read("secret", "db-access")["metadata"]
    api(
        "management/secrets",
        {
            "action": "update",
            "name": "db-access",
            "uid": secret["uid"],
            "resourceVersion": secret["resourceVersion"],
            "confirmName": "db-access",
            "data": {"MARK": "updated-marker"},
        },
    )
    require(
        any(
            row["summary"] == "Secret changed in Cluster Desk"
            and row["target"]["uid"] == secret["uid"]
            for row in api(timeline)["observations"]
        ),
        "Confirmed edit missing from timeline",
    )
    print("F11 confirmed edit connected to the live Secret", flush=True)
    require(probe()["outcome"] == "marker", "Old consumer was not detected")
    report = api("config-consumers?kind=Secret&name=db-access")
    require(
        len(report["consumers"]) == 2 and report["reference"].get("changedAt"),
        "Expected two consumers of one changed Secret",
    )
    row = next(c for c in report["consumers"] if c["name"] == "fieldnotes")
    require(row["eligible"] and row["uid"] == uid, "Expected eligible consumer")
    request = {
        "requestId": secrets.token_hex(16),
        "reference": report["reference"],
        "targets": [
            {field: row[field] for field in ["name", "uid", "resourceVersion"]}
        ],
    }
    review = api("config-rollouts/review", request)
    submit = {key: review[key] for key in ["requestId", "reviewId", "confirm"]}
    api("config-rollouts/apply", submit)
    ready()
    generation = read("deployment", "fieldnotes")["metadata"]["generation"]
    until(
        "F18 new marker verified via Service", lambda: probe()["status"] == "passed", 40
    )
    require(
        api("config-rollouts/" + request["requestId"])["state"] == "verified",
        "Receipt not verified",
    )
    api("config-rollouts/apply", submit)
    require(
        read("deployment", "fieldnotes")["metadata"]["generation"] == generation,
        "Duplicate restart",
    )
    require(
        read("deployment", "worker")["metadata"]["generation"] == sibling_generation,
        "Unselected worker restarted",
    )
    observed = api("config-consumers?kind=Secret&name=db-access")
    require(
        {v["name"]: v["state"] for v in observed["consumers"]}
        == {"fieldnotes": "updated", "worker": "restart"},
        "Wrong consumer restart states",
    )
    print(
        "F18 replay did not advance generation and the sibling was untouched",
        flush=True,
    )
    nodeport = svc["spec"]["ports"][0]["nodePort"]

    def outside():
        return (
            docker(
                "run",
                "--rm",
                "--network",
                ns,
                worker_image,
                "wget",
                "-T",
                "3",
                "-qO-",
                f"http://{ns}-agent:{nodeport}/edge",
                check=False,
            ).stdout.strip()
            == "edge-updated"
        )

    def edge_marker():
        pods = json.loads(k("get", "pods", "-l", "app=fieldnotes", "-ojson"))["items"]
        active = next(
            x["metadata"]["name"]
            for x in pods
            if "deletionTimestamp" not in x["metadata"]
        )
        k(
            "exec",
            active,
            "--",
            "sh",
            "-c",
            'test "$MARK" = updated-marker && echo edge-updated >/www/edge',
        )

    edge_marker()
    until("F12 off-cluster Docker client reached NodePort", outside, 30)
    for port, state in [("invalid", "failed"), ("http", "ready")]:
        k(
            "patch",
            "service",
            "notes",
            "--type=json",
            "-p",
            json.dumps(
                [{"op": "replace", "path": "/spec/ports/0/targetPort", "value": port}]
            ),
        )
        until(
            "F12 mapping " + state,
            lambda: api(route)["paths"][0]["health"] == state,
            75,
        )
        if state == "failed":
            require(
                not outside(), "Broken route still passed from the independent client"
            )
        if state == "ready":
            until("F12 independent client verified repaired NodePort", outside, 30)
            until(
                "F12 explicit retest passed", lambda: probe()["status"] == "passed", 30
            )
    pod = json.loads(k("get", "pods", "-l", "app=fieldnotes", "-ojson"))["items"]
    active = next(
        x["metadata"]["name"] for x in pod if "deletionTimestamp" not in x["metadata"]
    )
    k("exec", active, "--", "mv", "/www/health", "/www/paused")
    until(
        "F11 readiness failure visible",
        lambda: api(timeline)["health"] == "degraded",
        40,
    )
    k("exec", active, "--", "mv", "/www/paused", "/www/health")
    until(
        "F11 fresh recovery verified", lambda: api(timeline)["health"] == "healthy", 40
    )
    k("delete", "deployment", "fieldnotes", "--wait=true")
    k("create", "-f", "-", obj=deploy)
    require(
        read("deployment", "fieldnotes")["metadata"]["uid"] != uid
        and api(timeline, check=False) is None,
        "Old timeline accepted a replacement",
    )
    print("F11 old identity rejected", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--arch", choices=["amd64", "arm64"], required=True)
    with ExitStack() as resources:
        run(parser.parse_args(), resources)
    print("Removed disposable Docker K3s network and both nodes")
