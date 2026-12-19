#!/usr/bin/env python3
"""Compare the dedicated Pi fixture before and after a package rollout.

Use the private lab directory on pi5. Capture start once per delivery mode,
then check upgrade, rollback and again after each Kubernetes rollout.
"""

import hashlib
import json
import platform
import socket
import subprocess
import sys
from pathlib import Path

mode, phase = sys.argv[1:]
if (
    not __debug__
    or mode not in ("direct", "git")
    or phase not in ("start", "upgrade", "rollback", "again", "resume")
):
    raise SystemExit(
        "Expected direct or git followed by start, upgrade, rollback, again or resume"
    )
assert socket.gethostname() == "pi5" and platform.machine() == "aarch64"


def kubectl(*args):
    return subprocess.check_output(
        ["sudo", "-n", "k3s", "kubectl", *args], text=True
    ).strip()


assert kubectl("config", "current-context") == "default"
assert (
    kubectl(
        "config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}"
    )
    == "https://127.0.0.1:6443"
)
assert kubectl("get", "nodes", "-o", "name") == "node/pi5"


def get(*args):
    return json.loads(kubectl("get", *args, "-o", "json"))


def sha(o):
    return hashlib.sha256(json.dumps(o, sort_keys=True).encode()).hexdigest()


def uid(o):
    return o["metadata"]["uid"]


assert uid(get("ns", "kube-system")) == Path("cluster.uid").read_text().strip()
s = {}
for name in ["coredns", "coredns-custom", "clusterdesk-dns-profiles"]:
    cfg = get("cm", name, "-n", "kube-system")
    s[name] = [
        uid(cfg),
        sha(
            cfg["data"]
            if name != "clusterdesk-dns-profiles"
            else cfg["data"]["profiles"]
        ),
    ]
    if name == "clusterdesk-dns-profiles":
        print("Registry", cfg["data"]["package"], cfg["data"].get("pending", ""))
s["crd"] = uid(get("crd", "dnsendpoints.externaldns.k8s.io"))
if mode == "git":
    head = subprocess.check_output(
        ["git", "-C", "desk.git", "rev-parse", "HEAD"], text=True
    ).strip()
    for kind, key in [
        ("gitrepository", "artifact"),
        ("kustomization", "lastAppliedRevision"),
    ]:
        obj = get(kind, "dns", "-n", "cd-dns-flux")
        assert any(
            c["type"] == "Ready" and c["status"] == "True"
            for c in obj["status"]["conditions"]
        )
        st = obj["status"][key]
        assert (st["revision"] if key == "artifact" else st) == "main@sha1:" + head
    print("Flux applied", head)
pods = {}
for f in ["qaunifi", "qaaws"]:
    ns = "cd-dns-" + f
    s[f] = [uid(get("ns", ns))]
    for resource in [
        "serviceaccount/external-dns",
        "role/external-dns",
        "rolebinding/external-dns-viewer",
        "deploy/external-dns",
    ]:
        obj = get(resource, "-n", ns)
        s[f].append(uid(obj))
    dep = obj
    secrets = kubectl(
        "get",
        "secret",
        "provider",
        "-n",
        ns,
        "-o",
        "jsonpath={.metadata.uid} {.immutable} {.metadata.ownerReferences[0].uid}",
    ).split()
    assert secrets[1] == "true"
    s[f].append(secrets)
    if mode == "git":
        seal = get("sealedsecret", "provider", "-n", ns)
        assert uid(seal) == secrets[2] and any(
            c["type"] == "Synced" and c["status"] == "True"
            for c in seal["status"]["conditions"]
        )
        s[f].append(sha(seal["spec"]))
    (record,) = get("dnsendpoints", "-n", ns)["items"]
    s[f].extend([uid(record), sha(record["spec"])])
    assert dep["metadata"]["generation"] == dep["status"]["observedGeneration"]
    assert all(
        dep["status"][k] == 1
        for k in ("availableReplicas", "updatedReplicas", "readyReplicas", "replicas")
    )
    (pod,) = [
        p
        for p in get("pods", "-n", ns)["items"]
        if not p["metadata"].get("deletionTimestamp")
    ]
    pods[f] = uid(pod)
    assert all(
        x["ready"] and not x["restartCount"] for x in pod["status"]["containerStatuses"]
    )
    for container in dep["spec"]["template"]["spec"]["containers"]:
        new = phase in ["upgrade", "again", "resume"]
        assert ("startupProbe" in container) == new
        if new:
            assert container["startupProbe"]["failureThreshold"] == 60
        assert container["livenessProbe"]["failureThreshold"] == (6 if new else 2)
        assert container["readinessProbe"]["failureThreshold"] == (2 if new else 6)
        for field in ["startupProbe", "livenessProbe", "readinessProbe"]:
            container.pop(field, None)
    s[f].append(sha(dep["spec"]))
    print(f, phase, "ready, zero restarts")
baseline = Path(mode + ".baseline")
if phase == "start":
    assert not baseline.exists()
    baseline.write_text(json.dumps(s))
else:
    old = json.loads(baseline.read_text())
    assert s == old, [k for k in s if old[k] != s[k]]
    before = json.loads(Path(mode + ".pods").read_text())
    assert all(before[k] != v for k, v in pods.items())
    print("Identities, credentials, DNS records and non-probe settings unchanged")
Path(mode + ".pods").write_text(json.dumps(pods))
