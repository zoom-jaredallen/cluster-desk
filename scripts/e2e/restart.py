"""Restart a dedicated Cluster Desk Deployment during an ISO transfer and verify a full retry."""
import http.client
import math
from pathlib import Path
import time

from media import file_digest, verify_prefix
from sandbox import Sandbox, parser, until


def interrupt(box, token, path, uid, iso):
    conn = http.client.HTTPConnection("127.0.0.1", box.port, timeout=60)
    try:
        conn.putrequest("POST", path + "/content")
        conn.putheader("Content-Length", str(iso.stat().st_size))
        conn.putheader("Authorization", "Bearer " + token)
        conn.putheader("X-ClusterDesk-Request", "1")
        conn.putheader("X-ClusterDesk-Disk-UID", uid)
        conn.putheader("Content-Type", "application/octet-stream")
        conn.endheaders()
        with iso.open("rb") as source:
            conn.send(source.read(4 << 20))
        time.sleep(2)
        deployment = "deployment/" + box.args.release
        box.kube("-n", box.args.app_namespace, "rollout", "restart", deployment)
        box.kube("-n", box.args.app_namespace, "rollout", "status", deployment, "--timeout=3m")
        try:
            response = conn.getresponse()
        except ConnectionError:
            return
        if response.status < 400:
            raise RuntimeError("truncated upload was accepted")
    finally:
        conn.close()


def run(box, args):
    size = args.iso.stat().st_size
    if size <= 4 << 20:
        raise ValueError("use an ISO larger than the 4 MiB interruption point")
    rules = [{"apiGroups": ["cdi.kubevirt.io"], "resources": ["datavolumes"], "verbs": ["get", "create"]},
             {"apiGroups": ["upload.cdi.kubevirt.io"], "resources": ["uploadtokenrequests"], "verbs": ["create"]}]
    with box.namespace() as ns:
        token = box.identity(ns, rules)
        api = f"/api/v1/namespaces/{ns}/uploads"
        path = api + "/interrupted"
        with box.forward():
            created = box.request(token, "POST", api, {"name": "interrupted", "format": "ISO",
                                  "storageClass": args.storage_class, "volumeMode": "Filesystem",
                                  "capacityGiB": math.ceil(size / (1 << 30))}, expected=201)
            uid = created["uid"]
            until(lambda: box.request(token, "GET", path)["phase"] == "UploadReady", args.timeout, "ready")
            interrupt(box, token, path, uid, args.iso)
        with box.forward():
            state = box.request(token, "GET", path)
            if state["uid"] != uid or state["phase"] == "Succeeded":
                raise RuntimeError("incorrect disk identity or completion after the interrupted upload")
            until(lambda: box.request(token, "GET", path)["phase"] == "UploadReady", args.timeout, "retry")
            with args.iso.open("rb") as source:
                box.request(token, "POST", path + "/content", source, expected=202, timeout=args.timeout,
                            headers={"X-ClusterDesk-Disk-UID": uid})
            until(lambda: box.request(token, "GET", path)["phase"] == "Succeeded", args.timeout, "completion")
            verify_prefix(box, args, ns, "interrupted", size, file_digest(args.iso))
            print("PASS interrupted transfer, recovery by UID, full retry and matching PVC digest")


if __name__ == "__main__":
    cli = parser(__doc__)
    cli.add_argument("--iso", type=Path, required=True)
    cli.add_argument("--storage-class", required=True, help="immediate-binding filesystem class")
    cli.add_argument("--verifier-image", default="busybox:1.36.1")
    cli.add_argument("--timeout", type=int, default=300)
    cli.set_defaults(block=False)
    args = cli.parse_args()
    run(Sandbox(args), args)
