"""Offline unit tests for the report-only static baseline."""

import unittest
from pathlib import Path

import static


class StaticReport(unittest.TestCase):
    def test_exclusions(self):
        for path in ("api/client/generated.go", "web/src/workspace-vm-bindings.ts",
                     "internal/pkg/testdata/example.go", "docs/script.js",
                     "scripts/tool.py", "web/vite.config.ts", "examples/entry.go",
                     "web/tests/fixture.mjs", "web/src/api/generated.ts"):
            self.assertIsNone(static.group(Path(path)), path)
        for path in ("internal/x/a_test.go", "web/tests/one.mjs", "scripts/test_foo.py"):
            self.assertEqual(static.group(Path(path)), "tests")
        self.assertEqual(static.group(Path("web/src/console.tsx")), "production")

    def test_only_members_of_cycles(self):
        self.assertEqual(static.cyclic([("a", "b"), ("b", "c"), ("c", "b"),
                                        ("c", "d"), ("e", "e")]), ["b", "c", "e"])
        self.assertEqual(static.cyclic([("top", "leaf")]), [])

    def test_go_scores_keep_receiver_and_file(self):
        text = "42 app (*Server).Foo production/internal/app/foo.go:15:1\n"
        self.assertEqual(static.go_scores(text), [["internal/app/foo.go", 15, "(*Server).Foo", 42]])
        with self.assertRaises(ValueError):
            static.go_scores("invalid")

    def test_only_local_imports(self):
        packages, edges = static.local_imports("root/a fmt root/b\nroot/b os\n")
        self.assertEqual(packages, ["root/a", "root/b"])
        self.assertEqual(edges, [["root/a", "root/b"]])


if __name__ == "__main__":
    unittest.main()
