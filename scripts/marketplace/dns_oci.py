"""Create offline multi-platform OCI images from static DNS binaries."""

import argparse
import hashlib
import io
import json
from pathlib import Path
import tarfile
import zipfile


def encode(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":")).encode()


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def archive(files, stream):
    with tarfile.open(fileobj=stream, mode="w", format=tarfile.USTAR_FORMAT) as tar:
        for path, (mode, raw) in sorted(files.items()):
            entry = tarfile.TarInfo(path)
            entry.mode, entry.size = mode, len(raw)
            tar.addfile(entry, io.BytesIO(raw))


def build(root, name, tag, uid, binary, source, revision):
    blobs = {}

    def put(kind, data):
        pin = digest(data)
        blobs["blobs/sha256/" + pin[7:]] = (0o644, data)
        return dict(
            mediaType="application/vnd.oci.image." + kind, size=len(data), digest=pin
        )

    with zipfile.ZipFile(root / "certifi.whl") as wheel:
        files = {
            "etc/ssl/certs/ca-certificates.crt": (
                0o644,
                wheel.read("certifi/cacert.pem"),
            ),
            "licenses/certifi": (
                0o644,
                wheel.read("certifi-2026.11.20.dist-info/licenses/LICENSE"),
            ),
            "licenses/application": (
                0o644,
                (
                    root / name / ("LICENSE.md" if name == "dns" else "LICENSE")
                ).read_bytes(),
            ),
        }
    manifests = []
    for arch, machine in (("amd64", 62), ("arm64", 183)):
        program = (root / (name + "-" + arch)).read_bytes()
        if (
            program[:6] != b"\x7fELF\x02\x01"
            or int.from_bytes(program[18:20], "little") != machine
        ):
            raise ValueError("incorrect ELF architecture for " + arch)
        files[binary] = (0o755, program)
        # Uncompressed OCI layers have identical hashes across zlib versions.
        layer = io.BytesIO()
        archive(files, layer)
        content = put("layer.v1.tar", layer.getvalue())
        platform = dict(os="linux", architecture=arch)
        config = put(
            "config.v1+json",
            encode(
                dict(
                    **platform,
                    config=dict(
                        User=uid,
                        Entrypoint=["/" + binary],
                        Labels={
                            "org.opencontainers.image.revision": revision,
                            "org.opencontainers.image.source": source,
                            "org.opencontainers.image.version": tag.split(":")[-1],
                        },
                    ),
                    rootfs=dict(type="layers", diff_ids=[content["digest"]])
                )
            ),
        )
        manifest = put(
            "manifest.v1+json",
            encode(
                dict(
                    schemaVersion=2,
                    mediaType="application/vnd.oci.image.manifest.v1+json",
                    config=config,
                    layers=[content],
                )
            ),
        )
        manifests.append(dict(**manifest, platform=platform))
    index = encode(
        dict(
            schemaVersion=2,
            mediaType="application/vnd.oci.image.index.v1+json",
            manifests=manifests,
        )
    )
    (root / (name + ".json")).write_bytes(index)
    descriptor = put("index.v1+json", index)
    descriptor["annotations"] = {
        "io.containerd.image.name": tag,
        "org.opencontainers.image.ref.name": tag.split(":")[-1],
    }
    blobs["index.json"] = (0o644, encode(dict(schemaVersion=2, manifests=[descriptor])))
    blobs["oci-layout"] = (0o644, encode({"imageLayoutVersion": "1.0.0"}))
    with (root / (name + ".oci.tar")).open("wb") as output:
        archive(blobs, output)
    print(tag + "@" + descriptor["digest"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    root = parser.parse_args().root
    build(
        root,
        "webhook",
        "ghcr.io/zoom-jaredallen/cluster-desk-unifi-webhook:0.10.14-cd.1",
        "65534:65534",
        "external-dns-unifi-webhook",
        "https://github.com/home-operations/external-dns-unifi-webhook",
        "58b2afb01175c4bc9605f31cc32ddc31f52171fc",
    )
    build(
        root,
        "dns",
        "ghcr.io/zoom-jaredallen/cluster-desk-external-dns:v0.23.0-cd.2",
        "65532:65532",
        "external-dns",
        "https://github.com/kubernetes-sigs/external-dns",
        "a10c5665a5bc30e7163eb17e853e317964500e99",
    )
