import contextlib
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest
import zipfile

from dns_oci import build, digest
from scan_dns_images import blocking_count, platform_layout


class DNSImageTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = root = Path(directory.name)
        with zipfile.ZipFile(root / "certifi.whl", "w") as archive:
            archive.writestr("certifi/cacert.pem", b"fixture-bundle")
            archive.writestr(
                "certifi-2026.11.20.dist-info/licenses/LICENSE", b"fixture-license"
            )
        (root / "dns").mkdir()
        (root / "dns/LICENSE.md").write_text("fixture")
        for arch, machine in (("amd64", 62), ("arm64", 183)):
            (root / ("dns-" + arch)).write_bytes(
                bytes([127, 69, 76, 70, 2, 1]) + bytes(12) + bytes([machine, 0])
            )
        self.tag = "localhost/app:v1"
        self.archive = root / "dns.oci.tar"
        self.render()
        index = (root / "dns.json").read_bytes()
        self.lock = {
            "ref": self.tag + "@" + digest(index),
            "platforms": {
                m["platform"]["architecture"]: m["digest"]
                for m in json.loads(index)["manifests"]
            },
        }

    def render(self):
        with contextlib.redirect_stdout(io.StringIO()):
            build(
                self.root,
                "dns",
                self.tag,
                "65532:65532",
                "external-dns",
                "fixture",
                "revision",
            )

    def extract(self, arch):
        dest = self.root / arch
        dest.mkdir()
        with tarfile.open(self.archive) as archive:
            platform_layout(archive, self.lock, arch, dest)

    def test_deterministic(self):
        first = self.archive.read_bytes()
        self.render()
        self.assertEqual(first, self.archive.read_bytes())
        for platform in ("amd64", "arm64"):
            self.extract(platform)

    def test_changed_layer(self):
        self.archive.write_bytes(
            self.archive.read_bytes().replace(b"fixture-bundle", b"invalid-bundle")
        )
        with self.assertRaisesRegex(ValueError, "content"):
            self.extract("arm64")

    def test_platform_swap(self):
        self.lock["platforms"]["arm64"] = self.lock["platforms"]["amd64"]
        with self.assertRaisesRegex(ValueError, "platform"):
            self.extract("arm64")
        (self.root / "dns-arm64").write_bytes((self.root / "dns-amd64").read_bytes())
        with self.assertRaisesRegex(ValueError, "ELF"):
            self.render()


class DNSScanTest(unittest.TestCase):
    def setUp(self):
        self.trace = {"Name": "go.opentelemetry.io/otel/trace", "Version": "v1.47.0"}
        self.packages = [
            {"Name": "stdlib", "Version": "v1.27.5"},
            {"Name": "golang.org/x/net", "Version": "v0.64.0"},
            self.trace,
        ]
        self.results = [{"Type": "gobinary", "Packages": self.packages}]

    def test_controller_requires_reviewed_trace_even_without_advisory(self):
        self.assertEqual(blocking_count(self.results, "dns"), 0)
        self.trace["Version"] = "v1.45.0"
        with self.assertRaisesRegex(ValueError, "otel/trace"):
            blocking_count(self.results, "dns")
        self.packages.remove(self.trace)
        with self.assertRaisesRegex(ValueError, "otel/trace"):
            blocking_count(self.results, "dns")
        self.assertEqual(blocking_count(self.results, "webhook"), 0)

    def test_medium_or_higher_blocks_either_image(self):
        findings = [{"Severity": s} for s in ("LOW", "MEDIUM", "HIGH", "CRITICAL")]
        self.results.append({"Vulnerabilities": findings})
        for name in ("dns", "webhook"):
            self.assertEqual(blocking_count(self.results, name), 3)
