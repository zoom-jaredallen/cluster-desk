import subprocess
import tempfile
import unittest
from pathlib import Path

import check


class FrameworkTests(unittest.TestCase):
    def test_agent_requires_model_effort_and_assignment(self):
        valid = {
            "name": "desk_qa",
            "description": "Regression testing",
            "developer_instructions": "Test the assigned worktree.",
            "model": "gpt-6.2-sol",
            "model_reasoning_effort": "high",
        }
        check.agent("desk_qa", valid)
        for key, value in [
            ("name", "other"),
            ("model", ""),
            ("description", " "),
            ("model_reasoning_effort", "extra-high"),
            ("developer_instructions", ""),
        ]:
            with self.subTest(key=key), self.assertRaises(ValueError):
                check.agent("desk_qa", {**valid, key: value})

    def test_handbook_matches_each_profile_exactly_once(self):
        profiles = {
            "desk_ui": {"model": "gpt-6.2-sol", "model_reasoning_effort": "high"}
        }
        row = "| desk_ui | `gpt-6.2-sol` | `high` | Interface |"
        check.handbook_roles(row, profiles)
        for text in [
            "",
            row + "\n" + row,
            row.replace("sol", "astra"),
            row.replace("high", "low"),
            row.replace("desk_ui", "desk_unknown"),
        ]:
            with self.subTest(text=text), self.assertRaises(ValueError):
                check.handbook_roles(text, profiles)

    def test_register_requires_unique_modules_and_rationale(self):
        heading = "## Direct module register\n"
        row = "| `example.org/api` | Official API |\n"
        self.assertEqual(check.register(heading + row), {"example.org/api"})
        for text in (row, heading + row + row, heading + "| `x` |   |"):
            with self.assertRaises(ValueError):
                check.register(text)

    def test_direct_dependency_requires_review(self):
        check.coverage({"a", "b"}, {"a", "b"})
        for registered in [{"a"}, {"a", "b", "stale"}]:
            with self.assertRaises(ValueError):
                check.coverage({"a", "b"}, registered)

    def test_scan_includes_new_nested_modules_and_skips_indirect_dependencies(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            subprocess.run(["git", "init", "-q", root], check=True)
            (root / "go.mod").write_text(
                "module example.org/main\nrequire example.org/first v1.0.0\n"
            )
            subprocess.run(["git", "add", "go.mod"], cwd=root, check=True)
            nested = root / "optional"
            nested.mkdir()
            (nested / "go.mod").write_text(
                "module example.org/optional\nrequire (\nexample.org/second v1.0.0\nexample.org/third v1.0.0 // indirect\n)\n"
            )
            self.assertEqual(
                check.direct_modules(root), {"example.org/first", "example.org/second"}
            )

    def test_isolated_worktree_preserves_local_edits_and_refuses_reuse(self):
        tool = Path(__file__).with_name("worktree.sh").resolve()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / "example repo"
            root.mkdir()

            def git(*args):
                return subprocess.check_output(
                    ["git", *args], cwd=root, text=True
                ).strip()

            git("init", "-q", "-b", "main")
            (root / "file").write_text("base")
            git("add", "file")
            git(
                "-c",
                "user.name=Fixture",
                "-c",
                "user.email=test@example.invalid",
                "-c",
                "commit.gpgsign=false",
                "-c",
                "core.hooksPath=/dev/null",
                "commit",
                "-qm",
                "base",
            )
            (root / "file").write_text("local")

            def run(name):
                return subprocess.run(
                    ["bash", tool, name],
                    cwd=root,
                    capture_output=True,
                    text=True,
                    check=False,
                )

            result = run("certificates")
            self.assertEqual(result.returncode, 0, result.stderr)
            tree = Path(result.stdout.strip())
            self.assertEqual((tree / "file").read_text(), "base")
            self.assertEqual(
                git("-C", tree, "branch", "--show-current"), "codex/certificates"
            )
            for unsafe in ("certificates", "../other", "-f", "a/b", ""):
                self.assertNotEqual(run(unsafe).returncode, 0)
            self.assertEqual((root / "file").read_text(), "local")
            self.assertEqual(git("branch", "--show-current"), "main")
            git("worktree", "remove", str(tree))
