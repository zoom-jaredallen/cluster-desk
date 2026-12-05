"""Exercise the release coordinator's checks offline. The underlying verifier
has separate artifact and provenance tests in scripts/test_verify_release.py.
"""

import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


class CandidateTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = self.root = Path(tmp.name)
        self.script = root / "scripts/development/verify-candidate.sh"
        self.script.parent.mkdir(parents=True)
        shutil.copy(Path(__file__).with_name(self.script.name), self.script)
        self.commit = "a" * 40
        self.workflow = {
            "event": "push",
            "headBranch": "v1.2.3",
            "headSha": self.commit,
            "conclusion": "success",
            "jobs": [
                {"name": name, "conclusion": "success"}
                for name in ["contracts", "Native amd64", "Native arm64", "publish"]
            ],
        }
        self.report = {"sha256": {"chart": "b" * 64}}
        self.hosted = {
            "isDraft": False,
            "assets": [{"name": "chart", "digest": "sha256:" + "b" * 64}],
        }
        (root / "scripts/verify_release.py").write_text(
            'import os\nprint(os.environ["VERIFIED"])\n'
        )
        self.tool("git", 'echo "$TAG_SHA"')
        self.tool(
            "gh",
            """
case "$1 $2" in
  "run view") echo "$WORKFLOW" ;;
  "run download")
    if [[ $6 == -n && $7 == release-verification && $8 == -D ]]; then
      mkdir -p "$9"
      echo "$REPORT" > "$9/release-verification.json"
    fi ;;
  "release view") echo "$HOSTED" ;;
  *) exit 2 ;;
esac
""",
        )

    def tool(self, name, body):
        path = self.root / name
        path.write_text("#!/usr/bin/env bash\nset -eu\n" + body + "\n")
        path.chmod(0o755)

    def verify(self, published=True, **overrides):
        env = dict(
            os.environ,
            PATH=str(self.root) + os.pathsep + os.environ["PATH"],
            TMPDIR=str(self.root),
            TAG_SHA=self.commit,
            WORKFLOW=json.dumps(self.workflow),
            REPORT=json.dumps(self.report),
            VERIFIED=json.dumps(self.report),
            HOSTED=json.dumps(self.hosted),
        )
        env.update(overrides)
        return subprocess.run(
            [
                "bash",
                self.script,
                "example/project",
                "v1.2.3",
                self.commit,
                "123",
                *(["--published"] if published else []),
            ],
            env=env,
            text=True,
            capture_output=True,
            check=False,
            timeout=15,
        )

    def test_verified_before_and_after_publication(self):
        for published in (False, True):
            result = self.verify(published)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual("Published asset hashes match" in result.stdout, published)

    def test_rejects_wrong_commit_or_incomplete_workflow(self):
        self.assertNotEqual(self.verify(TAG_SHA="c" * 40).returncode, 0)
        for key, value in [
            ("headSha", "d" * 40),
            ("headBranch", "main"),
            ("event", "pull_request"),
            ("conclusion", "failure"),
        ]:
            with self.subTest(key=key):
                result = self.verify(WORKFLOW=json.dumps({**self.workflow, key: value}))
                self.assertNotEqual(result.returncode, 0)
        self.workflow["jobs"][1]["conclusion"] = "skipped"
        self.assertNotEqual(self.verify().returncode, 0)

    def test_rejects_unverified_or_changed_assets(self):
        self.assertNotEqual(self.verify(REPORT="{}").returncode, 0)
        for patch in [
            {"isDraft": True},
            {"assets": []},
            {"assets": [{"name": "chart", "digest": "sha256:wrong"}]},
        ]:
            with self.subTest(patch=patch):
                result = self.verify(HOSTED=json.dumps({**self.hosted, **patch}))
                self.assertNotEqual(result.returncode, 0)
