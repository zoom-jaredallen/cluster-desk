"""Opt-in paired KubeVirt qualification. See docs/security-groups.md."""

import argparse
import base64
import gzip
import json
import os
from pathlib import Path
import secrets
import subprocess as sp
import time
import urllib.request

from connectivity import guest_spec
from traffic_report import measure

ARCHES = ("arm64", "amd64")
IMAGE = "quay.io/kubevirt/cirros-container-disk-demo@sha256:ebdb8d8b9b480f6ee7664ed3fdde8428767664f507d98f94090edeff04d7ebf2"
READER = "docker.io/library/busybox@sha256:3c6ae8008e2c2eedd141725c30b20d9c36b026eb796688f88205845ef17aa213"
PORTS = [(proto, port) for proto in ("TCP", "UDP") for port in range(18080, 18085)]
HERE = Path(__file__).resolve().parent


def run(*args, data=None):
    return sp.check_output(args, input=data, text=True, timeout=150).strip()


def k(arch, *args, data=None):
    return run("kubectl", "--kubeconfig", cfg, "-n", ns[arch], *args, data=data)


def get(arch, kind, name):
    return json.loads(k(arch, "get", kind, name, "-o", "json"))


def create(arch, kind, name, api="v1", **fields):
    obj = dict(
        apiVersion=api, kind=kind, metadata=dict(name=name, labels=labels), **fields
    )
    return json.loads(k(arch, "create", "-f", "-", "-o", "json", data=json.dumps(obj)))


def placement(arch):
    tolerations = []
    if args.tolerate:
        key, value = args.tolerate.split("=", 1)
        tolerations.append(
            dict(key=key, operator="Equal", value=value, effect="NoSchedule")
        )
    return dict(nodeSelector={"kubernetes.io/arch": arch}, tolerations=tolerations)


def setup():
    for arch in ARCHES:
        obj = create(arch, "Namespace", ns[arch])
        (work / arch).write_text(obj["metadata"]["uid"])
        create(
            arch,
            "Service",
            "paired",
            spec=dict(
                selector={**labels, "fixture-role": "guest"},
                ports=[
                    dict(name=p.lower() + str(n), protocol=p, port=n) for p, n in PORTS
                ]
                + [dict(name="report", port=8080)],
            ),
        )
        create(
            arch,
            "Pod",
            "reader",
            spec=dict(
                **placement(arch),
                automountServiceAccountToken=False,
                activeDeadlineSeconds=7200,
                restartPolicy="Never",
                containers=[
                    dict(
                        name="reader",
                        image=READER,
                        command=["sleep", "7200"],
                        securityContext=dict(
                            allowPrivilegeEscalation=False,
                            runAsUser=65534,
                            capabilities=dict(drop=["ALL"]),
                        ),
                    )
                ],
            ),
        )
    for arch, other in zip(ARCHES, reversed(ARCHES)):
        peer = get(other, "service", "paired")["spec"]["clusterIP"]
        binary = work / (arch + ".bin")
        sp.run(
            [
                "go",
                "build",
                "-ldflags",
                "-s -w -X main.peer=" + peer,
                "-o",
                binary,
                HERE / "testdata/group_guest.go",
            ],
            env=dict(os.environ, GOARCH=arch, GOOS="linux", CGO_ENABLED="0"),
            check=True,
        )
        data = gzip.compress(binary.read_bytes(), mtime=0)
        template = dict(
            metadata=dict(labels={**labels, "fixture-role": "guest"}),
            spec=dict(
                architecture=arch,
                **placement(arch),
                domain=dict(resources=dict(requests=dict(memory="512Mi"))),
            ),
        )
        spec = dict(template=template)
        guest_spec(spec, "fixture", IMAGE)
        guest = template["spec"]
        if arch == "arm64":
            guest["nodeSelector"]["kubevirt.io/cpumanager"] = "true"
            req = dict(cpu="1", memory="512Mi")
            guest["domain"].update(
                cpu=dict(cores=1, dedicatedCpuPlacement=True),
                memory=dict(guest="512Mi"),
                resources=dict(requests=req, limits=req),
            )
        devices = guest["domain"]["devices"]
        devices["interfaces"][0]["ports"] += [
            dict(port=n, protocol=p) for p, n in PORTS
        ]
        guest["volumes"].pop()
        devices["disks"].pop()
        script = "#!/bin/sh\nset -eu\n"
        for i, start in enumerate(range(0, len(data), 700000)):
            name = "part" + str(i)
            create(
                arch,
                "ConfigMap",
                name,
                binaryData={
                    "part": base64.b64encode(data[start : start + 700000]).decode()
                },
            )
            guest["volumes"].append(dict(name=name, configMap=dict(name=name)))
            devices["disks"].append(dict(name=name, disk=dict(bus="virtio")))
            script += f"mkdir /tmp/{name}\nmount -t iso9660 -o ro /dev/vd{chr(99+i)} /tmp/{name}\ncat /tmp/{name}/part >> /tmp/guest.gz\n"
        script += "gzip -dc /tmp/guest.gz >/tmp/guest\nchmod 755 /tmp/guest\n/tmp/guest >/dev/console 2>&1 &\n"
        guest["volumes"][1]["cloudInitNoCloud"]["userData"] = script
        spec["runStrategy"] = "Halted"
        create(arch, "VirtualMachine", "fixture", "kubevirt.io/v1", spec=spec)
        power(arch, "start")


