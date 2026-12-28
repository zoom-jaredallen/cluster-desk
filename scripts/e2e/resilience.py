"""Opt-in disposable multi-worker K3s acceptance. Never uses the host kubeconfig."""

import argparse
import json
import os
import secrets
import subprocess
import time
from contextlib import ExitStack
from pathlib import Path
from urllib.parse import urlencode

from application_intelligence import docker, require, until

K3S = "rancher/k3s:v1.33.5-k3s1"
BUSY = "busybox:1.37.0"
CURL = "docker.io/curlimages/curl@sha256:7e4453d5b75226300a567e6b7b865d8c0da503d1550bbf5cd57849d69c8d9d4c"


class Lab:
    def __init__(self, stack, args, storage=False):
        self.stack = stack
        self.args = args
        self.ns = "m6-" + secrets.token_hex(5)
        self.token = secrets.token_hex(32)
        network = docker("network", "create", self.ns).stdout.strip()
        stack.callback(docker, "network", "rm", network)
        self.server = self.start(
            "server",
            "server",
            "--disable=metrics-server,traefik,servicelb"
            + ("" if storage else ",coredns,local-storage"),
            "--node-taint=node-role.kubernetes.io/control-plane=true:NoSchedule",
        )
        docker("cp", str(args.binary.resolve()), self.server + ":/desk")
        until("Isolated server ready", lambda: self.k("get", "nodes", check=False))
        self.k("create", "namespace", self.ns)

    def start(self, suffix, *cmd):
        name = self.ns + "-" + suffix
        ident = docker(
            "run",
            "--privileged",
            "--network",
            self.ns,
            "-d",
            "--name",
            name,
            "--hostname",
            name,
            "-e",
            "K3S_TOKEN=" + self.token,
            K3S,
            *cmd,
        ).stdout.strip()
        self.stack.callback(docker, "rm", "-fv", ident)
        return name

    def worker(self, suffix):
        name = self.start(
            suffix,
            "agent",
            "--server",
            "https://" + self.ns + "-server:6443",
            "--node-label=project-runtime=true",
        )
        until(
            "Worker runtime ready",
            lambda: not docker("exec", name, "ctr", "version", check=False).returncode,
        )
        self.load(name, BUSY)
        until(
            "Worker Ready",
            lambda: (
                " Ready " in self.k("get", "node", name, "--no-headers", check=False)
            ),
        )
        require(
            self.read("node", name)["status"]["nodeInfo"]["architecture"]
            == self.args.arch,
            "Worker architecture mismatch",
        )
        return name

    @staticmethod
    def load(name, image):
        with subprocess.Popen(
            ["docker", "save", image], stdout=subprocess.PIPE
        ) as data:
            subprocess.run(
                ["docker", "exec", "-i", name, "ctr", "images", "import", "-"],
                stdin=data.stdout,
                stdout=subprocess.DEVNULL,
                check=True,
            )
            require(data.wait() == 0, "Image export failed")

    def k(self, *cmd, obj=None, check=True, namespace=None):
        res = docker(
            "exec",
            "-i",
            self.server,
            "kubectl",
            "-n",
            namespace or self.ns,
            *cmd,
            body=json.dumps(obj) if obj else None,
            check=check,
        )
        return "" if res.returncode else res.stdout

    def read(self, kind, name):
        return json.loads(self.k("get", kind, name, "-ojson"))

    def console(self):
        docker(
            "exec",
            "-d",
            "-e",
            "CLUSTERDESK_DATABASE=/tmp/fixture.db",
            "-e",
            "CLUSTERDESK_NODE_MAINTENANCE=true",
            "-e",
            "CLUSTERDESK_EVACUATIONS=true",
            "-e",
            "CLUSTERDESK_WORKLOAD_PROTECTION=true",
            "-e",
            "CLUSTERDESK_RESOURCE_ADVICE=true",
            self.server,
            "/desk",
            "-mode=local",
            "-kubeconfig=/etc/rancher/k3s/k3s.yaml",
            "-allow-writes",
        )
        until("Local console ready", lambda: self.api("session", check=False), 45)

    def api(self, path, body=None, check=True):
        post = (
            [
                "-H",
                "Content-Type: application/json",
                "-H",
                "X-ClusterDesk-Request: 1",
                "--data-binary",
                "@-",
            ]
            if body
            else []
        )
        result = docker(
            "run",
            "-i",
            "--rm",
            "--network",
            "container:" + self.server,
            CURL,
            "--silent",
            "--max-time",
            "30",
            "-w",
            "\n%{http_code}",
            *post,
            "http://127.0.0.1:8077/api/v1/" + path,
            body=json.dumps(body) if body else None,
            check=False,
        )
        content, _, status = result.stdout.rpartition("\n")
        if result.returncode or not status.startswith("2"):
            if check:
                detail = (
                    json.loads(content).get("message", "")
                    if content.startswith("{")
                    else ""
                )
                raise RuntimeError(
                    "Desk "
                    + path.split("?")[0]
                    + " status "
                    + status
                    + " "
                    + detail[:180]
                )
            return None
        return json.loads(content)


