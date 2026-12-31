"""Compare expanded offline recipes. Live, packaging and published-release checks
are deliberately outside this manifest. No test commands are run in a dry run.
"""

import json
import os
from pathlib import Path
import re
import subprocess
import sys


def native_matrix(native):
    # Check the specific workflow shape we support. Fail closed on a new
    # expression or runner label until its architecture has been reviewed.
    pairs = re.findall(r"^          - arch: (\w+)\n            runner: (\S+)$", native, re.MULTILINE)
    if sorted(pairs) != [("amd64", "ubuntu-24.04"), ("arm64", "ubuntu-24.04-arm")]:
        raise ValueError("expected separate native AMD64 and ARM64 runners")
    if re.findall(r"^    runs-on: (.*)$", native, re.MULTILINE) != ["${{ matrix.runner }}"]:
        raise ValueError("native job must use the runner from the matrix")
    if re.findall(r"^ +ARCH: (.*)$", native, re.MULTILINE) != ["${{ matrix.arch }}"]:
        raise ValueError("native build must use the architecture from the matrix")
    command = 'docker buildx build --output type=cacheonly --platform "linux/$ARCH" --target test .'
    if native.splitlines().count("        run: " + command) != 1:
        raise ValueError("native Docker tests must run as a separate blocking command")


def recipes(targets):
    # Keep machine paths and the caller's parallelism out of the evidence.
    env = os.environ.copy()
    for key in ("MAKEFLAGS", "MAKELEVEL", "MFLAGS", "MAKEOVERRIDES"):
        env.pop(key, None)
    commands = subprocess.check_output(
        ["make", "--no-print-directory", "-n", "FRAMEWORK_PYTHON=python3", *targets],
        env=env, text=True,
    )
    return {
        line for line in commands.splitlines()
        if line and not line.startswith(("make ", "test -n ", "command -v "))
    }


def manifest():
    workflow = Path(".github/workflows/verify.yml").read_text()
    # Compare the portable targets wired to the two jobs, rather than a second
    # hand-maintained list of the individual tests each job should execute.
    # Only accept the checked-in job layout. Fail explicitly on unfamiliar
    # syntax so a job-level condition cannot hide an otherwise valid step.
    blocks = []
    for name in ("contracts", "native"):
        found = re.findall(rf"^  {name}:\n((?:    .*\n|\n)+)", workflow, re.MULTILINE)
        if len(found) != 1:
            raise ValueError(f"missing or ambiguous {name} job")
        if re.search(r"^    (?:if|continue-on-error):", found[0], re.MULTILINE):
            raise ValueError(f"{name} must run unconditionally and block failures")
        blocks.append(found[0])
    native = blocks[1]
    native_matrix(native)
    jobs = "\n".join(blocks)
    targets = re.findall(r"^        run: make (verify-[a-z-]+)$", jobs, re.MULTILINE)
    for step in re.split(r"^      - ", jobs, flags=re.MULTILINE):
        if "run: make verify-" in step or "--target test ." in step:
            if re.search(r"^ *(?:if|continue-on-error):", step, re.MULTILINE):
                raise ValueError("offline verification must be unconditional and blocking")
    if not targets or "--target test ." not in jobs:
        raise ValueError("missing shared Make targets or native Docker test stage")
    ci = recipes(targets)
    # Native jobs run the same Go race and web unit commands inside Docker.
    docker = Path("Dockerfile").read_text()
    stage = docker.split("FROM build AS test\n", 1)[1].split("\nFROM ", 1)[0]
    if not re.search(r"^RUN apk add .*\bpython3\b", stage.split("RUN go test", 1)[0], re.MULTILINE):
        raise ValueError("native TestInstallerProtocol requires python3 in the test stage")
    ci.update(re.findall(r"^RUN (.*go test -race .*)$", stage, re.MULTILINE))
    if "RUN npm test && npm run build:ui" in docker.split("FROM build AS test", 1)[0]:
        ci.add("cd web && npm test")
    return {"local": sorted(recipes(["verify-development"])), "ci": sorted(ci)}


if __name__ == "__main__":
    try:
        report = manifest()
        print(json.dumps(report, indent=2))
        difference = set(report["ci"]) ^ set(report["local"])
        if difference:
            sys.exit("Offline check drift: " + ", ".join(sorted(difference)))
    except (OSError, IndexError, ValueError, subprocess.CalledProcessError) as error:
        sys.exit(f"Cannot determine offline suites: {error}")