def power(arch, op):
    print(op, arch, flush=True)
    run("virtctl", "--kubeconfig", cfg, "-n", ns[arch], op, "fixture")


def api(body=None):
    req = urllib.request.Request(
        f"http://127.0.0.1:{args.port}/api/v1/security-groups",
        data=None if body is None else json.dumps(body).encode(),
        headers={"X-ClusterDesk-Request": "1", "Content-Type": "application/json"},
    )
    with urllib.request.urlopen(req, timeout=60) as res:
        return json.loads(res.read() or b"null")


def change(op, groups, scope=""):
    state = api()
    if state["namespace"] != ns["arm64"] or any(
        g["id"] not in ids.values() for g in state["groups"]
    ):
        raise RuntimeError("Use the dedicated fixture registry")
    body = dict(
        operation=op,
        groups=groups,
        namespace=scope,
        version=state["version"],
        confirm=False,
        token="",
        expires=0,
    )
    plan = api(body)
    if plan["blockers"]:
        raise RuntimeError(plan["blockers"])
    for row in plan["resources"]:
        if row["namespace"] not in ns.values() or (row["kind"], row["name"]) not in {
            ("VirtualMachine", "fixture"),
            *(
                ("NetworkPolicy", "cd-sg-" + gid + suffix)
                for gid in ids.values()
                for suffix in ("", "-egress")
            ),
        }:
            raise RuntimeError("Unexpected rollout target")
    api(dict(body, confirm=True, token=plan["token"], expires=plan["expires"]))


def policy(inbound, outbound):
    state = api()
    groups = []
    for arch, other in zip(ARCHES, reversed(ARCHES)):
        (member,) = [
            n["member"]
            for n in state["interfaces"]
            if n["member"]["namespace"] == ns[arch] and n["member"]["vm"] == "fixture"
        ]
        reader = get(arch, "pod", "reader")["status"]["podIP"]
        rules = [
            dict(
                direction="Ingress",
                protocol="TCP",
                port=8080,
                cidr=reader + "/32",
                peer="",
            )
        ]
        for direction, mode in [("Ingress", inbound), ("Egress", outbound)]:
            if mode == "none":
                continue
            first, last = (18081, 18083) if mode == "range" else (18080, 18084)
            rules.extend(
                dict(
                    direction=direction,
                    protocol=p,
                    port=first,
                    endPort=last,
                    peer=ids[other],
                    cidr="",
                )
                for p in ("TCP", "UDP")
            )
        groups.append(
            dict(
                id=ids[arch],
                name=arch,
                description="",
                revision=1,
                ingress=True,
                egress=True,
                rules=rules,
                members=[member],
            )
        )
    change("save", groups)
    for arch in ARCHES:
        change("rollout", [], ns[arch])


def restart():
    for arch in ARCHES:
        power(arch, "stop")
    for arch in ARCHES:
        k(arch, "wait", "--for=delete", "vmi/fixture", "--timeout=120s")
        power(arch, "start")


def check(stage, expected, timeout=210, evidence=None):
    deadline = time.monotonic() + timeout
    last = {}
    streak = 0
    latest = None
    while time.monotonic() < deadline:
        try:
            results = {
                a: k(
                    a,
                    "exec",
                    "reader",
                    "--",
                    "timeout",
                    "6",
                    "wget",
                    "-qO-",
                    "-T",
                    "3",
                    "http://paired:8080/",
                ).split()
                for a in ARCHES
            }
            if any(
                len(row) != 12 or not row[0].startswith(a + "-")
                for a, row in results.items()
            ):
                raise ValueError("guest starting")
            ids_now = {a: row[0] for a, row in results.items()}
            masks = {
                a: "".join(
                    "1" if reply == ids_now[other] else "0" if reply == "-" else "?"
                    for reply in results[a][2:]
                )
                for a, other in zip(ARCHES, reversed(ARCHES))
            }
            fresh = all(last.get(a) != results[a][1] for a in ARCHES)
            last = {a: results[a][1] for a in ARCHES}
            if fresh and all(set(m) <= {"0", "1"} for m in masks.values()):
                latest = (masks, int(time.time()))
            print(stage, ids_now, masks, flush=True)
            streak = (
                streak + 1
                if fresh and all(m == expected * 2 for m in masks.values())
                else 0
            )
            if streak >= 3:
                if evidence is not None:
                    publish(evidence, masks, expected * 2, int(time.time()))
                return ids_now
        except (sp.CalledProcessError, ValueError):
            streak = 0
        time.sleep(3)
    if (
        evidence is not None
        and latest
        and time.time() - latest[1] < 30
        and any(m != expected * 2 for m in latest[0].values())
    ):
        publish(evidence, latest[0], expected * 2, latest[1])
    raise RuntimeError(stage + " did not converge")


