"""Convert measured application checks on stdin into a ConfigMap data patch."""

import json
import re
import sys


def measure(before, after, at, source, checks):
    if not re.fullmatch("[a-f0-9]{64}", before) or before != after:
        raise ValueError("Interface changed or has no matching rollout")
    if (
        type(at) is not int
        or at <= 0
        or not source.strip()
        or not source.isprintable()
        or len(source.encode()) > 96
    ):
        raise ValueError("Supply the measurement time and a short source name")
    counts = dict(allowed=0, denied=0, replies=0, unexpected=0)
    for check in checks:
        expected, observed = check.get("expected"), check.get("observed")
        if type(expected) is not bool or type(observed) is not bool:
            raise ValueError("Incomplete measurement")
        counts["allowed" if expected else "denied"] += 1
        if observed:
            counts["replies" if expected else "unexpected"] += 1
    if not counts["allowed"] or not counts["denied"]:
        raise ValueError("Include both expected replies and expected denials")
    return dict(observation=before, at=at, source=source, **counts)


if __name__ == "__main__":
    report = measure(**json.load(sys.stdin))
    print(json.dumps({"data": {report["observation"]: json.dumps(report)}}))