def confirm_admission(lab, worker):
    """Feed a synthetic seven-day window to the production patch builder."""

    def placement():
        pods = json.loads(lab.k("get", "pods", "-l", "app=fieldnotes", "-ojson"))[
            "items"
        ]
        return len(pods) == 2 and all(
            p["spec"].get("nodeName") == worker
            and not p["metadata"].get("deletionTimestamp")
            and p["status"].get("containerStatuses", [{}])[0].get("ready")
            for p in pods
        )

    until("F19-C initial worker placement", placement, 35)
    initial = lab.read("deployment", "fieldnotes")
    for rollback in (False, True):
        before = lab.read("deployment", "fieldnotes")
        require(
            before["metadata"]["uid"] == initial["metadata"]["uid"],
            "Deployment identity changed",
        )

        def build(admitted=None):
            result = subprocess.run(
                [
                    str(lab.args.admission_test.resolve()),
                    "-test.run=^TestAdviceAdmissionFixture$",
                ],
                input=json.dumps(
                    dict(before=before, admitted=admitted, rollback=rollback)
                ),
                env=dict(os.environ, M6_ADMISSION_FIXTURE="stdin"),
                capture_output=True,
                text=True,
                check=True,
            )
            return next(
                x.removeprefix("fixture-patch ")
                for x in result.stdout.splitlines()
                if x.startswith("fixture-patch ")
            )

        patch = build()
        for mode in ("server", "none"):
            observed = json.loads(
                lab.k(
                    "patch",
                    "deployment",
                    "fieldnotes",
                    "--type=strategic",
                    "--field-manager=cluster-desk",
                    "--dry-run=" + mode,
                    "-p",
                    patch,
                    "-ojson",
                )
            )
            require(build(observed) == patch, "Admission mismatch")
        lab.k("rollout", "status", "deployment/fieldnotes", "--timeout=90s")
        until(
            "F19-C verified placement after "
            + ("rollback" if rollback else "request change"),
            placement,
            35,
        )
    require(
        initial["spec"] == lab.read("deployment", "fieldnotes")["spec"],
        "Original Deployment spec not restored",
    )


def check_node_policy(lab, node):
    # Match only our private control-plane client. The original example scopes
    # validation to a managed console service account.
    username = lab.k("auth", "whoami", "-ojsonpath={.status.userInfo.username}")
    require(username == "system:admin", "Unknown disposable API identity")
    policy = (
        Path(__file__).resolve().parents[2] / "examples/managed/evacuation-policy.yaml"
    )
    document = policy.read_text().replace(
        "system:serviceaccount:cluster-desk:cluster-desk", username
    )
    docker("exec", "-i", lab.server, "kubectl", "create", "-f", "-", body=document)
    marker = "clusterdesk.local/evacuation-run"

    def probe(annotations):
        patch = {
            "metadata": {"annotations": annotations},
            "spec": {"unschedulable": True},
        }
        return docker(
            "exec",
            lab.server,
            "kubectl",
            "patch",
            "node",
            node,
            "--dry-run=server",
            "--type=merge",
            "-p",
            json.dumps(patch),
            check=False,
        )

    until(
        "F14-A node policy active",
        lambda: "its evacuation marker" in probe({marker: "invalid"}).stderr,
        25,
    )
    require(probe({marker: "a" * 32}).returncode == 0, "Reviewed marker refused")
    require(
        "its evacuation marker" in probe({marker: "a" * 32, "unrelated": "no"}).stderr,
        "Unrelated annotation accepted",
    )


