"""Produce a new, paired private catalog and grant mount from a verified private baseline."""

import base64
import copy
import json
import os
import shutil
import subprocess
import tempfile
from argparse import Namespace
from pathlib import Path

from prepare import prepare
from private_watch import LABS, PILOTS, check, evidence_key, read, semver
from render import canonical, digest, render, unique

INSTALLER = "docker.io/rancher/klipper-helm@sha256:e2289066485f0bd74730401d3fbd91f6918c5e5bd100943aa743b6f39dfc3019"


def b64(data):
    return base64.b64encode(data).decode()


def decode(text):
    return base64.b64decode(text, validate=True)


def obj(data):
    return json.loads(data, object_pairs_hook=unique)


def pack(home, source, row, version):
    app = row["app"]
    base = home / "catalog/applications" / app
    spec = read(base / "template.yaml")
    scenario = read(base / "scenario.json")
    lock = read(base / "chart.lock.json")
    check(
        scenario["policy"]["packageDigest"] == digest(canonical(spec))
        and digest((source / "new.tgz").read_bytes()) == row["archive"],
        "source changed",
    )
    spec["metadata"]["version"] = version
    spec["spec"]["distribution"].update(
        version=row["version"], archiveDigest=row["archive"]
    )
    scenario["policy"]["packageDigest"] = digest(canonical(spec))
    lock["archiveDigest"] = row["archive"]
    with tempfile.TemporaryDirectory(dir=home) as tmp:
        work = Path(tmp) / "source"
        work.mkdir()
        for name, value in (
            ("template.yaml", spec),
            ("chart.lock.json", lock),
            ("scenario.json", scenario),
        ):
            (work / name).write_bytes(canonical(value))
        shutil.copyfile(base / "README.md", work / "README.md")
        shutil.copyfile(source / "new.tgz", work / "chart.tgz")
        outputs = []
        for i in range(2):
            target = Path(tmp) / str(i)
            subprocess.run(
                [home / "deskapp", "application", "pack", work, target],
                check=True,
                stdout=subprocess.DEVNULL,
                timeout=75,
            )
            outputs.append(target.read_bytes())
        check(
            outputs[0] == outputs[1]
            and obj(outputs[0])["simulation"]["status"] == "eligible",
            "developer kit disagrees",
        )
        return outputs[0]


def keys(home, lab):
    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

    def load(name):
        path = home.parent / "rc65-lab" / name
        check(
            not path.is_symlink() and path.stat().st_mode & 0o077 == 0,
            "insecure key file",
        )
        return Ed25519PrivateKey.from_private_bytes(path.read_bytes())

    publisher = load("publisher")
    signer = load(lab)
    trust = read(home / "trust")
    (rule,) = trust["grants"]
    check(
        not trust["revoked"]
        and rule["repository"] == "lab"
        and rule["publisher"] == "cluster-desk-lab"
        and decode(rule["publicKey"]) == publisher.public_key().public_bytes_raw()
        and signer.public_key().public_bytes_raw().hex()
        == (home / (lab + ".public")).read_text().strip(),
        "wrong trust anchors",
    )
    return publisher, signer


def expected_grants(listings, cards):
    # Local blocks are signed per lab. An application can move from a
    # Flux-only profile to K3s without changing the lab verification code.
    names = {item["id"] for item in listings}
    available = {card["id"] for card in cards if not card.get("blocked")}
    check(
        len(names) == len(listings) == len(cards)
        and names == {card["id"] for card in cards}
        and "plex" not in available,
        "unexpected signed inventory",
    )
    return available


