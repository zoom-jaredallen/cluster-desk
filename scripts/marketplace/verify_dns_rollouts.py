"""Verify the two pod watches from one direct ExternalDNS Pi gate."""

import argparse
from pathlib import Path


def verify(events, profile):
    # Recreate produces a new pod at rotation and again at UniFi rollback.
    expected = {"qaaws": 2, "qaunifi": 3}[profile]
    containers = {"external-dns"}
    if profile == "qaunifi":
        containers.add("webhook")
    seen = set()
    # An already stopped pod can still be visible when its replacement
    # is added. Track readiness separately from API object deletion.
    live = set()
    ready = set()
    became_ready = set()
    for line in events:
        event, pod, *states = line.split()
        if event == "ADDED":
            if pod in seen:
                raise ValueError("Repeated watch event")
            seen.add(pod)
            live.add(pod)
        if event not in ("ADDED", "MODIFIED", "DELETED") or pod not in live:
            raise ValueError("Missing pod event or invalid watch")
        current = set()
        for state in states:
            name, value = state.split("=")
            restarts, status = value.split(":")
            if name not in containers or status not in ("true", "false"):
                raise ValueError("Unexpected container status")
            if restarts != "0":
                raise ValueError(f"{profile} {name} restarted")
            if status == "true":
                current.add(name)
        ready.discard(pod)
        if event == "DELETED":
            if pod not in became_ready:
                raise ValueError("Pod removed before all containers were ready")
            live.remove(pod)
        elif current == containers:
            if ready:
                raise ValueError("Overlapping ready pods")
            ready.add(pod)
            became_ready.add(pod)
    if live or len(seen) != expected:
        raise ValueError(f"Incomplete {profile} rollout history")
    return len(seen)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    directory = parser.parse_args().directory
    for profile in ("qaunifi", "qaaws"):
        with (directory / (profile + ".pods")).open() as events:
            print(profile, verify(events, profile), "ready pods, zero restarts")