def evacuate(lab):
    source = lab.worker("source")
    labels = {"app": "fieldnotes"}
    spec = {
        "nodeSelector": {
            "project-runtime": "true",
            "kubernetes.io/arch": lab.args.arch,
        },
        "automountServiceAccountToken": False,
        "terminationGracePeriodSeconds": 1,
        "containers": [
            {
                "name": "web",
                "image": BUSY,
                "imagePullPolicy": "Never",
                "command": [
                    "sh",
                    "-ec",
                    "mkdir /www; echo fieldnotes-v18 >/www/health; exec httpd -f -p 8080 -h /www",
                ],
                "resources": {"requests": {"cpu": "50m", "memory": "16Mi"}},
                "readinessProbe": {
                    "httpGet": {"port": 8080, "path": "/health"},
                    "periodSeconds": 1,
                },
            }
        ],
    }
    objects = [
        (
            "Service",
            "v1",
            {"selector": labels, "ports": [{"port": 80, "targetPort": 8080}]},
        ),
        (
            "PodDisruptionBudget",
            "policy/v1",
            {"minAvailable": 1, "selector": {"matchLabels": labels}},
        ),
        (
            "Deployment",
            "apps/v1",
            {
                "replicas": 2,
                "selector": {"matchLabels": labels},
                "template": {"metadata": {"labels": labels}, "spec": spec},
            },
        ),
    ]
    for kind, version, body in objects:
        lab.k(
            "create",
            "-f",
            "-",
            obj={
                "kind": kind,
                "apiVersion": version,
                "metadata": {"name": "fieldnotes"},
                "spec": body,
            },
        )
    lab.k("rollout", "status", "deployment/fieldnotes", "--timeout=100s")
    uid = lab.read("deployment", "fieldnotes")["metadata"]["uid"]
    target = {"node": source, "uid": lab.read("node", source)["metadata"]["uid"]}
    lab.console()
    path = "operations/evacuations/"
    preview = path + "preview?" + urlencode(target)
    before = lab.api(preview)
    require(
        not before["eligible"] and not before["cordoned"],
        "Single worker evacuation was allowed",
    )
    print("F14-A no destination blocked without a cordon", flush=True)
    workloads = "namespaces/" + lab.ns + "/"
    query = "?name=fieldnotes&uid=" + uid
    advice = lab.api(workloads + "operations/resource-advice" + query + "&window=7d")
    require(
        advice["state"] == "disabled", "Missing history did not inhibit recommendations"
    )
    print("F19-B disabled history preserved current requests", flush=True)
    confirm_admission(lab, source)
    protection = lab.api(workloads + "protection" + query)
    require(
        protection["state"] in ("unprotected", "partial"), "Unverified recovery claim"
    )
    print("F13-A no off-cluster recovery reported", flush=True)
    dest = lab.worker("dest")

    def plan():
        item = lab.api(preview)
        if not item["eligible"]:
            codes = {f["code"] for f in item["findings"]}
            for g in item["groups"]:
                for pod in g["pods"]:
                    codes.update(f["code"] for f in pod["findings"])
            print("Preflight findings", sorted(codes), flush=True)
            return None
        return item

    check_node_policy(lab, source)
    chosen = until("F14-A placement available", plan, 25)
    require(
        all(p.get("destination") == dest for g in chosen["groups"] for p in g["pods"]),
        "Unexpected destination",
    )
    address = lab.read("service", "fieldnotes")["spec"]["clusterIP"]

    def check_service(initial=False):
        endpoints = lab.read("endpoints", "fieldnotes")
        require(
            any(s.get("addresses") for s in endpoints.get("subsets", [])),
            "No ready endpoint",
        )
        result = docker(
            "exec",
            dest,
            "wget",
            "-T",
            "4",
            "-qO-",
            "http://" + address + "/health",
            check=not initial,
        )
        if initial and result.returncode:
            return False
        require(result.stdout.strip() == "fieldnotes-v18", "Service response mismatch")
        return True

    def dispatch(action, run_id=None):
        req = dict(target, action=action, requestId=secrets.token_hex(16))
        if run_id:
            req["runId"] = run_id
        review = lab.api(path + "review", req)
        if not review["eligible"]:
            print(
                "Review withheld", [f["code"] for f in review["findings"]], flush=True
            )
            return None
        req["confirm"] = dict(review["confirm"], name=source)
        result = lab.api(path + "apply", req)
        replay = lab.api(path + "apply", req)
        require(replay["id"] == result["id"], "Repeated submission created another run")
        return result

    until("Initial Service route ready", lambda: check_service(True), 35)
    run = dispatch("start")
    require(run, "No maintenance run")
    run_id = run["id"]
    for _ in range(20):
        check_service()
        run = lab.api(path + run_id)
        print("F14-B", run["status"], [s["status"] for s in run["steps"]], flush=True)
        if run["status"] == "ready-for-maintenance":
            break
        if not any(
            s["status"] in ("waiting-for-replacement", "waiting-for-storage")
            for s in run["steps"]
        ):
            dispatch("resume", run_id)
        time.sleep(2)
    require(run["status"] == "ready-for-maintenance", "Drain did not finish")
    require(lab.read("node", source)["spec"]["unschedulable"], "Missing cordon")
    replacements = {step["replacement"] for step in run["steps"]}
    require(len(replacements) == 2, "Expected two distinct replacement identities")

    def settled():
        pods = json.loads(lab.k("get", "pods", "-l", "app=fieldnotes", "-ojson"))[
            "items"
        ]
        live = [
            p
            for p in pods
            if p["status"]["phase"] not in ("Succeeded", "Failed")
            and not p["metadata"].get("deletionTimestamp")
        ]
        require(
            all(p["spec"].get("nodeName") == dest for p in live),
            "Unexpected live source Pod at maintenance",
        )
        require(
            {p["metadata"]["name"] for p in live} == replacements,
            "Replacement identity mismatch",
        )
        return len(pods) == 2

    until("Both replacements observed on the selected destination", settled, 35)
    require(
        lab.read("deployment", "fieldnotes")["metadata"]["uid"] == uid,
        "Deployment replaced",
    )
    returned = dispatch("return-to-service", run_id)
    require(returned and returned["status"] == "returned", "Return not verified")
    require(
        not lab.read("node", source)["spec"].get("unschedulable"), "Cordon not released"
    )
    check_service()
    print(
        "F14-C replay, cordon, observed placement, reviewed return and HTTP marker verified",
        flush=True,
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--admission-test", type=Path, required=True)
    parser.add_argument("--arch", choices=["amd64", "arm64"], required=True)
    with ExitStack() as resources:
        evacuate(Lab(resources, parser.parse_args()))
    print("Disposable containers and network removed")
