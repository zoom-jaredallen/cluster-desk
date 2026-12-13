"""Verify the downloaded release files and their immutable GHCR image."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import tarfile

DIGEST = r"sha256:[0-9a-f]{64}"
PLATFORMS = ("amd64", "arm64")


def command(*args):
    return subprocess.check_output(args, text=True, timeout=180)


def sha256(path):
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for part in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(part)
    return digest.hexdigest()


def check_bundle(path, arch, commit):
    with tarfile.open(path, "r:gz") as bundle:
        names = [f"cluster-desk-{arch}.tar.gz", f"sbom-{arch}.spdx.json", "web.spdx.json", "offline-values.json"]
        members = bundle.getmembers()
        for name in names:
            matches = [item for item in members if item.name == name]
            if len(matches) != 1 or not matches[0].isfile() or not matches[0].size:
                raise ValueError(f"{path.name} needs one nonempty {name}")
        values = json.load(bundle.extractfile("offline-values.json"))
        expected = {"repository": "cluster-desk", "tag": f"offline-{commit}-{arch}", "pullPolicy": "Never"}
        if (values.get("image") != expected or
                values.get("nodeSelector", {}).get("kubernetes.io/arch") != arch):
            raise ValueError(f"{path.name} selects a different commit or platform")


def developer_files(directory, version):
    base, _, suffix = version.partition("-")
    release = tuple(map(int, base.split(".")))
    if release < (1, 5, 0) or (release == (1, 5, 0) and
            re.fullmatch(r"rc\.\d+", suffix) and int(suffix[3:]) < 38):
        return []
    return [directory / f"deskapp-{system}-{arch}.tar.gz"
            for system in ("darwin", "linux") for arch in PLATFORMS]


def check_developer(path, commit):
    # Inspect without extracting executable files on the verifying machine.
    system, arch = path.name.removesuffix(".tar.gz").split("-")[1:]
    with tarfile.open(path, "r:gz") as bundle:
        files = {}
        for member in bundle:
            if (member.name in files or member.name.startswith("/") or
                    ".." in member.name.split("/") or not (member.isdir() or member.isfile())):
                raise ValueError("Unsafe developer kit entry")
            files[member.name] = member

        def required(name):
            item = files.get(name)
            if not item or not item.isfile() or not item.size:
                raise ValueError(f"Developer kit missing {name}")
            return item

        if bundle.extractfile(required("COMMIT")).read(64).strip() != commit.encode():
            raise ValueError("Unexpected developer kit commit")
        binary = required("deskapp")
        header = bundle.extractfile(binary).read(20)
        if system == "linux":
            valid = (header.startswith(b"\x7fELF\x02\x01") and
                     header[18:20] == {"amd64": b"\x3e\x00", "arm64": b"\xb7\x00"}[arch])
        else:
            valid = header.startswith(b"\xcf\xfa\xed\xfe" +
                {"amd64": b"\x07", "arm64": b"\x0c"}[arch] + b"\x00\x00\x01")
        if not valid or not binary.mode & 0o111:
            raise ValueError("Unexpected developer kit platform or mode")
        for name in ("README.md", "go-sdk/go.mod", "go-sdk/sdk/viewer/viewer.go",
                     "go-sdk/sdk/viewer/viewer_test.go", "typescript/viewer.test.mjs",
                     "typescript/index.ts", "typescript/contract.ts", "third-party-notices.txt"):
            required(name)
        for template in ("flux-sources", "custom", "cert-manager"):
            for name in ("package/app.json", "samples.json", "module-v2.schema.json", "AGENTS.md"):
                required(f"starters/{template}/{name}")


def verify(repo, tag, commit, directory, run=command):
    if not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repo):
        raise ValueError("Expected owner/repository")
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+(?:-[A-Za-z0-9.-]+)?", tag):
        raise ValueError("Expected a version tag beginning with v")
    if not re.fullmatch(r"[0-9a-f]{40}", commit):
        raise ValueError("Supply the full expected Git commit")
    directory = directory.resolve()
    version = tag[1:]
    chart = directory / f"cluster-desk-{version}.tgz"
    values = directory / "cluster-desk-values.yaml"
    archives = {arch: directory / f"offline-{arch}.tar.gz" for arch in PLATFORMS}

    def attest(subject):
        run("gh", "attestation", "verify", str(subject), "--repo", repo,
            "--source-ref", "refs/tags/" + tag, "--source-digest", commit,
            "--signer-workflow", repo + "/.github/workflows/verify.yml", "--format", "json")

    hashes = {}
    for path in (chart, values, *archives.values()):
        if not path.is_file():
            raise FileNotFoundError(path)
        attest(path)
        hashes[path.name] = sha256(path)

    for kit in developer_files(directory, version):
        if not kit.is_file():
            raise FileNotFoundError(kit)
        attest(kit)
        check_developer(kit, commit)
        hashes[kit.name] = sha256(kit)

    # Use the verified, rendered install configuration as the sole image source.
    metadata = run("helm", "show", "chart", str(chart))
    for field in ("version", "appVersion"):
        if not re.search(rf'^{field}: ["\']?{re.escape(version)}["\']?$', metadata, re.MULTILINE):
            raise ValueError(f"Unexpected chart {field}")
    rendered = run("helm", "template", "cluster-desk", str(chart), "-f", str(values))
    images = re.findall(r'^\s*image:\s*["\']?([^"\'\s]+)["\']?$', rendered, re.MULTILINE)
    registry = "ghcr.io/" + repo.lower()
    if len(images) != 1 or not re.fullmatch(re.escape(registry) + "@" + DIGEST, images[0]):
        raise ValueError("Expected one digest-pinned image in the release repository")
    image = images[0]
    attest("oci://" + image)
    index = json.loads(run("docker", "buildx", "imagetools", "inspect", "--raw", image))
    platforms = {}
    for item in index["manifests"]:
        platform = item["platform"]
        arch = platform["architecture"]
        if (platform["os"] != "linux" or arch in platforms or
                not re.fullmatch(DIGEST, item["digest"])):
            raise ValueError("Unexpected platform descriptor")
        platforms[arch] = item["digest"]
    if sorted(platforms) != list(PLATFORMS):
        raise ValueError("Expected exactly Linux AMD64 and ARM64")
    for arch, path in archives.items():
        check_bundle(path, arch, commit)
    return {"repository": repo, "tag": tag, "commit": commit, "image": image,
            "platforms": platforms, "sha256": hashes}


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--repo", required=True)
    cli.add_argument("--tag", required=True)
    cli.add_argument("--commit", required=True)
    cli.add_argument("--directory", required=True, type=Path)
    try:
        print(json.dumps(verify(**vars(cli.parse_args())), indent=2, sort_keys=True))
    except (OSError, ValueError, KeyError, TypeError, tarfile.TarError, subprocess.SubprocessError) as exc:
        cli.exit(1, f"Release verification failed. {exc}\n")
