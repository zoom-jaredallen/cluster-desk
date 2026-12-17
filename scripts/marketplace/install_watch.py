"""Register the frozen, privately provisioned consumer for the signed-in macOS user."""

import os
import plistlib
import subprocess
from pathlib import Path

from private_watch import LABS, check, read, validate_policy

LABEL = "local.clusterdesk.helm-watch"


def install(home):
    validate_policy(read(home / "policy.json"))
    check(
        home.stat().st_mode & 0o077 == 0 and home.owner() == Path.home().owner(),
        "unsafe consumer directory",
    )
    for name in (
        "py/bin/python",
        "helm",
        "deskapp",
        "pi",
        "private_watch.py",
        "private_snapshot.py",
        "private_delivery.py",
        "prepare.py",
        "render.py",
        "revision",
        "trust",
        "catalog/scripts/watch.py",
    ):
        check((home / name).is_file(), "missing private prerequisite " + name)
    for lab in LABS:
        current = home / lab / str(int((home / lab / "current").read_text()))
        check(
            (home / lab / "route").is_file()
            and (current / "maps.json").is_file()
            and (current / "mount.json").is_file(),
            "missing reviewed baseline",
        )
    path = Path.home() / "Library/LaunchAgents" / (LABEL + ".plist")
    target = "gui/" + str(os.getuid())
    job = {
        "Label": LABEL,
        "RunAtLoad": True,
        "StartInterval": 10800,
        "WorkingDirectory": str(home),
        "ProcessType": "Background",
        "EnvironmentVariables": {
            "PATH": str(home) + ":/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin",
            "TMPDIR": str(home / "tmp"),
        },
        "ProgramArguments": [
            str(home / "py/bin/python"),
            "-B",
            str(home / "private_watch.py"),
        ],
        "StandardOutPath": str(home / "checks.log"),
        "StandardErrorPath": str(home / "errors.log"),
    }
    (home / "tmp").mkdir(mode=0o700, exist_ok=True)
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("xb") as stream:
        plistlib.dump(job, stream)
    subprocess.run(["launchctl", "bootstrap", target, path], check=True)


if __name__ == "__main__":
    os.umask(0o077)
    install(Path.home() / ".config/cluster-desk/helm-watch")
