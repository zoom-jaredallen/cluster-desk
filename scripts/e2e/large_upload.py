"""Send a sparse, padded ISO through the deployed service and compare PVC bytes."""
from pathlib import Path
import shutil
import tempfile

from media import file_digest, upload
from sandbox import Sandbox, ingress_options, parser


def interrupt(box, token, state, uid, image, length, timeout):
    size = image.stat().st_size
    if not uid or not 0 < length < size:
        raise ValueError("choose a nonempty prefix shorter than the image and a known disk")
    headers = {"Content-Type": "application/octet-stream", "Content-Length": str(size),
               "X-ClusterDesk-Request": "1", "X-ClusterDesk-Disk-UID": uid}
    if token:
        headers["Authorization"] = "Bearer " + token
    conn = box.connection(timeout)
    try:
        conn.request("POST", state + "/content", None, headers)
        with image.open("rb") as stream:
            remaining = length
            while remaining:
                block = stream.read(min(remaining, 1 << 20))
                if not block:
                    raise RuntimeError("fixture truncated")
                conn.send(block)
                remaining -= len(block)
    finally:
        conn.close()
    print("Disconnected after", length, "bytes", flush=True)


def main():
    cli = parser(__doc__)
    ingress_options(cli)
    cli.add_argument("--iso", type=Path, required=True)
    cli.add_argument("--storage-class", required=True)
    cli.add_argument("--verifier-image", default="busybox:1.36.1")
    cli.add_argument("--timeout", type=int, default=1200)
    cli.add_argument("--size-gib", type=int, choices=range(1, 9), default=8)
    cli.add_argument("--interrupt-after-mib", type=int, help="disconnect once, then retry from byte zero")
    cli.set_defaults(block=False, placement_node=None)
    args = cli.parse_args()
    box = Sandbox(args)
    size = args.size_gib << 30
    if args.interrupt_after_mib is not None and not 0 < args.interrupt_after_mib < args.size_gib * 1024:
        cli.error("choose a positive interruption offset smaller than the padded image")
    if not 0 < args.iso.stat().st_size <= size:
        cli.error("Choose an ISO no larger than the padded image")
    storage = box.kube("get", "storageclass", args.storage_class, "-o", "jsonpath={.reclaimPolicy}")
    if storage != "Delete":
        cli.error("Use a disposable Delete-policy class for the large fixture")
    with tempfile.TemporaryDirectory() as directory:
        image = Path(directory) / "large.iso"
        shutil.copyfile(args.iso, image)
        with image.open("r+b") as stream:
            stream.truncate(size)
        digest = file_digest(image)
        print("Source SHA256", digest, flush=True)
        with box.namespace() as namespace, box.forward():
            token = box.identity(namespace, [
                {"apiGroups": ["cdi.kubevirt.io"], "resources": ["datavolumes"], "verbs": ["create", "get"]},
                {"apiGroups": ["upload.cdi.kubevirt.io"], "resources": ["uploadtokenrequests"], "verbs": ["create"]},
            ])
            def disconnect(state, uid):
                interrupt(box, token, state, uid, image, args.interrupt_after_mib << 20, args.timeout)

            upload(box, args, token, namespace, image, "large", "ISO", size, digest,
                   before_transfer=disconnect if args.interrupt_after_mib else None)


if __name__ == "__main__":
    main()
