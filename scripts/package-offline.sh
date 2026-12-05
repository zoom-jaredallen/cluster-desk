#!/bin/sh
# Bundle one native docker-save archive and its SPDX inventory.
set -eu
arch=${1:?arm64 or amd64}
image=${2:?compressed docker-save archive}
sbom=${3:?SPDX JSON image inventory}
web=${4:?SPDX JSON browser inventory}
out=${5:?output tar.gz}
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
exec python3 - "$root" "$arch" "$image" "$sbom" "$web" "$out" <<'PY'
import io
import json
import os
import re
import sys
import tarfile
import tempfile
from pathlib import Path

root, arch, archive, sbom, web, out = sys.argv[1:]
root, archive, sbom, web, out = map(Path, (root, archive, sbom, web, out))
if arch not in ("amd64", "arm64"):
    sys.exit("Expected amd64 or arm64")
if out.resolve() in {archive.resolve(), sbom.resolve(), web.resolve()}:
    sys.exit("Output path overlaps an input")
with tarfile.open(archive, "r:gz") as image:
    entries = json.load(image.extractfile("manifest.json"))
    if len(entries) != 1 or len(entries[0].get("RepoTags", [])) != 1:
        sys.exit("Expected one tagged image in docker save archive")
    entry = entries[0]
    reference = entry["RepoTags"][0].removeprefix("docker.io/library/")
    if not re.fullmatch(r"cluster-desk:offline-[a-f0-9]{40,64}-" + arch, reference):
        sys.exit("Expected cluster-desk:offline-<source commit>-<arch>")
    config = json.load(image.extractfile(entry["Config"]))
    if config.get("os") != "linux" or config.get("architecture") != arch:
        sys.exit("Archive platform does not match requested architecture")
for path in (sbom, web):
    inventory = json.loads(path.read_text())
    if not inventory.get("spdxVersion", "").startswith("SPDX-2.") or not inventory.get("packages"):
        sys.exit(f"Expected an SPDX 2.x inventory containing packages in {path}")
repo, tag = reference.split(":")
values = {"image": {"repository": repo, "tag": tag, "pullPolicy": "Never"},
          "nodeSelector": {"kubernetes.io/arch": arch}}
# Write through a temporary file so a failed run cannot replace a valid bundle.
with tempfile.NamedTemporaryFile(dir=out.parent, delete=False) as tmp:
    staging = Path(tmp.name)
try:
    with tarfile.open(staging, "w:gz") as bundle:
        for src, name in [(archive, f"cluster-desk-{arch}.tar.gz"), (sbom, f"sbom-{arch}.spdx.json"),
                          (web, "web.spdx.json"), (root / "deploy/chart", "deploy/chart"), (root / "docs/offline.md", "docs/offline.md")]:
            bundle.add(src, arcname=name)
        tools = archive.parent / f"tools-{arch}.tar.gz"
        if tools.is_file():
            bundle.add(tools, arcname="tools.tar.gz")
            for relative in ("integrations/mcp/README.md", "docs/modules.md", "api/openapi.json",
                             "api/module-v1.schema.json", "api/module-v2.schema.json",
                             "examples/modules", "examples/module-trust", "internal/catalog/viewers/public.pem"):
                bundle.add(root / relative, arcname=relative)
            for manifest in sorted((root / "internal/catalog/viewers").glob("*.json")):
                signature = manifest.with_suffix(".json.sig")
                bundle.add(manifest, arcname=manifest.relative_to(root))
                bundle.add(signature, arcname=signature.relative_to(root))
        data = (json.dumps(values, indent=2) + "\n").encode()
        info = tarfile.TarInfo("offline-values.json")
        info.size = len(data)
        bundle.addfile(info, io.BytesIO(data))
    os.replace(staging, out)
finally:
    staging.unlink(missing_ok=True)
PY
