"""Exercise the actual local and workflow entry points without running live tools."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = Path(".github/workflows/verify.yml")


class SuiteParity(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        for path in (Path("Makefile"), WORKFLOW, Path("Dockerfile")):
            (self.root / path.parent).mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / path, self.root / path)
        self.env = os.environ.copy()
        for key in ("MAKEFLAGS", "MAKELEVEL", "MFLAGS", "MAKEOVERRIDES"):
            self.env.pop(key, None)

    def run_make(self, target, **env):
        return subprocess.run(
            ["make", "--no-print-directory", "-sj1", "FRAMEWORK_PYTHON=python3", target],
            cwd=self.root, env={**self.env, **env}, text=True, capture_output=True,
        )

    def test_manifest_includes_the_same_offline_checks(self):
        script = Path("scripts/development/suites.py")
        (self.root / script.parent).mkdir(parents=True)
        if (ROOT / script).exists():
            shutil.copyfile(ROOT / script, self.root / script)
        result = self.run_make("suite-manifest")
        self.assertEqual(result.returncode, 0, result.stderr)
        manifest = json.loads(result.stdout)
        self.assertEqual(manifest["local"], manifest["ci"])
        self.assertEqual(len(manifest["local"]), len(set(manifest["local"])))
        for key in ("scripts/marketplace", "scripts/endurance", "updater", "console-updates"):
            self.assertTrue(any(key in command for command in manifest["local"]), key)
        workflow = self.root / WORKFLOW
        original = workflow.read_text()
        for mutation in ("run: true", "if: false\n        run: make verify-offline",
                         "continue-on-error: true\n        run: make verify-offline"):
            with self.subTest(mutation=mutation):
                workflow.write_text(original.replace("run: make verify-offline", mutation))
                self.assertNotEqual(self.run_make("suite-manifest").returncode, 0)
        for before, after in (
            ("  native:\n", "  native:\n    if: false\n"),
            ("  contracts:\n", "  contracts:\n    continue-on-error: true\n"),
            ("- arch: arm64", "- arch: amd64"),
            ("runner: ubuntu-24.04-arm", "runner: ubuntu-24.04"),
            ("runs-on: ${{ matrix.runner }}", "runs-on: ubuntu-24.04"),
            ("ARCH: ${{ matrix.arch }}", "ARCH: amd64"),
            ('run: docker buildx build --output type=cacheonly --platform "linux/$ARCH" --target test .',
             'run: |\n          if false; then\n          docker buildx build --output type=cacheonly '
             '--platform "linux/$ARCH" --target test .\n          fi'),

            ("--target test .", "--target test . || true"),
        ):
            with self.subTest(mutation=after):
                self.assertIn(before, original)
                workflow.write_text(original.replace(before, after))
                self.assertNotEqual(self.run_make("suite-manifest").returncode, 0)
        workflow.write_text(original)
        docker = self.root / "Dockerfile"
        docker.write_text(docker.read_text().replace(" python3", ""))
        self.assertNotEqual(self.run_make("suite-manifest").returncode, 0)

    def test_both_entry_points_stop_on_each_added_failure(self):
        self.assertIn("run: make verify-offline\n", (self.root / WORKFLOW).read_text())
        for folder in ("web", "integrations/updater", "integrations/mcp", "tools"):
            (self.root / folder).mkdir(parents=True)
        # Stub external commands in this disposable project. Record the actual failing
        # command so a missing directory or unrelated error cannot give a false pass.
        for tool in ("go", "python3", "bash", "helm", "oasdiff"):
            stub = self.root / "tools" / tool
            stub.write_text("""#!/bin/sh
case "${PWD##*/} ${0##*/} $*" in
  *"$FAIL"*) echo "injected $FAIL" >&2; exit 91 ;;
esac
exit 0
""")
            stub.chmod(0o755)
        for target in ("verify-development", "verify-offline"):
            for failure in ("scripts/marketplace", "scripts/endurance",
                            "scripts/test-console-updates.sh", "updater go test", "updater go vet"):
                with self.subTest(target=target, failure=failure):
                    result = self.run_make(target, FAIL=failure, PATH=f"{self.root}/tools:{self.env['PATH']}")
                    self.assertIn("injected " + failure, result.stderr)
                    self.assertNotEqual(result.returncode, 0)
