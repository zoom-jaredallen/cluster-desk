"""Verify NoCloud hostname and public-key login on a fresh, disposable Linux guest."""
from pathlib import Path
import shlex
import subprocess
import tempfile
import time

from media import bind_upload
from sandbox import Sandbox, parser, until


def login(box, ns, key, user, hostname, timeout):
    # A fresh KubeVirt stream per attempt also works when the guest NIC comes
    # up after the VM reports Ready. No host port or cluster service is exposed.
    proxy = shlex.join(["virtctl", "--kubeconfig", str(box.args.kubeconfig), "-n", ns,
                        "port-forward", "--stdio", "vmi/guest", "22"])
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        result = subprocess.run([
            "ssh", "-F", "/dev/null", "-i", str(key), "-o", "ProxyCommand=" + proxy,
            "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "BatchMode=yes",
            "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=2",
            "-o", "StrictHostKeyChecking=accept-new",
            "-o", "UserKnownHostsFile=" + str(key.parent / "known_hosts"),
            "-l", user, hostname, "hostname; uname -m; cloud-init status --wait"],
            text=True, capture_output=True, timeout=timeout)
        if result.returncode == 0:
            lines = result.stdout.splitlines()
            expected = {"amd64": "x86_64", "arm64": "aarch64"}[box.args.arch]
            if lines[:2] != [hostname, expected] or "status: done" not in lines:
                raise RuntimeError("unexpected guest hostname, architecture or cloud-init status: " + str(lines[:3]))
            print("PASS public-key login, hostname, native architecture and cloud-init completion")
            return
        if "Permission denied" in result.stderr:
            raise RuntimeError("the configured guest public key was refused")
        if result.stdout:
            raise RuntimeError("guest cloud-init did not finish cleanly: " + result.stdout[:250])
        print("Waiting for guest SSH", result.stderr.strip().splitlines()[-1:] or ["no response"], flush=True)
        time.sleep(5)
    raise RuntimeError("guest login did not become ready")


def run(args):
    box = Sandbox(args)
    placement = None
    if args.placement_node:
        local = Sandbox(args)
        local.port = args.placement_port
        placement = local.request(None, "GET", "/api/v1/placement/nodes/" + args.placement_node)
        if placement["architecture"] != args.arch:
            raise ValueError("placement architecture mismatch")
    rules = [{"apiGroups": [group], "resources": resources, "verbs": verbs}
             for group, resources, verbs in [
                 ("cdi.kubevirt.io", ["datavolumes"], ["get", "create"]),
                 ("upload.cdi.kubevirt.io", ["uploadtokenrequests"], ["create"]),
                 ("kubevirt.io", ["virtualmachines"], ["get", "create"]),
                 ("subresources.kubevirt.io", ["virtualmachines/start", "virtualmachines/stop"], ["update"])]]
    with tempfile.TemporaryDirectory() as directory, box.forward(), box.namespace() as ns:
        key = Path(directory) / "guest"
        subprocess.run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", str(key)], check=True)
        token = box.identity(ns, rules)
        root = "/api/v1/namespaces/" + ns
        disk = box.request(token, "POST", root + "/uploads",
                           dict(name="boot", format="QCOW2", storageClass=args.storage_class,
                                capacityGiB=args.capacity, volumeMode="Filesystem"), expected=201)
        path = root + "/uploads/boot"
        phase = lambda: box.request(token, "GET", path)["phase"]
        if placement:
            until(lambda: phase() in ("WaitForFirstConsumer", "UploadReady"), args.timeout, "binding")
            if phase() == "WaitForFirstConsumer":
                bind_upload(local, placement, path + "/bind", disk["uid"])
        until(lambda: phase() == "UploadReady", args.timeout, "upload")
        with args.image.open("rb") as image:
            box.request(token, "POST", path + "/content", image, expected=202, timeout=args.timeout,
                        headers={"X-ClusterDesk-Disk-UID": disk["uid"]})
        until(lambda: phase() == "Succeeded", args.timeout, "import")
        hostname = "desk-" + args.arch
        create = dict(name="guest", architecture=args.arch, cpu=1, memoryGiB=1, disk="boot",
                      expectedDiskUID=disk["uid"], hostname=hostname,
                      sshPublicKey=key.with_suffix(".pub").read_text().strip())
        if placement:
            local.request(None, "POST", root + "/vms", dict(create, placement=placement), expected=201)
        else:
            box.request(token, "POST", root + "/vms", create, expected=201)
        vm = root + "/vms/guest"
        box.request(token, "POST", vm + "/start", expected=202)
        until(lambda: box.kube("-n", ns, "get", "vm/guest", "-o", "jsonpath={.status.ready}") == "true",
              args.timeout, "guest readiness")
        login(box, ns, key, args.user, hostname, args.timeout)
        box.request(token, "POST", vm + "/stop", expected=202)


if __name__ == "__main__":
    cli = parser(__doc__)
    cli.add_argument("--arch", choices=["amd64", "arm64"], required=True)
    cli.add_argument("--image", required=True, type=Path)
    cli.add_argument("--user", required=True)
    cli.add_argument("--storage-class", required=True)
    cli.add_argument("--capacity", type=int, default=4)
    cli.add_argument("--timeout", type=int, default=360)
    cli.add_argument("--placement-node")
    cli.add_argument("--placement-port", type=int)
    args = cli.parse_args()
    if bool(args.placement_node) != bool(args.placement_port):
        cli.error("supply both placement options together")
    run(args)