def baseline(home, lab, folder):
    publisher, signer = keys(home, lab)
    maps = read(folder / "maps.json")
    catalog, trust, grants = maps
    check(
        decode(trust["binaryData"]["policy.json"]) == (home / "trust").read_bytes(),
        "trust changed",
    )
    blobs = catalog["binaryData"]
    root = decode(blobs["root"])
    cards = decode(blobs["cards.json"])
    for data, sig in ((root, "signature"), (cards, "cards.json.sig")):
        publisher.public_key().verify(decode(decode(blobs[sig])), data)
    info = obj(root)
    check(
        info["publisher"] == "cluster-desk-lab"
        and info["repository"] == "lab"
        and info["revision"] == int(folder.name)
        and obj(cards)["rootDigest"] == digest(root),
        "root drift",
    )
    (shard,) = info["shards"]
    data = decode(blobs[shard["digest"][7:]])
    check(digest(data) == shard["digest"] and len(data) == shard["size"], "shard drift")
    listings = obj(data)
    pins = {
        (r["id"], v["version"], v["digest"]) for r in listings for v in r["versions"]
    }
    allowed = expected_grants(listings, obj(cards)["cards"])
    files = grants["binaryData"]
    records = {}
    for name in list(files):
        if not name.endswith(".qualification.json"):
            continue
        stem = name.split(".")[0]
        record = decode(files[name])
        signer.public_key().verify(decode(files[stem + ".qualification.sig"]), record)
        q = obj(record)
        grant = q["grant"]
        pin = grant["package"]
        check(
            obj(decode(files[stem + ".json"])) == grant
            and q["rootDigest"] == digest(root)
            and q["rootRevision"] == info["revision"]
            and grant["namespace"] == pin["id"]
            and pin["id"] in allowed
            and pin["publisher"] == info["publisher"]
            and pin["repository"] == "lab"
            and grant["signer"] == digest(publisher.public_key().public_bytes_raw())[7:]
            and (pin["id"], pin["version"], pin["digest"]) in pins
            and digest(decode(blobs[pin["digest"][7:]])) == pin["digest"]
            and digest(decode(files[stem + ".tgz"])) == q["archive"]
            and digest(decode(files[stem + ".yaml"])) == grant["renderDigest"],
            "grant drift or withdrawal",
        )
        records[stem] = q
    check(
        len(files) == 5 * len(records)
        and len(records) == len(allowed)
        and {q["grant"]["namespace"] for q in records.values()} == allowed,
        "unexpected grant inventory",
    )
    return maps, info, obj(cards), listings, records


