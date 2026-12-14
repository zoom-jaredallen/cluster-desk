"""Rebuild embedded charts and Flux index deterministically with Python 3."""
import gzip
import hashlib
import io
from pathlib import Path
import tarfile

root = Path(__file__).parent
index = "apiVersion: v1\nentries:\n"
for app, image, port, mount in [
    ("nginx", "docker.io/library/nginx@sha256:83cc137be6094da4a311e2882a048eb15d463ff06250f4c05dd611d27468bdce", 80, ""),
    ("pihole", "docker.io/pihole/pihole@sha256:66c798d79a95c2691f280329c3611dba1746117c61c9f331907ca35a06a52778", 80, "/etc/pihole"),
    ("home-assistant", "ghcr.io/home-assistant/home-assistant@sha256:03c0f60f78b6957be16883a996aca11ba3b8bb9cdde4110e6f926a85cdcb2c6d", 8123, "/config"),
]:
    index += f"  {app}:\n"
    for version in ("1.1.0", "1.0.0"):
        name = f"{app}-{version}.tgz"
        template = (root / "resources.tpl").read_text().replace("IMAGE", image).replace("PORT", str(port)).replace("MOUNT", mount)
        config = f"apiVersion: v2\nname: {app}\nversion: {version}\n"
        with (root / name).open("wb") as out, gzip.GzipFile(filename="", fileobj=out, mode="wb", mtime=0) as stream, tarfile.open(mode="w", fileobj=stream) as tar:
            for path, body in [("Chart.yaml", config), ("templates/resources.yaml", template)]:
                info = tarfile.TarInfo(f"{app}/{path}")
                info.size = len(body.encode())
                tar.addfile(info, io.BytesIO(body.encode()))
        digest = hashlib.sha256((root / name).read_bytes()).hexdigest()
        index += f"    - apiVersion: v2\n      name: {app}\n      version: {version}\n      digest: {digest}\n      urls: [{name}]\n"
(root / "index.yaml").write_text(index)
