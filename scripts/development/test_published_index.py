import os
import hashlib
from pathlib import Path
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("verify-published-index.sh")
INDEX = b'{"manifests":[{"platform":{"os":"linux","architecture":"arm64"}},{"platform":{"os":"linux","architecture":"amd64"}}]}'


class PublishedIndexTest(unittest.TestCase):
    def check_index(self, failures, content=INDEX, digest_of=INDEX):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "index").write_bytes(content)
            docker = root / "docker"
            docker.write_text("""#!/bin/sh
set -eu
test "$*" = "buildx imagetools inspect ghcr.io/example/app:1 --raw"
echo read >> calls
if [ "$(wc -l < calls)" -le "$FAILURES" ]; then exit 1; fi
cat index
""")
            docker.chmod(0o755)
            (root / "sleep").write_text("#!/bin/sh\nexit 0\n")
            (root / "sleep").chmod(0o755)
            result = subprocess.run(
                ["bash", str(SCRIPT), "ghcr.io/example/app:1",
                 "sha256:" + hashlib.sha256(digest_of).hexdigest()],
                cwd=root, capture_output=True,
                env=dict(os.environ, PATH=tmp + os.pathsep + os.environ["PATH"],
                         FAILURES=str(failures)),
            )
            return result.returncode, len((root / "calls").read_text().splitlines())

    def test_recovers_from_delayed_registry_visibility(self):
        self.assertEqual(self.check_index(1), (0, 2))

    def test_stops_after_three_reads(self):
        code, calls = self.check_index(3)
        self.assertNotEqual(code, 0)
        self.assertEqual(calls, 3)

    def test_rejects_another_digest_or_missing_platform(self):
        self.assertNotEqual(self.check_index(0, digest_of=b"other")[0], 0)
        missing = INDEX.replace(b"arm64", b"amd64")
        self.assertNotEqual(self.check_index(0, missing, missing)[0], 0)

