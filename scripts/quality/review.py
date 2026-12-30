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
    return result


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("base", type=Path)
    cli.add_argument("candidate", type=Path)
    args = cli.parse_args()
    result = changes(json.loads(args.base.read_text()), json.loads(args.candidate.read_text()))
    print(json.dumps(result, indent=2, sort_keys=True))
    if any(result["complexity"].values()):
        raise SystemExit("New or increased complexity above 30 requires review.")
