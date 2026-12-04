"""Qualify a disposable VM pool through a local Cluster Desk server."""

import argparse
import base64
import gzip
import json
import os
import re
from pathlib import Path
import secrets
import socket
import subprocess as sp
import time
import urllib.error
import urllib.request

from security_groups import IMAGE, READER

HERE = Path(__file__).parent
LABEL = "clusterdesk.local/lb-trial"


def k(*args, obj=None):
    return sp.check_output(
        ["kubectl", "--kubeconfig", cfg, "-n", ns, *args],
        input=json.dumps(obj) if obj else None,
        text=True,
        timeout=180,
    ).strip()


def get(kind, name):
    return json.loads(k("get", kind, name, "-o", "json"))


def create(kind, name, api="v1", labels=None, **fields):
    obj = dict(
        apiVersion=api,
        kind=kind,
        metadata=dict(name=name, labels={LABEL: ns, **(labels or {})}),
        **fields,
    )
    return json.loads(k("create", "-f", "-", "-o", "json", obj=obj))


def guard():
    if not re.fullmatch(r"desk-lb-[a-f0-9]{10}", ns):
        raise RuntimeError("Invalid trial namespace")
    obj = get("namespace", ns)["metadata"]
    if obj["uid"] != (work / "uid").read_text() or obj["labels"].get(LABEL) != ns:
        raise RuntimeError("Trial identity changed")


def setup():
    if args.replicas not in (1, 2):
        raise ValueError("Start with one or two replicas")
    work.mkdir(parents=True, exist_ok=False)
    (work / "ns").write_text(ns)
    (work / "arch").write_text(arch)
    (work / "uid").write_text(create("Namespace", ns)["metadata"]["uid"])
    print(ns, flush=True)
    binary = work / "guest"
    sp.run(
        [
            "go",
            "build",
            "-trimpath",
            "-ldflags=-s -w",
            "-o",
            binary,
            HERE / "testdata/lb_guest.go",
        ],
        env=dict(os.environ, GOOS="linux", GOARCH=arch, CGO_ENABLED="0"),
        check=True,
    )
    blob = gzip.compress(binary.read_bytes(), mtime=0)
    disks, volumes = [], []

    def disk(name, **source):
        disks.append(dict(name=name, disk=dict(bus="virtio")))
        volumes.append(dict(name=name, **source))

    disk("root", containerDisk=dict(image=IMAGE))
    init = {}
    disk("init", cloudInitNoCloud=init)
    script = "#!/bin/sh\nset -eu\n"
    for i, pos in enumerate(range(0, len(blob), 700000)):
        name = "part" + str(i)
        create(
            "ConfigMap",
            name,
            binaryData={"part": base64.b64encode(blob[pos : pos + 700000]).decode()},
        )
        disk(name, configMap=dict(name=name))
        script += f"mkdir /tmp/{name}\nmount -t iso9660 -o ro /dev/vd{chr(99 + i)} /tmp/{name}\ncat /tmp/{name}/part >>/tmp/app.gz\n"
    init["userData"] = (
        script
        + "gzip -dc /tmp/app.gz >/tmp/app\nchmod 755 /tmp/app\n/tmp/app >/dev/console 2>&1 &\n"
    )
    tolerations = []
    if args.tolerate:
        key, value = args.tolerate.split("=", 1)
        tolerations = [
            dict(key=key, operator="Equal", value=value, effect="NoSchedule")
        ]
    other = "arm64" if arch == "amd64" else "amd64"
    create(
        "Pod",
        "reader",
        spec=dict(
            automountServiceAccountToken=False,
            nodeSelector={"kubernetes.io/arch": other},
            tolerations=tolerations,
            containers=[
                dict(
                    name="reader",
                    image=READER,
                    command=["sleep", "10800"],
                    securityContext=dict(
                        runAsUser=65534,
                        allowPrivilegeEscalation=False,
                        capabilities=dict(drop=["ALL"]),
                    ),
                )
            ],
        ),
    )
    selector = {"clusterdesk.local/pool-id": secrets.token_hex(16)}
    ports = [
        dict(port=18080, protocol="TCP"),
        dict(port=18081, protocol="UDP"),
        dict(port=18082, protocol="TCP"),
    ]
    domain = dict(
        resources=dict(requests=dict(memory="512Mi")),
        devices=dict(
            disks=disks, interfaces=[dict(name="default", masquerade={}, ports=ports)]
        ),
    )
    nodes = {"kubernetes.io/arch": arch}
    if arch == "arm64":
        nodes["kubevirt.io/cpumanager"] = "true"
        req = dict(cpu="1", memory="512Mi")
        domain.update(
            cpu=dict(cores=1, dedicatedCpuPlacement=True),
            memory=dict(guest="512Mi"),
            resources=dict(requests=req, limits=req),
        )
    guest = dict(
        architecture=arch,
        nodeSelector=nodes,
        tolerations=tolerations,
        domain=domain,
        volumes=volumes,
        networks=[dict(name="default", pod={})],
        readinessProbe=dict(
            httpGet=dict(path="/ready", port=18082),
            initialDelaySeconds=5,
            periodSeconds=3,
            timeoutSeconds=2,
            failureThreshold=2,
        ),
    )
    template = dict(metadata=dict(labels=selector), spec=guest)
    vm = dict(
        metadata=dict(labels=selector),
        spec=dict(runStrategy="Always", template=template),
    )
    create(
        "VirtualMachinePool",
        "workers",
        "pool.kubevirt.io/v1beta1",
        labels={"clusterdesk.local/managed-pool": "true"},
        spec=dict(
            replicas=args.replicas,
            selector=dict(matchLabels=selector),
            virtualMachineTemplate=vm,
        ),
    )