def assemble(home, lab, current, target, row, source):
    check(
        lab in LABS and row["app"] in PILOTS and row["state"] == "candidate",
        "not a private pilot",
    )
    app = row["app"]
    maps, root, cards, entries, records = baseline(home, lab, current)
    catalog, _, grants = maps
    blobs = catalog["binaryData"]
    files = grants["binaryData"]
    (listing,) = [item for item in entries if item["id"] == app]
    head = listing["versions"][0]
    previous = obj(decode(blobs[head["digest"][7:]]))
    dist = previous["template"]["spec"]["distribution"]
    if dist["version"] == row["version"]:
        check(dist["archiveDigest"] == row["archive"], "published version repacked")
        return False
    check(
        semver(dist["version"]) < semver(row["version"])
        and semver(dist["version"])[0] == semver(row["version"])[0]
        and len(listing["versions"]) < 12,
        "major, rollback or history full",
    )
    check(
        listing["versions"][-1]["digest"] == read(home / "catalog/packages.lock")[app],
        "original package changed",
    )
    major, minor, patch = semver(head["version"])
    version = f"{major}.{minor}.{patch + 1}"
    package = pack(home, source, row, version)
    # The SDK hashes the entire version-labelled render. Compare all effects here
    # and verify the exact rendered bytes modulo chart labels below.
    proposed = obj(package)["report"]
    proposed["effects"].pop("digest")
    previous["report"]["effects"].pop("digest")
    check(
        proposed == previous["report"]
        and obj(package)["chartReference"] == previous["chartReference"],
        "installer effects or application changed",
    )
    pin = digest(package)
    (oldstem,) = [
        stem
        for stem, q in records.items()
        if q["grant"]["package"]["digest"] == head["digest"]
    ]
    old = records[oldstem]
    check(
        old["installer"] == INSTALLER
        and old["format"] == "clusterdesk/k3s-private-install-v1",
        "controller profile lacks native coverage",
    )
    grant = copy.deepcopy(old["grant"])
    grant["package"].update(digest=pin, version=version)
    output = target / "render.yaml"
    evidence = render(
        Namespace(
            chart=source / "new.tgz",
            archive=row["archive"],
            values=source / "values.json",
            release=app,
            namespace=app,
            kubernetes=old["snapshot"]["kubernetes"],
            capabilities=home / lab / "caps",
            renderer=old["renderer"],
            output=output,
        )
    )
    rendered = output.read_bytes()
    before = decode(files[oldstem + ".yaml"])
    label = ("helm.sh/chart: " + dist["name"] + "-").encode()
    check(
        old["snapshot"] == evidence["snapshot"]
        and old["values"] == evidence["values"]
        and before.replace(
            label + dist["version"].encode(), label + row["version"].encode()
        )
        == rendered,
        "configuration or rendered scope changed",
    )
    grant["renderDigest"] = evidence["renderDigest"]
    listing["versions"].insert(0, {"version": version, "digest": pin})
    (card,) = [c for c in cards["cards"] if c["id"] == app]
    check(
        card["digest"] == head["digest"] and not card.get("blocked"), "withdrawn card"
    )
    card["digest"] = pin
    mount = read(current / "mount.json")
    volumes = {v["name"]: v["configMap"] for v in mount["volumes"]}
    items = volumes["lab-catalog"]["items"]
    for data in (canonical(entries), package):
        key = digest(data)[7:]
        blobs[key] = b64(data)
        items.append({"key": key, "path": "blobs/sha256/" + key})
    root["shards"] = [
        {
            "digest": digest(canonical(entries)),
            "size": len(canonical(entries)),
            "count": len(entries),
        }
    ]
    root["revision"] += 1
    root_hash = digest(canonical(root))
    cards["rootDigest"] = root_hash
    stem, q = prepare(
        grant,
        evidence,
        rendered,
        (source / "new.tgz").read_bytes(),
        root_hash,
        root["revision"],
        INSTALLER,
    )
    publisher, signer = keys(home, lab)
    for name, sig, data in (
        ("root", "signature", canonical(root)),
        ("cards.json", "cards.json.sig", canonical(cards)),
    ):
        blobs[name] = b64(data)
        blobs[sig] = b64(b64(publisher.sign(data)).encode())
    files[stem + ".tgz"] = b64((source / "new.tgz").read_bytes())
    files[stem + ".yaml"] = b64(rendered)
    files[stem + ".json"] = b64(canonical(grant))
    check(stem not in records, "duplicate grant")
    records[stem] = q
    for key, record in records.items():
        renewed = dict(record, rootDigest=root_hash, rootRevision=root["revision"])
        check(evidence_key(renewed) == evidence_key(record), "scope changed")
        files[key + ".qualification.json"] = b64(canonical(renewed))
        files[key + ".qualification.sig"] = b64(signer.sign(canonical(renewed)))
    for kind, cm in (("lab-catalog", catalog), ("lab-grants", grants)):
        check(
            sum(len(decode(b)) for b in cm["binaryData"].values()) < 1000000,
            "mount capacity exceeded",
        )
        name = "cd-" + kind + "-" + digest(canonical(cm["binaryData"]))[7:19]
        cm["metadata"]["name"] = volumes[kind]["name"] = name
    for path in current.glob("*.intent"):
        intent = read(path)
        if path.name == app + ".intent":
            intent["package"] = grant["package"]
        (target / path.name).write_bytes(canonical(intent))
    (target / "maps.json").write_bytes(canonical(maps))
    (target / "mount.json").write_bytes(canonical(mount))
    return True


def deliver(home, lab, row, source, run_id):
    from private_delivery import extend_pins, publish, verify

    base = home / lab
    pointer = base / "current"
    revision = int(pointer.read_text())
    current = base / str(revision)
    next_dir = base / str(revision + 1)
    check(not next_dir.exists(), "pending deployment requires reconciliation")
    with tempfile.TemporaryDirectory(dir=base) as stage:
        target = Path(stage) / str(revision + 1)
        target.mkdir()
        if not assemble(home, lab, current, target, row, source):
            print(lab, row["app"], "already current")
            return
        baseline(home, lab, target)
        if lab == "kubelab":
            verify(home, lab, current, current)
            extend_pins(current, target, row, source)
        else:
            verify(home, lab, current, target)
        (target / "run.json").write_bytes(
            canonical(
                {
                    "run": run_id,
                    "revision": (home / "revision").read_text().strip(),
                    "candidate": row,
                }
            )
        )
        target.rename(next_dir)
    publish(home, lab, current, next_dir)
    (base / "new").write_text(str(revision + 1))
    os.replace(base / "new", pointer)
