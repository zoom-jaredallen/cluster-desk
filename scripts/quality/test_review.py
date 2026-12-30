"""Regression cases for paired reviews of pinned static reports."""
import unittest
from review import changes


def sample(scores=(), clones=()):
    return dict(tools={"typescript": "5.9.3"}, G2=dict(minLines=6, minTokens=80,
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
        import json
        from pathlib import Path
        import subprocess
        import sys
        import tempfile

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
