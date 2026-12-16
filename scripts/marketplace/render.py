"""Repeat one reviewed, digest-pinned private Helm install in isolated containers.

The output is unsigned evidence. The operator reviews controller parity and the
actual effects separately. This tool has no Kubernetes client or signing key.
"""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import secrets
import tempfile


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def run_isolated(command, result):
    name = "cd-render-" + secrets.token_hex(12)
    cmd = command[:2] + ["--name", name, "--log-driver=none"] + command[2:]
    try:
        subprocess.run(cmd, check=True, stdout=result, stderr=subprocess.DEVNULL, timeout=30)
    except (subprocess.CalledProcessError, subprocess.TimeoutExpired):
        subprocess.run(["docker", "rm", "-f", name], stdout=subprocess.DEVNULL,
                       stderr=subprocess.DEVNULL, timeout=10, check=False)
        raise RuntimeError("isolated Helm render failed or timed out") from None


def render(args):
    chart = args.chart.read_bytes()
    values = args.values.read_bytes()
    if not 0 < len(chart) <= 512 * 1024 or digest(chart) != args.archive:
        raise ValueError("chart does not match the package")
    if not 0 < len(values) <= 65536 or not isinstance(json.loads(values), dict):
        raise ValueError("supply the exact planner values as JSON")
    caps = sorted(set(args.capabilities.read_text().splitlines()))
    if not {"v1/Service", "apps/v1/Deployment", "helm.cattle.io/v1/HelmChart"}.issubset(caps):
        raise ValueError("incomplete capability snapshot")
    if any(not re.fullmatch(r"[a-zA-Z0-9./-]{1,256}", cap) for cap in caps):
        raise ValueError("invalid capability")
    if not re.fullmatch(r"sha256:[a-f0-9]{64}", args.renderer):
        raise ValueError("use the reviewed local image ID")
    if not re.fullmatch(r"v1\.\d+\.\d+\+k3s\d+", args.kubernetes):
        raise ValueError("expected a K3s release")
    for name in (args.release, args.namespace):
        if not re.fullmatch(r"[a-z0-9](?:[-a-z0-9]*[a-z0-9])?", name):
            raise ValueError("invalid release or namespace")
    with tempfile.TemporaryDirectory() as tmp:
        path = Path(tmp) / "inputs"
        path.mkdir()
        path.chmod(0o755)
        for name, data in (("chart.tgz", chart), ("values.json", values)):
            (path / name).write_bytes(data)
            (path / name).chmod(0o444)
        run = ["docker", "run", "--pull=never", "--rm", "--network=none",
               "--read-only", "--user=65532:65532", "--cap-drop=ALL",
               "--security-opt=no-new-privileges", "--pids-limit=32",
               "--memory=192m", "--memory-swap=192m", "--cpus=1",
               "--mount", f"type=bind,src={path},dst=/inputs,readonly",
               "--env=HOME=/nonexistent", "--entrypoint=/helm", args.renderer,
               "template", args.release, "/inputs/chart.tgz", "--include-crds",
               "--namespace", args.namespace, "--values", "/inputs/values.json",
               "--kube-version", args.kubernetes, "--api-versions", ",".join(caps)]
        outputs = []
        for _ in range(2):
            with tempfile.TemporaryFile() as result:
                run_isolated(run, result)
                size = result.tell()
                if not 0 < size <= 4 * 1024 * 1024:
                    raise ValueError("empty or oversized render")
                result.seek(0)
                outputs.append(result.read())
    if outputs[0] != outputs[1]:
        raise ValueError("non-repeatable chart")
    with args.output.open("xb") as f:
        args.output.chmod(0o600)
        f.write(outputs[0])
    return {"renderer": args.renderer, "archive": args.archive, "values": digest(values),
            "release": args.release, "namespace": args.namespace,
            "renderDigest": digest(outputs[0]),
            "snapshot": {"kubernetes": args.kubernetes, "capabilities": digest(canonical(caps))}}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for flag in ("renderer", "archive", "kubernetes", "release", "namespace"):
        parser.add_argument("--" + flag, required=True)
    for flag in ("chart", "values", "capabilities", "output"):
        parser.add_argument("--" + flag, required=True, type=Path)
    print(canonical(render(parser.parse_args())).decode())
