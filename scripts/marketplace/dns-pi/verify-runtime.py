#!/usr/bin/env python3
"""Match running fixture executables to the reviewed native K3s image lock."""

import hashlib
import json
from pathlib import Path
import os
import platform
import subprocess
import tarfile


def run(*args):
    return subprocess.check_output(["sudo", "-n", "k3s", *args])


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def blob(pin):
    raw = run("ctr", "-n", "k8s.io", "content", "get", pin)
    if digest(raw) != pin:
        raise ValueError("Containerd content digest mismatch")
    return json.loads(raw)


def verify():
    arch = {"x86_64": "amd64", "aarch64": "arm64"}[platform.machine()]
    package = Path("offline/package.json").read_bytes()
    scan = json.loads(Path("offline/review/scan.json").read_bytes())
    assert scan["packageDigest"] == digest(package)
    assert run("kubectl", "get", "namespace", "kube-system", "-o",
               "jsonpath={.metadata.uid}").decode() == Path("cluster.uid").read_text().strip()
    checks = {}
    for stem, lock in zip(("dns", "webhook"), json.loads(package)["lock"]["images"], strict=True):
        ref = lock["ref"]
        _, index = ref.split("@")
        manifest = lock["platforms"][arch]
        assert any(m["digest"] == manifest and m["platform"] == dict(os="linux", architecture=arch)
                   for m in blob(index)["manifests"])
        config = blob(manifest)["config"]["digest"]
        assert blob(config)["architecture"] == arch
        # CRI may retain the archive wrapper as the running image reference.
        with tarfile.open(f"offline/{stem}.oci.tar") as archive:
            outer = archive.extractfile("index.json").read()
        assert [m["digest"] for m in json.loads(outer)["manifests"]] == [index]
        (binary,) = [i["binary"] for i in scan["images"] if i["name"] == ref
                     and i["platform"] == "linux/" + arch and i["manifest"] == manifest]
        checks[ref] = (index, digest(outer), manifest, config, binary)

    profiles = [("qaunifi", 2), ("qaaws", 1)]
    if os.environ.get("DNS_PI_CLOUDFLARE") == "1":
        profiles.append(("qacf", 1))
    for profile, count in profiles:
        ns = "cd-dns-" + profile
        pods = json.loads(run("kubectl", "-n", ns, "get", "pods", "-o", "json"))["items"]
        (pod,) = [p for p in pods if not p["metadata"].get("deletionTimestamp")]
        assert pod["spec"]["serviceAccountName"] == "external-dns"
        statuses = {s["name"]: s for s in pod["status"]["containerStatuses"]}
        assert len(pod["spec"]["containers"]) == count
        for container in pod["spec"]["containers"]:
            index, wrapper, manifest, config, binary = checks[container["image"]]
            status = statuses[container["name"]]
            assert status["ready"] and status["restartCount"] == 0
            assert status["imageID"].split("@")[-1] in (index, wrapper)
            tag = container["image"].split("@")[0]
            info = json.loads(run("crictl", "inspecti", tag))["status"]
            assert info["id"] == config
            assert any(d.endswith("@" + index) for d in info["repoDigests"])
            inspection = json.loads(run("crictl", "inspect", status["containerID"].split("://")[1]))
            runtime = inspection["status"]
            assert runtime["imageRef"] == status["imageID"]
            assert runtime["labels"]["io.kubernetes.pod.uid"] == pod["metadata"]["uid"]
            pid = int(inspection["info"]["pid"])
            assert pid > 1
            checksum = subprocess.check_output(["sudo", "-n", "sha256sum", f"/proc/{pid}/exe"])
            assert "sha256:" + checksum.decode().split()[0] == binary
            print("Verified", profile, container["name"], arch, manifest, binary)


if __name__ == "__main__":
    if not __debug__:
        raise SystemExit("Runtime verification requires assertions")
    verify()
