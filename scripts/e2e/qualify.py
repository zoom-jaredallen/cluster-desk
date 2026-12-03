"""Run the native Cluster Desk regression suite on a disposable lab context."""

import re
import subprocess
import sys
from pathlib import Path

from sandbox import parser


def options():
    cli = parser(__doc__)
    cli.add_argument("--arch", choices=["arm64", "amd64"], required=True)
    cli.add_argument("--local-port", type=int, required=True, help="Loopback write profile on the same lab")
    cli.add_argument(
        "--storage-class", required=True, help="Immediate filesystem CSI class supporting snapshots"
    )
    cli.add_argument("--guest-storage-class", help="Optional alternative for guest disks")
    cli.add_argument("--node", help="Reviewed placement for guest disks on delayed-binding storage")
    cli.add_argument(
        "--migrate", action="store_true", help="Also exercise live migration on a multi-host architecture"
    )
    cli.add_argument("--qcow2", required=True, type=Path)
    cli.add_argument("--raw-sha256", required=True, help="SHA-256 of the independently expanded image")
    cli.add_argument("--iso", required=True, type=Path)
    cli.add_argument("--boot-cycles", type=int, default=3)
    return cli


def commands(args):
    common = [
        "--kubeconfig",
        str(args.kubeconfig),
        "--app-namespace",
        args.app_namespace,
        "--release",
        args.release,
    ]
    arch = ["--arch", args.arch]
    shared = ["--storage-class", args.storage_class]
    guest = ["--storage-class", args.guest_storage_class or args.storage_class]
    iso = ["--iso", str(args.iso)]
    port = str(args.local_port)
    yield "rbac", common
    yield "networks", common + arch
    yield "recovery", common + arch + shared
    yield "discard", common + guest
    yield "vm_management", common + arch + shared + iso
    live = common + arch + guest + ["--local-port", port, "--service", "--hotplug"]
    if args.node:
        live += ["--node", args.node]
    if args.migrate:
        live += ["--migrate"]
    yield "advanced", live
    media = (
        common
        + guest
        + iso
        + [
            "--qcow2",
            str(args.qcow2),
            "--raw-sha256",
            args.raw_sha256,
            "--boot-arch",
            args.arch,
            "--boot-cycles",
            str(args.boot_cycles),
            "--first-boot-hostname",
            "desk-" + args.arch,
        ]
    )
    if args.node:
        media += ["--placement-node", args.node, "--placement-port", port]
    yield "media", media


def main():
    cli = options()
    args = cli.parse_args()
    for file in (args.kubeconfig, args.qcow2, args.iso):
        if not file.is_file():
            cli.error(f"Missing input {file}")
    if args.migrate and args.node:
        cli.error("Use shared storage and omit --node for migration")
    if not re.fullmatch("[0-9a-f]{64}", args.raw_sha256):
        cli.error("Use the lowercase SHA-256 digest of the expanded disk")
    if args.boot_cycles < 1:
        cli.error("Use a positive boot count")
    failed = []
    for name, argv in commands(args):
        print(f"\nRunning {name} on {args.arch}", flush=True)
        script = Path(__file__).with_name(name + ".py")
        result = subprocess.run([sys.executable, "-Bu", str(script), *argv], check=False)
        if result.returncode:
            failed.append(name)
    if failed:
        raise SystemExit("Failed checks include " + ", ".join(failed))
    print("All selected checks passed")


if __name__ == "__main__":
    main()
