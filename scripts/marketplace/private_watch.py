"""Consume trusted scheduled checks off-cluster. No public publication or application client."""

import fcntl
import json
import os
import re
import subprocess
import sys
import tempfile
from datetime import UTC, datetime, timedelta
from functools import partial
from pathlib import Path

from render import canonical, digest, unique

REPO = "zoom-jaredallen/cluster-desk-apps"
PILOTS = ("headlamp", "stirling-pdf", "jellyfin")
LABS = ("pi5", "kubelab")
POLICY = {"target": "lab", "automaticUpgrades": False, "stable": False}


def check(condition, message):
    if not condition:
        raise ValueError(message)


def read(path):
    return json.loads(path.read_bytes(), object_pairs_hook=unique)


def validate_policy(policy):
    check(
        canonical(policy) == canonical(POLICY),
        "only private, manual installation policy allowed",
    )


def evidence_key(record):
    # The signed v1 envelope remains root-bound. Only re-use its exact inner evidence.
    return digest(
        canonical(
            {k: v for k, v in record.items() if k not in ("rootDigest", "rootRevision")}
        )
    )


def semver(v):
    check(
        re.fullmatch(r"(?:0|[1-9][0-9]{0,8})(?:\.(?:0|[1-9][0-9]{0,8})){2}", v),
        "not stable",
    )
    return tuple(map(int, v.split(".")))


def authorize(row, run, jobs, revision, now):
    old, new = semver(row["base"]), semver(row["version"])
    check(
        row["state"] == "candidate"
        and row["app"] in PILOTS
        and old < new
        and old[0] == new[0]
        and re.fullmatch("sha256:[a-f0-9]{64}", row["proof"]),
        "out of scope",
    )
    check(
        run["repository"]["full_name"] == REPO
        and run["head_sha"] == revision
        and run["head_branch"] == "main"
        and run["path"] == ".github/workflows/helm-watch.yml"
        and run["event"] == "schedule"
        and run["conclusion"] == "success"
        and run["run_attempt"] == 1
        and timedelta()
        <= now - datetime.fromisoformat(run["created_at"])
        < timedelta(hours=30),
        "untrusted or expired workflow",
    )
    for arch in ("amd64", "arm64"):
        name = f"verify {row['app']} {arch} {row['proof'][7:]}"
        matching = [j for j in jobs if j["name"] == name]
        check(
            len(matching) == 1
            and matching[0]["conclusion"] == "success"
            and matching[0]["run_id"] == run["id"]
            and matching[0]["run_attempt"] == 1
            and matching[0]["head_sha"] == revision,
            "missing native evidence for " + arch,
        )


def promote(row, run, jobs, revision, now, publish):
    authorize(row, run, jobs, revision, now)
    return publish()


def gh(path):
    return json.loads(
        subprocess.check_output(
            ["gh", "api", "--hostname", "github.com", "repos/" + REPO + "/" + path],
            timeout=45,
        ),
        object_pairs_hook=unique,
    )


def cycle(home):
    validate_policy(read(home / "policy.json"))
    revision = (home / "revision").read_text().strip()
    check(gh("commits/main")["sha"] == revision, "catalog changed, review consumer pin")
    runs = gh(
        "actions/workflows/helm-watch.yml/runs?branch=main&event=schedule&per_page=1"
    )["workflow_runs"]
    if not runs:
        print("Waiting for first scheduled run. Dispatch and rehearsal cannot promote.")
        return
    run = runs[0]
    jobs = gh(f"actions/runs/{int(run['id'])}/attempts/1/jobs?per_page=100")["jobs"]
    sys.path.insert(0, str(home / "catalog/scripts"))
    from private_snapshot import deliver
    from watch import prepare

    failed = []
    for app in PILOTS:
        try:
            with tempfile.TemporaryDirectory(dir=home) as folder:
                directory = Path(folder)
                row = prepare(app, directory)
                print(run["id"], app, row["version"], row["state"], flush=True)
                if row["state"] == "current":
                    continue
                for lab in LABS:
                    promote(
                        row,
                        run,
                        jobs,
                        revision,
                        datetime.now(UTC),
                        partial(deliver, home, lab, row, directory, run["id"]),
                    )
        except Exception as err:  # noqa: BLE001 - isolate each feed and fail the cycle below
            print(app, "held", type(err).__name__, flush=True)
            failed.append(app)
    check(not failed, "held for review or retry: " + ",".join(failed))


if __name__ == "__main__":
    os.umask(0o077)
    home = Path(__file__).resolve().parent
    with (home / "watch.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        print(datetime.now(UTC).isoformat(), flush=True)
        cycle(home)