def api(path, method="GET", body=None):
    req = urllib.request.Request(
        "http://127.0.0.1:" + str(args.port) + "/api/v1/namespaces/" + ns + "/" + path,
        method=method,
        headers={"Content-Type": "application/json", "X-ClusterDesk-Request": "1"},
        data=json.dumps(body).encode() if body is not None else None,
    )
    try:
        with urllib.request.urlopen(req, timeout=40) as r:
            return json.load(r)
    except urllib.error.HTTPError as e:
        raise RuntimeError((e.code, e.read().decode())) from e


def wait(label, read, accept, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        value = read()
        if accept(value):
            return value
        if time.monotonic() > deadline:
            raise RuntimeError(label + " timed out: " + str(value)[:600])
        time.sleep(2)


def change(method, body):
    guard()
    if method != "POST" and body["uid"] != (work / "service").read_text():
        raise RuntimeError("Service identity changed")
    path = "load-balancers" + ("" if method == "POST" else "/greeting")
    review = api(path, method, body)
    return api(
        path,
        method,
        dict(
            body,
            token=review["token"],
            expires=review["expires"],
            confirmName="greeting",
        ),
    )


def detail():
    return api("load-balancers/greeting")


def ready(count):
    row = wait("ready endpoints", detail, lambda x: x["known"] and x["ready"] == count)
    if row["uid"] != (work / "service").read_text() or not row["managed"]:
        raise RuntimeError("Service identity changed")
    print(row["status"], count, "ready", flush=True)
    return row


def samples(host, port, count, internal=False, udp=False):
    replies = set()
    deadline = time.monotonic() + 75
    for _ in range(36):
        url = f"http://{host}:{port}/"
        try:
            if internal and udp:
                reply = k(
                    "exec",
                    "reader",
                    "--",
                    "sh",
                    "-c",
                    'printf hello | nc -u -w 1 "$1" "$2"',
                    "probe",
                    host,
                    str(port),
                )
                if not reply:
                    raise TimeoutError("No UDP reply")
            elif internal:
                reply = k("exec", "reader", "--", "wget", "-T", "4", "-qO-", url)
            elif udp:
                with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
                    sock.settimeout(4)
                    sock.sendto(b"hello", (host, port))
                    reply = sock.recv(128).decode()
            else:
                with urllib.request.urlopen(url, timeout=4) as response:
                    reply = response.read().decode().strip()
        except (OSError, sp.CalledProcessError):
            if time.monotonic() > deadline:
                raise
            print("Waiting for the data path to converge", flush=True)
            time.sleep(2)
            continue
        if not re.fullmatch(
            arch + r"-[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}", reply
        ):
            raise RuntimeError("Unexpected greeting")
        replies.add(reply)
        if len(replies) >= count:
            break
    if len(replies) != count:
        raise RuntimeError("Missing replica")
    print("UDP" if udp else "TCP", host, port, sorted(replies), flush=True)
    return replies


def qualify():
    desired = get("vmpool", "workers")["spec"]["replicas"]
    ports = [
        dict(name="web", protocol="TCP", port=18087, target="18080"),
        dict(name="echo", protocol="UDP", port=18088, target="18081"),
    ]

    def configure(kind):
        row = detail()
        change(
            "PATCH",
            dict(
                name="greeting",
                uid=row["uid"],
                version=row["version"],
                type=kind,
                ports=ports,
            ),
        )

    if args.stage == "create":
        if (work / "service").exists():
            raise RuntimeError("Withdraw the recorded Service first")
        target = next(
            t
            for t in api("load-balancer-targets")["items"]
            if t["kind"] == "VirtualMachinePool"
        )
        change(
            "POST", dict(name="greeting", target=target, type="ClusterIP", ports=ports)
        )
        (work / "service").write_text(detail()["uid"])
        row = ready(desired)
        samples(row["clusterIP"], 18087, desired, True)
        samples(row["clusterIP"], 18088, desired, True, True)
        return
    row = ready(desired)
    if args.stage == "external":
        if not args.node:
            raise ValueError("Supply the approved test node address")
        configure("NodePort")
        row = ready(desired)
        for p in row["ports"]:
            samples(args.node, p["nodePort"], desired, udp=p["protocol"] == "UDP")
        configure("LoadBalancer")
        row = wait("external address", detail, lambda r: bool(r["addresses"]))
        for p in row["ports"]:
            samples(row["addresses"][0], p["port"], desired, udp=p["protocol"] == "UDP")
        # Withdraw while the provider still owns the allocation.
    elif args.stage == "health":
        host = row["backends"][0]["addresses"][0]
        paused = k(
            "exec",
            "reader",
            "--",
            "wget",
            "-T",
            "4",
            "-qO-",
            "--post-data=x",
            "http://" + host + ":18082/pause",
        )
        ready(desired - 1)
        time.sleep(2)
        for _ in range(10 if desired > 1 else 3):
            if desired > 1:
                if paused in samples(row["clusterIP"], 18087, 1, True):
                    raise RuntimeError("Unready guest answered")
            else:
                if paused not in samples(host, 18080, 1, True):
                    raise RuntimeError("Direct control failed")
                blocked = k(
                    "exec",
                    "reader",
                    "--",
                    "sh",
                    "-c",
                    'wget -T 2 -qO- "$1" || echo blocked',
                    "probe",
                    "http://" + row["clusterIP"] + ":18087/",
                )
                if blocked != "blocked":
                    raise RuntimeError("Unready endpoint still answered")
        ready(desired - 1)
        ready(desired)
        if paused not in samples(row["clusterIP"], 18087, desired, True):
            raise RuntimeError("Guest did not return")
    elif args.stage == "replace":
        old = get("vmi", "workers-0")["metadata"]["uid"]
        guard()
        k("delete", "vmi", "workers-0", "--timeout=120s")
        wait(
            "replacement",
            lambda: json.loads(k("get", "vmi", "-o", "json"))["items"],
            lambda items: any(
                i["metadata"]["name"] == "workers-0" and i["metadata"]["uid"] != old
                for i in items
            ),
        )
        row = ready(desired)
        samples(row["clusterIP"], 18087, desired, True)
    elif args.stage == "review":
        body = dict(
            name="greeting",
            uid=row["uid"],
            version=row["version"],
            type="ClusterIP",
            ports=ports,
            affinity="ClientIP",
            note="review test",
            labels={"user.clusterdesk.local/trial": "yes"},
        )
        preview = api("load-balancers/greeting", "PATCH", body)
        stale = dict(
            body,
            token=preview["token"],
            expires=preview["expires"],
            confirmName="greeting",
        )

        def conflict(change):
            try:
                api("load-balancers/greeting", "PATCH", change)
            except RuntimeError as exc:
                if exc.args[0][0] == 409:
                    return
                raise
            raise RuntimeError("Unexpected approval")

        conflict(dict(stale, note="changed"))
        change("PATCH", body)
        conflict(stale)
        row = ready(desired)
        if row["affinity"] != "ClientIP" or row["labels"] != body["labels"]:
            raise RuntimeError("Edit missing")
        configure("ClusterIP")
    elif args.stage == "scale":
        for n in [3, 1, 0, 2] if desired == 2 else [0, 1]:
            guard()
            k(
                "patch",
                "vmpool",
                "workers",
                "--type=merge",
                "-p",
                json.dumps({"spec": {"replicas": n}}),
            )
            wait(
                "pool size",
                lambda: json.loads(k("get", "vmi", "-o", "json"))["items"],
                lambda v: len(v) == n,
            )
            row = ready(n)
            if n:
                samples(row["clusterIP"], 18087, n, True)
    elif args.stage == "policy":
        samples(row["clusterIP"], 18087, desired, True)
        sel = get("vmpool", "workers")["spec"]["selector"]
        create(
            "NetworkPolicy",
            "trial-deny",
            "networking.k8s.io/v1",
            spec=dict(
                podSelector=sel,
                policyTypes=["Ingress"],
                ingress=[dict(ports=[dict(protocol="TCP", port=18082)])],
            ),
        )
        try:
            time.sleep(12)
            for _ in range(3):
                control = row["backends"][0]["addresses"][0]
                if not k(
                    "exec",
                    "reader",
                    "--",
                    "wget",
                    "-T",
                    "4",
                    "-qO-",
                    "http://" + control + ":18082/ready",
                ).startswith(arch + "-"):
                    raise RuntimeError("Control failed")
                result = k(
                    "exec",
                    "reader",
                    "--",
                    "sh",
                    "-c",
                    "wget -T 3 -qO- http://"
                    + row["clusterIP"]
                    + ":18087/ || echo blocked",
                )
                if result != "blocked":
                    raise RuntimeError("Restricted request answered")
            ready(desired)
        finally:
            k("delete", "networkpolicy", "trial-deny")
        time.sleep(12)
        samples(row["clusterIP"], 18087, desired, True)
    elif args.stage == "delete":
        change("DELETE", dict(name="greeting", uid=row["uid"], version=row["version"]))
        k("wait", "--for=delete", "service/greeting", "--timeout=90s")
        wait(
            "slice cleanup",
            lambda: k(
                "get",
                "endpointslices",
                "-l",
                "kubernetes.io/service-name=greeting",
                "-o",
                "name",
            ),
            lambda x: not x,
        )
        (work / "service").unlink()
    print(args.stage, "passed", flush=True)


def main():
    global args, cfg, ns, work, arch
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("action", choices=["setup", "inspect", "cleanup", "qualify"])
    p.add_argument("--work", type=Path, required=True)
    p.add_argument("--kubeconfig", required=True)
    p.add_argument("--arch", choices=["amd64", "arm64"], default="amd64")
    p.add_argument("--replicas", type=int, default=2)
    p.add_argument("--tolerate")
    p.add_argument("--port", type=int, default=18796)
    p.add_argument(
        "--stage",
        choices=[
            "create",
            "external",
            "health",
            "scale",
            "policy",
            "replace",
            "review",
            "delete",
        ],
        default="create",
    )
    p.add_argument("--node")
    args = p.parse_args()
    cfg, work = args.kubeconfig, args.work
    if args.action == "setup":
        arch = args.arch
        ns = "desk-lb-" + secrets.token_hex(5)
        setup()
        return
    ns = (work / "ns").read_text()
    arch = (work / "arch").read_text()
    guard()
    if args.action == "inspect":
        print(api("load-balancer-targets"))
    elif args.action == "cleanup":
        print(k("delete", "namespace", ns, "--timeout=150s"))
    else:
        qualify()


if __name__ == "__main__":
    main()
