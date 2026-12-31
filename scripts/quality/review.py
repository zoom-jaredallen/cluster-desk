"""List changes requiring review from two full scripts/quality/static.py reports."""
import argparse
from collections import Counter, defaultdict
import json
from pathlib import Path


def higher_scores(old, new):
    # Match repeated names by descending score, without credit for a rename.
    # Anonymous callbacks may move or swap ranks. Review these groups together.
    prior = defaultdict(list)
    for file, _, name, score in sorted(old, key=lambda row: row[3]):
        prior[file, name].append(score)
    changes = []
    for row in sorted(new, key=lambda row: -row[3]):
        file, _, name, score = row
        scores = prior[file, name]
        if score > 30 and (not scores or score > scores.pop()):
            changes.append(row)
    return sorted(changes)


def new_clones(old, new):
    remaining = Counter(row["sha256"] for row in old)
    result = []
    for row in new:
        key = row["sha256"]
        if remaining[key]:
            remaining[key] -= 1
        else:
            result.append(row)
    return result


def reachable(children):
    visited = set()
    pending = ["web/src/main.tsx"]
    while pending:
        source = pending.pop()
        if source not in visited:
            visited.add(source)
            pending.extend(children[source])
    return visited


def shell_imports(edges):
    """Separate initial modules from everything behind at least one lazy edge."""
    static = defaultdict(set)
    runtime = defaultdict(set)
    for source, target, kind in edges:
        if kind == "type":
            continue
        if kind == "static":
            static[source].add(target)
        elif kind != "dynamic":
            raise ValueError("unknown web import classification")
        runtime[source].add(target)
    eager = reachable(static)
    return eager, reachable(runtime) - eager


def changes(base, candidate):
    if base["tools"] != candidate["tools"] or any(
        base["G2"][k] != candidate["G2"][k] for k in ("minTokens", "minLines")
    ):
        raise ValueError("use identical analyzer versions and clone thresholds")
    result = {}
    for gate, key, label, compare in [("G2", "matches", "clones", new_clones),
                                      ("G3", "symbols", "complexity", higher_scores)]:
        before, after = base[gate][key], candidate[gate][key]
        if before.keys() != after.keys():
            raise ValueError("incomparable " + gate + " groups")
        result[label] = {group: compare(before[group], after[group]) for group in after}
    old, new = base["G8"], candidate["G8"]
    result["newCycles"] = sorted(set(new["summary"]["cycleMembers"])
                                 - set(old["summary"]["cycleMembers"]))
    _, previously_lazy = shell_imports(old["webImports"])
    eager, _ = shell_imports(new["webImports"])
    result["newlyEager"] = sorted(previously_lazy & eager)
    return result


def review_reasons(result):
    if any(result["complexity"].values()):
        yield "New or increased complexity above 30"
    if result["clones"].get("production"):
        yield "New production duplication"
    if result["newCycles"]:
        yield "New static import cycle members"
    if result["newlyEager"]:
        yield "Previously lazy modules in the initial shell"


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("base", type=Path)
    cli.add_argument("candidate", type=Path)
    args = cli.parse_args()
    result = changes(json.loads(args.base.read_text()), json.loads(args.candidate.read_text()))
    print(json.dumps(result, indent=2, sort_keys=True))
    reasons = list(review_reasons(result))
    if reasons:
        raise SystemExit("Review required. " + ", ".join(reasons) + ".")
