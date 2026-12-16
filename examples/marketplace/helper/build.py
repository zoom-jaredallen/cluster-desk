"""Produce a byte-stable synthetic test archive without external dependencies."""
from pathlib import Path
import io
import tarfile

root = Path(__file__).resolve().parent
out = io.BytesIO()
with tarfile.open(fileobj=out, mode="w", format=tarfile.USTAR_FORMAT) as archive:
    for path in sorted((root / "chart").rglob("*")):
        if path.is_file():
            data = path.read_bytes()
            info = tarfile.TarInfo("helper/" + path.relative_to(root / "chart").as_posix())
            info.size = len(data)
            archive.addfile(info, io.BytesIO(data))

# Uncompressed DEFLATE stored blocks avoid zlib-version differences.
import struct
import zlib

raw = out.getvalue()
size = len(raw)
header = bytes.fromhex("1f8b08000000000000ff01")
block = struct.pack("<HH", size, 65535 - size) + raw
footer = struct.pack("<II", zlib.crc32(raw), size)
(root / "chart.tgz").write_bytes(header + block + footer)
