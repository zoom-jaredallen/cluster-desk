"""Scan each image in the offline DNS package by its reviewed platform digest."""

import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tarfile
import tempfile


def blob(archive, entry):
    pin = entry["digest"]
    name = "blobs/sha256/" + pin.removeprefix("sha256:")
    member = archive.getmember(name)
    if not member.isfile() or member.size != entry["size"]:
        raise ValueError("Invalid image blob size or kind")
    raw = archive.extractfile(member).read()
    if "sha256:" + hashlib.sha256(raw).hexdigest() != pin:
        raise ValueError("Image content does not match the signed lock")
    return name, raw


def platform_layout(archive, lock, arch, root):
    index = json.load(archive.extractfile("index.json"))
    (descriptor,) = index["manifests"]
    ref, pin = lock["ref"].split("@")
    if (
        descriptor["digest"] != pin
        or descriptor["annotations"]["io.containerd.image.name"] != ref
    ):
        raise ValueError("Unexpected image index or tag")
    _, data = blob(archive, descriptor)
    platform = dict(os="linux", architecture=arch)
    (manifest,) = [
        m for m in json.loads(data)["manifests"] if m["platform"] == platform
    ]
    if manifest["digest"] != lock["platforms"][arch]:
        raise ValueError("Unexpected platform digest")
    (root / "oci-layout").write_text('{"imageLayoutVersion":"1.0.0"}')
    (root / "index.json").write_text(
        json.dumps(dict(schemaVersion=2, manifests=[manifest]))
    )
    (root / "blobs/sha256").mkdir(parents=True)

    # Only write computed digest paths. Never extract paths from the source archive.
    def copy(entry):
        name, data = blob(archive, entry)
        (root / name).write_bytes(data)
        return data

    image = json.loads(copy(manifest))
    config = json.loads(copy(image["config"]))
    if config["architecture"] != arch or config["os"] != "linux":
        raise ValueError("Image config platform mismatch")
    for layer in image["layers"]:
        copy(layer)


def blocking_count(results, name):
    required = {"stdlib": "v1.27.5", "golang.org/x/net": "v0.64.0"}
    if name == "dns":
        required["go.opentelemetry.io/otel/trace"] = "v1.47.0"
    # Each image contains exactly one Go binary. Check its inventory even if
    # the vulnerability database omits a previously reported advisory.
    (binary,) = [r for r in results if r.get("Type") == "gobinary"]
    for module, version in required.items():
        versions = {
            p.get("Version") for p in binary.get("Packages", []) if p["Name"] == module
        }
        if versions != {version}:
            raise ValueError(f"{name} requires {module} {version}")
    return sum(
        v["Severity"] in ("MEDIUM", "HIGH", "CRITICAL")
        for r in results
        for v in r.get("Vulnerabilities", [])
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("images", type=Path)
    parser.add_argument("reports", type=Path)
    parser.add_argument(
        "--package",
        type=Path,
        default=Path("internal/catalog/externaldns/package.json"),
    )
    args = parser.parse_args()
    args.reports.mkdir()
    dns, hook = json.loads(args.package.read_bytes())["lock"]["images"]
    failed = False
    for name, lock in (("dns", dns), ("webhook", hook)):
        with tarfile.open(args.images / (name + ".oci.tar")) as archive:
            for arch in ("arm64", "amd64"):
                stem = name + "-" + arch
                report = args.reports / (stem + ".json")
                with tempfile.TemporaryDirectory() as tmp:
                    platform_layout(archive, lock, arch, Path(tmp))
                    subprocess.run(
                        [
                            "trivy",
                            "image",
                            "--input",
                            tmp,
                            "--platform",
                            "linux/" + arch,
                            "--no-progress",
                            "--list-all-pkgs",
                            "--scanners",
                            "vuln,license",
                            "--format",
                            "json",
                            "--output",
                            report,
                        ],
                        check=True,
                    )
                results = json.loads(report.read_bytes())["Results"]
                blocking = blocking_count(results, name)
                failed |= blocking > 0
                print(
                    stem,
                    lock["platforms"][arch],
                    blocking,
                    "medium or higher findings",
                    flush=True,
                )
                subprocess.run(
                    [
                        "trivy",
                        "convert",
                        "--format",
                        "cyclonedx",
                        "--output",
                        args.reports / (stem + ".cdx.json"),
                        report,
                    ],
                    check=True,
                )
                # Trivy names local layouts after their temporary directory.
                # Use the verified manifest identity in the handoff instead.
                sbom = args.reports / (stem + ".cdx.json")
                doc = json.loads(sbom.read_bytes())
                ref = lock["ref"].split("@")[0].rsplit(":", 1)[0]
                doc["metadata"]["component"]["name"] = (
                    ref + "@" + lock["platforms"][arch]
                )
                sbom.write_text(json.dumps(doc, indent=2) + chr(10))
    if failed:
        raise SystemExit("DNS image review failed")


if __name__ == "__main__":
    main()
