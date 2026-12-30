"""G9. Read successful main pushes on request. Keep only timings and cache status."""
from datetime import datetime
import json
import statistics
import subprocess


def sample(run, jobs):
    job, = [j for j in jobs if j["name"] == "contracts"]
    if job["labels"] != ["ubuntu-24.04"]:
        raise ValueError("runner changed, split the comparison")
    ui, = [s for s in job["steps"] if s["name"] == "Test UI in Chromium"]

    def seconds(item):
        start, end = (datetime.fromisoformat(item[k]) for k in ("started_at", "completed_at"))
        if item["conclusion"] != "success" or end <= start:
            raise ValueError("incomplete job or step")
        return int((end - start).total_seconds())

    return dict(id=run["databaseId"], revision=run["headSha"], attempt=run["attempt"],
                contracts_seconds=seconds(job), ui_seconds=seconds(ui))


def github(*args):
    return json.loads(subprocess.check_output(["gh", *args]))


def cache_status(data):
    if b"Cache restored from key: setup-go-" in data:
        return "restored"
    if b"Cache not found for input keys: setup-go-" in data:
        return "miss"
    return "unknown"


def history():
    runs = github("run", "list", "--workflow", "verify.yml", "--branch", "main", "--event",
                  "push", "--status", "success", "--limit", "10", "--json", "databaseId,attempt,headSha")
    if len({r["databaseId"] for r in runs}) != 10:
        raise ValueError("ten distinct successful runs required")
    values = []
    for run in runs:
        path = "repos/{owner}/{repo}/actions/runs/%s/attempts/%s/jobs" % (run["databaseId"], run["attempt"])
        jobs = github("api", path)["jobs"]
        row = sample(run, jobs)
        job = next(j for j in jobs if j["name"] == "contracts")
        # Never write job logs to disk, terminal or the report. Logs can expire.
        result = subprocess.run(["gh", "api", "--allow-escape-sequences",
                                 "repos/{owner}/{repo}/actions/jobs/%s/logs" % job["id"]],
                                capture_output=True)
        row["go_cache"] = cache_status(result.stdout) if result.returncode == 0 else "unavailable"
        values.append(row)
    return dict(workflow="verify.yml", event="push", branch="main", runner="ubuntu-24.04",
                samples=values,
                median_seconds={k: statistics.median(v[k] for v in values)
                                for k in ("contracts_seconds", "ui_seconds")})


if __name__ == "__main__":
    print(json.dumps(history(), indent=2))
