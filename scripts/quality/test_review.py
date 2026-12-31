"""Regression cases for paired reviews of pinned static reports."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from review import changes, review_reasons


def sample(scores=(), clones=()):
    return dict(G8=dict(summary=dict(cycleMembers=[]), webImports=[]), tools={"typescript": "5.9.3"}, G2=dict(minLines=6, minTokens=80,
                matches={"tests": [dict(sha256=key) for key in clones]}),
                G3=dict(symbols={"web": [["shell.ts", line, name, score]
                                          for line, name, score in scores]}))


class Review(unittest.TestCase):
    def test_pair_by_symbol_not_line(self):
        old = sample([(10, "equal", 31), (20, "grown", 34), (40, "renamed", 35)])
        new = sample([(15, "equal", 31), (30, "grown", 35), (40, "renamed2", 35),
                      (50, "short", 30)])
        result = changes(old, new)
        self.assertEqual(result["complexity"]["web"],
                         [["shell.ts", 30, "grown", 35], ["shell.ts", 40, "renamed2", 35]])

    def test_count_repeated_sites_and_scores(self):
        old = sample([(10, "cb", 38), (15, "cb", 32)], ["a"])
        new = sample([(10, "cb", 38), (15, "cb", 34)], ["a", "a", "b"])
        result = changes(old, new)
        self.assertEqual(result["complexity"]["web"], [["shell.ts", 15, "cb", 34]])
        self.assertEqual(result["clones"]["tests"], [{"sha256": "a"}, {"sha256": "b"}])

    def test_require_comparable_inputs(self):
        for field, value in [("tools", {}), ("G2", {"minLines": 8, "minTokens": 80})]:
            with self.subTest(field=field), self.assertRaises(ValueError):
                changes(sample(), {**sample(), field: value})

    def test_growth_blocks_checkpoint(self):
        with tempfile.TemporaryDirectory() as directory:
            base, candidate = [Path(directory) / name for name in ("base", "candidate")]
            base.write_text(json.dumps(sample([(1, "existing", 35)])))
            for score, expected in [(35, 0), (36, 1)]:
                candidate.write_text(json.dumps(sample([(4, "existing", score)])))
                result = subprocess.run(
                    [sys.executable, str(Path(__file__).with_name("review.py")), base, candidate],
                    capture_output=True, text=True, check=False)
                self.assertEqual(result.returncode, expected, result.stderr)
                self.assertEqual(bool(json.loads(result.stdout)["complexity"]["web"]), score > 35)

    def test_production_copy_is_not_silently_accepted(self):
        with tempfile.TemporaryDirectory() as directory:
            base, candidate = [Path(directory) / name for name in ("base", "candidate")]
            before, after = sample(), sample()
            before["G2"]["matches"]["production"] = []
            after["G2"]["matches"]["production"] = [{"sha256": "new"}]
            base.write_text(json.dumps(before))
            candidate.write_text(json.dumps(after))
            result = subprocess.run(
                [sys.executable, str(Path(__file__).with_name("review.py")), base, candidate],
                capture_output=True, text=True, check=False)
            self.assertEqual(result.returncode, 1, result.stderr)
            self.assertIn("production", result.stderr)

    def test_transitive_eager_import_and_cycle(self):
        entry = "web/src/main.tsx"
        before, after = sample(), sample()
        before["G8"]["webImports"] = [
            [entry, "shell", "static"], ["shell", "storage", "dynamic"],
            ["storage", "widgets", "static"], ["shell", "widgets", "type"],
            ["unrelated", "other", "dynamic"],
        ]
        after["G8"]["webImports"] = [
            [entry, "shell", "static"], ["shell", "barrel", "static"],
            ["barrel", "storage", "static"], ["storage", "widgets", "static"],
            ["storage", "shell", "static"], ["shell", "other", "static"],
        ]
        after["G8"]["summary"]["cycleMembers"] = ["shell", "storage", "barrel"]
        diff = changes(before, after)
        self.assertEqual(diff["newCycles"], ["barrel", "shell", "storage"])
        self.assertEqual(diff["newlyEager"], ["storage", "widgets"])
        self.assertEqual(len(list(review_reasons(diff))), 2)

    def test_already_shared_modules_and_type_edges_are_safe(self):
        entry = "web/src/main.tsx"
        before, after = sample(), sample()
        before["G8"]["webImports"] = [
            [entry, "shared", "static"], ["shared", "child", "dynamic"],
            [entry, "shared", "dynamic"],
        ]
        after["G8"]["webImports"] = [
            [entry, "shared", "static"], ["shared", "child", "type"],
        ]
        self.assertEqual(changes(before, after)["newlyEager"], [])

    def test_dependency_below_a_lazy_screen(self):
        entry = "web/src/main.tsx"
        before, after = sample(), sample()
        graph = [[entry, "dns", "dynamic"], ["dns", "setup", "static"],
                 ["setup", "dns", "dynamic"], ["setup", "type", "type"]]
        before["G8"]["webImports"] = graph
        after["G8"]["webImports"] = graph + [[entry, "setup", "static"], [entry, "type", "static"]]
        self.assertEqual(changes(before, after)["newlyEager"], ["setup"])
