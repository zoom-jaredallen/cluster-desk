"""Send a sparse, padded 8 GiB ISO through the deployed service and compare PVC bytes."""
from pathlib import Path
import shutil
import tempfile

from media import file_digest, upload
from sandbox import Sandbox, ingress_options, parser


def main():
    cli = parser(__doc__)
    ingress_options(cli)
    cli.add_argument("--iso", type=Path, required=True)
    cli.add_argument("--storage-class", required=True)
    cli.add_argument("--verifier-image", default="busybox:1.36.1")
    cli.add_argument("--timeout", type=int, default=1200)
    cli.set_defaults(block=False, placement_node=None)
    args = cli.parse_args()
    box = Sandbox(args)
    size = 8 << 30
    if not 0 < args.iso.stat().st_size <= size:
        cli.error("Choose an ISO no larger than 8 GiB")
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
            upload(box, args, token, namespace, image, "large", "ISO", size, digest)


if __name__ == "__main__":
    main()
