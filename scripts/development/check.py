"""Offline consistency checks. SDK provenance and model availability need human review."""

import json
import os
import re
import subprocess
import sys
import tomllib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
ROLES = {
    "desk_" + role
    for role in ("architect", "lead", "feature", "ui", "qa", "reviewer", "release")
}


def agent(name, config):
    for key in ("name", "description", "model", "developer_instructions"):
        value = config.get(key)
        if not isinstance(value, str) or not value.strip():
            raise ValueError(f"{name}: missing {key}")
    if config["name"] != name:
        raise ValueError(f"{name}: filename and role name disagree")
    if config.get("model_reasoning_effort") not in {
        "low",
        "medium",
        "high",
        "xhigh",
        "max",
        "ultra",
    }:
        raise ValueError(f"{name}: invalid model_reasoning_effort")


def handbook_roles(text, profiles):
    """Match the human routing table against the actual Codex defaults."""
    documented = {}
    for name, model, effort in re.findall(
        r"^\| (desk_\w+) \| `([^`]+)` \| `([^`]+)` \|", text, re.MULTILINE
    ):
        if name in documented:
            raise ValueError(f"Duplicate handbook role: {name}")
        documented[name] = (model, effort)
    for name in sorted(set(profiles) | set(documented)):
        profile = profiles.get(name)
        if not profile or documented.get(name) != (
            profile["model"],
            profile["model_reasoning_effort"],
        ):
            raise ValueError(
                f"Reconcile the handbook and .codex/agents profile for {name}"
            )


def coverage(required, registered):
    if required != registered:
        raise ValueError(
            f"Update docs/development/clients.md. Missing {sorted(required - registered)}, "
            f"obsolete {sorted(registered - required)}"
        )


def register(text):
    rows = text.split("## Direct module register\n", 1)
    if len(rows) != 2:
        raise ValueError("Missing direct module register")
    modules = set()
    for line in rows[1].splitlines():
        if not line.startswith("| `"):
            continue
        match = re.fullmatch(r"\| `([^`]+)` \| (.+) \|", line)
        if not match or not match[2].strip() or match[1] in modules:
            raise ValueError(f"Malformed or duplicate dependency row: {line}")
        modules.add(match[1])
    return modules


def direct_modules(root=ROOT):
    files = subprocess.check_output(
        [
            "git",
            "ls-files",
            "-z",
            "--cached",
            "--others",
            "--exclude-standard",
            "--",
            "go.mod",
            ":(glob)**/go.mod",
        ],
        cwd=root,
        text=True,
    )
    modules = set()
    for name in filter(None, files.split("\0")):
        # Parsing a module file needs no toolchain download or cluster credentials.
        raw = subprocess.check_output(
            ["go", "mod", "edit", "-json", str(root / name)],
            cwd=root,
            env=dict(os.environ, GOTOOLCHAIN="local", GOWORK="off"),
        )
        modules.update(
            row["Path"]
            for row in json.loads(raw).get("Require") or []
            if not row.get("Indirect")
        )
    return modules


def main():
    roles = {}
    for path in (ROOT / ".codex/agents").glob("*.toml"):
        profile = tomllib.loads(path.read_text())
        agent(path.stem, profile)
        roles[path.stem] = profile
    if ROLES - roles.keys():
        raise ValueError(f"Missing roles: {sorted(ROLES - roles.keys())}")
    modules = direct_modules()
    docs = ROOT / "docs/development"
    handbook_roles((docs / "README.md").read_text(), roles)
    coverage(modules, register((docs / "clients.md").read_text()))
    for path in [
        ROOT / name for name in ("AGENTS.md", "PRODUCT.md", "DESIGN.md")
    ] + list(docs.glob("*.md")):
        for link in re.findall(r"\]\(([^) ]+)\)", path.read_text()):
            target = link.split("#", 1)[0]
            if target and "://" not in target and not (path.parent / target).exists():
                raise ValueError(f"{path.name}: broken local link {target}")
    print(
        f"Checked {len(roles)} agent profiles, {len(modules)} direct Go modules and handbook links."
    )


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        sys.exit(str(exc))
