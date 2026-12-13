import io
import json
from pathlib import Path
import subprocess
import tarfile
import tempfile
import unittest

from verify_release import verify


class Qualification(unittest.TestCase):
    repo = "example/cluster-desk"
    tag = "v1.0.0-rc.1"
    commit = "b" * 40
    digest = "sha256:" + "a" * 64

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        (self.root / "cluster-desk-1.0.0-rc.1.tgz").write_bytes(b"chart")
        self.values = self.root / "cluster-desk-values.yaml"
        self.values.write_text(f"image:\n  repository: ghcr.io/{self.repo}\n  digest: {self.digest}\n")
        self.platforms = ["amd64", "arm64"]
        self.calls = []
        for arch in self.platforms:
            self.archive(arch, self.commit)

    def archive(self, arch, commit):
        with tarfile.open(self.root / f"offline-{arch}.tar.gz", "w:gz") as bundle:
            values = {"image": {"repository": "cluster-desk", "tag": f"offline-{commit}-{arch}",
                                "pullPolicy": "Never"}, "nodeSelector": {"kubernetes.io/arch": arch}}
            for key, data in [("offline-values.json", json.dumps(values).encode()),
                              (f"cluster-desk-{arch}.tar.gz", b"image"),
                              (f"sbom-{arch}.spdx.json", b"sbom"), ("web.spdx.json", b"sbom")]:
                item = tarfile.TarInfo(key)
                item.size = len(data)
                bundle.addfile(item, io.BytesIO(data))

    def run_command(self, *args):
        self.calls.append(args)
        if args[0] == "gh":
            return ""
        if args[:2] == ("helm", "show"):
            return 'appVersion: "1.0.0-rc.1"\nversion: 1.0.0-rc.1\n'
        if args[:2] == ("helm", "template"):
            return f'  image: "ghcr.io/{self.repo}@{self.digest}"\n'
        if args[0] == "docker":
            return json.dumps({"manifests": [
                {"platform": {"os": "linux", "architecture": arch}, "digest": self.digest}
                for arch in self.platforms]})
        self.fail(args)

    def check(self):
        return verify(self.repo, self.tag, self.commit, self.root, self.run_command)

    def test_offline_tools_include_signed_viewer_inputs(self):
        repo = Path(__file__).resolve().parents[1]
        image = self.root / "image.tar.gz"
        tag = f"cluster-desk:offline-{self.commit}-arm64"
        with tarfile.open(image, "w:gz") as archive:
            for name, obj in [
                ("manifest.json", [{"Config": "config.json", "RepoTags": [tag]}]),
                ("config.json", {"os": "linux", "architecture": "arm64"}),
            ]:
                data = json.dumps(obj).encode()
                item = tarfile.TarInfo(name)
                item.size = len(data)
                archive.addfile(item, io.BytesIO(data))
        inventory = self.root / "inventory.json"
        inventory.write_text(json.dumps({"spdxVersion": "SPDX-2.3", "packages": [{}]}))
        (self.root / "tools-arm64.tar.gz").touch()
        output = self.root / "bundle.tar.gz"
        subprocess.run([repo / "scripts/package-offline.sh", "arm64", image,
                        inventory, inventory, output], check=True)
        viewers = Path("internal/catalog/viewers")
        expected = [Path("api/module-v2.schema.json"), viewers / "public.pem"]
        manifests = list((repo / viewers).glob("*.json"))
        self.assertTrue(manifests)
        for manifest in manifests:
            expected.extend([viewers / manifest.name, viewers / (manifest.name + ".sig")])
        with tarfile.open(output) as bundle:
            for path in expected:
                self.assertEqual(bundle.extractfile(str(path)).read(), (repo / path).read_bytes())

    def test_binds_all_five_attestations_to_source_and_workflow(self):
        result = self.check()
        self.assertEqual(result["image"], f"ghcr.io/{self.repo}@{self.digest}")
        self.assertEqual(len(result["sha256"]), 4)
        calls = [a for a in self.calls if a[0] == "gh"]
        self.assertEqual(len(calls), 5)
        self.assertIn("oci://" + result["image"], [a[3] for a in calls])
        for call in calls:
            self.assertEqual(call[:3], ("gh", "attestation", "verify"))
            for key, value in [("--repo", self.repo), ("--source-ref", "refs/tags/" + self.tag),
                               ("--source-digest", self.commit),
                               ("--signer-workflow", self.repo + "/.github/workflows/verify.yml")]:
                self.assertEqual(call[call.index(key) + 1], value)

    def test_rejects_missing_platform(self):
        self.platforms.pop()
        with self.assertRaises(ValueError):
            self.check()

    def test_rejects_stale_offline_image(self):
        self.archive("arm64", "c" * 40)
        with self.assertRaises(ValueError):
            self.check()

    def test_rejects_missing_archive(self):
        (self.root / "offline-amd64.tar.gz").unlink()
        with self.assertRaises((ValueError, FileNotFoundError)):
            self.check()

    def test_fails_before_parsing_unverified_payload(self):
        def denied(*args):
            self.assertEqual(args[0], "gh")
            raise subprocess.CalledProcessError(1, args)
        self.values.write_text("invalid")
        with self.assertRaises(subprocess.CalledProcessError):
            verify(self.repo, self.tag, self.commit, self.root, denied)



class DeveloperRelease(unittest.TestCase):
    def test_required_kits_preserve_older_releases(self):
        from verify_release import developer_files
        self.assertFalse(developer_files(Path("."), "1.5.0-rc.37"))
        self.assertEqual(len(developer_files(Path("."), "1.5.0-rc.38")), 4)
        self.assertEqual(len(developer_files(Path("."), "1.6.0")), 4)

    def test_prevent_wrong_platform_and_commit(self):
        from verify_release import check_developer
        with tempfile.TemporaryDirectory() as tmp:
            kit = Path(tmp) / "deskapp-linux-arm64.tar.gz"
            with tarfile.open(kit, "w:gz") as tar:
                for name, content in {"deskapp": b"\x7fELF\x02\x01"+bytes(12)+b"\x3e\0", "COMMIT": b"a"*40}.items():
                    entry = tarfile.TarInfo(name)
                    entry.size, entry.mode = len(content), 0o755
                    tar.addfile(entry, io.BytesIO(content))
            with self.assertRaisesRegex(ValueError, "platform"):
                check_developer(kit, "a"*40)
            with self.assertRaisesRegex(ValueError, "commit"):
                check_developer(kit, "b"*40)


if __name__ == "__main__":
    unittest.main()