def observations():
    state = api()
    rows = {
        n["member"]["namespace"]: n
        for n in state["interfaces"]
        if n["member"]["namespace"] in ns.values()
    }
    if len(rows) != 2 or any(
        n.get("enforcement") != "Policy applied" or not n.get("observation")
        for n in rows.values()
    ):
        raise RuntimeError(
            "Expected matching policies and running launchers for both fixtures"
        )
    return {name: n["observation"] for name, n in rows.items()}


def publish(before, masks, expected, now):
    after = observations()
    data = {}
    for arch in ARCHES:
        key = before[ns[arch]]
        if len(expected) != len(masks[arch]) or set(masks[arch]) - {"0", "1"}:
            raise ValueError("Incomplete guest measurements")
        checks = [
            dict(expected=e == "1", observed=v == "1")
            for e, v in zip(expected, masks[arch])
        ]
        data[key] = json.dumps(
            measure(key, after[ns[arch]], now, "Paired guest qualification", checks)
        )
    name = "clusterdesk-traffic-reports"
    current = k("arm64", "get", "configmap", name, "--ignore-not-found", "-o", "json")
    if current:
        cm = json.loads(current)
        if cm["metadata"].get("labels", {}).get("qualification") != prefix:
            raise RuntimeError("Unexpected report owner")
        cm["data"] = data
        k("arm64", "replace", "-f", "-", data=json.dumps(cm))
    else:
        create("arm64", "ConfigMap", name, data=data)
    return data


def qualify():
    check("baseline", "11111")
    policy("range", "all")
    restart()
    first = check("inbound", "01110")
    policy("all", "range")
    check("outbound", "01110")
    policy("none", "all")
    check("inbound isolation", "00000")
    policy("all", "all")
    check("between isolation cases", "11111")
    policy("all", "none")
    check("outbound isolation", "00000")
    policy("range", "range")
    check("both", "01110")
    before = observations()
    if not any(e["operation"] == "save" for e in api().get("history", [])):
        raise RuntimeError("Expected persisted group change history")
    if args.publish:
        check("automated report", "01110", evidence=before)
        rows = [
            n for n in api()["interfaces"] if n["member"]["namespace"] in ns.values()
        ]
        if len(rows) != 2 or any(
            n.get("verification", {}).get("outcome") != "Verified" for n in rows
        ):
            raise RuntimeError(
                "Expected two verified reports. Check CLUSTERDESK_VERIFICATION_NAMESPACE."
            )
    restart()
    last = check("after restart", "01110")
    after = observations()
    if args.publish and any(
        n.get("verification")
        for n in api()["interfaces"]
        if n["member"]["namespace"] in ns.values()
    ):
        raise RuntimeError("A report survived a guest restart")
    if any(before[n] == after[n] for n in before):
        raise RuntimeError("Traffic evidence survived a launcher change")
    if any(first[a] == last[a] for a in ARCHES):
        raise RuntimeError("expected distinct cold boots")
    policy("all", "all")
    check("restored", "11111")
    print("PASS", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["setup", "qualify", "cleanup"])
    parser.add_argument("--kubeconfig", required=True)
    parser.add_argument("--work", type=Path, required=True)
    parser.add_argument(
        "--tolerate", help="Optional key=value for a NoSchedule toleration during setup"
    )
    parser.add_argument(
        "--publish",
        action="store_true",
        help="Publish measured results in the isolated fixture registry namespace and verify expiry on restart",
    )
    parser.add_argument("--port", type=int, default=18746)
    args = parser.parse_args()
    cfg = args.kubeconfig
    work = args.work
    if args.action == "setup":
        work.mkdir(mode=0o700)
        (work / "name").write_text("desk-rc7-" + secrets.token_hex(4))
    prefix = (work / "name").read_text()
    ns = {a: prefix + "-" + a for a in ARCHES}
    labels = {"qualification": prefix}
    ids = {"arm64": "a" * 32, "amd64": "b" * 32}
    if args.action == "setup":
        print(ns, flush=True)
        setup()
    else:
        for a in ARCHES:
            if not (work / a).exists() and args.action == "cleanup":
                continue
            existing = k(
                a, "get", "namespace", ns[a], "--ignore-not-found", "-o", "json"
            )
            if not existing and args.action == "cleanup":
                continue
            meta = json.loads(existing)["metadata"]
            if (
                meta["uid"] != (work / a).read_text()
                or meta["labels"].get("qualification") != prefix
            ):
                raise RuntimeError("fixture identity changed")
            if args.action == "cleanup":
                k(a, "delete", "namespace", ns[a], "--wait=false")
        if args.action == "qualify":
            qualify()
