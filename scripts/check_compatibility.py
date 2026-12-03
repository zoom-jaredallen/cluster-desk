#!/usr/bin/env python3
"""Compare the working REST contract with a published commit or an explicit Git ref."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

SPEC = "api/openapi.json"
VERSION = re.compile(r"v[0-9]+\.[0-9]+\.[0-9]+(?:[.-][0-9A-Za-z.-]+)?")


def pages(path, field):
    output = subprocess.check_output(
        ["gh", "api", "--paginate", "--slurp", f"repos/{{owner}}/{{repo}}/actions/{path}"]
    )
    return [item for page in json.loads(output) for item in page[field]]


def published(run):
    jobs = pages(f"runs/{run['id']}/jobs?per_page=100", "jobs")
    return any(job["name"] == "publish" and job["conclusion"] == "success" for job in jobs)


def previous_release(runs, current_ref, was_published=published):
    # The workflow publishes images and archives without creating GitHub Release objects.
    # A branch with the same name as a release tag skips its publish job.
    for run in sorted(runs, key=lambda item: item["updated_at"], reverse=True):
        tag = run["head_branch"] or ""
        if run["conclusion"] != "success" or run["event"] not in ("push", "workflow_dispatch"):
            continue
        if VERSION.fullmatch(tag) and current_ref != "refs/tags/" + tag and was_published(run):
            return tag, run["head_sha"]
    return None


def compare(base, current):
    return subprocess.run(
        ["oasdiff", "breaking", "--allow-external-refs=false", "--fail-on", "ERR", base, current],
        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
    )


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--base", help="Explicit baseline Git revision for an offline comparison")
    args = cli.parse_args()
    ref = args.base
    if not ref:
        runs = pages("workflows/verify.yml/runs?status=success&per_page=100", "workflow_runs")
        baseline = previous_release(runs, os.getenv("GITHUB_REF", ""))
        if baseline is None:
            sys.exit("No previous published workflow run found. Restore a known release baseline before shipping.")
        tag, ref = baseline
        print(f"Previous published release {tag} ({ref})", flush=True)
    # Read the actual published commit even if a tag has subsequently moved.
    with tempfile.TemporaryDirectory() as directory:
        base = Path(directory) / "published.json"
        base.write_bytes(subprocess.check_output(["git", "show", f"{ref}:{SPEC}"]))
        print(f"Checking {SPEC} against {ref}. Keep existing clients compatible or version the changed operation.", flush=True)
        result = compare(base, SPEC)
        print(result.stdout, end="")
        return result.returncode


if __name__ == "__main__":
    sys.exit(main())
