import json
from pathlib import Path
import tempfile
import unittest

from check_compatibility import compare, previous_release


class ReleaseSelection(unittest.TestCase):
    def test_uses_last_published_commit_including_prereleases(self):
        def run(number, tag, result="success"):
            return dict(id=number, head_branch=tag, conclusion=result, event="push",
                        updated_at=str(number), head_sha=f"sha-{number}")

        runs = [run(2, "v1.0.0-rc.2"), run(1, "v1.0.0-rc.1"), run(3, "v1.0.0", "failure"),
                run(4, "v2.0.0"), run(5, "main"), run(6, "v1.0.1")]
        def published(item):
            return item["id"] != 4

        self.assertEqual(previous_release(runs, "refs/tags/v1.0.1", published), ("v1.0.0-rc.2", "sha-2"))
        self.assertEqual(previous_release(runs, "refs/heads/main", published), ("v1.0.1", "sha-6"))
        self.assertIsNone(previous_release([], "", published))


class ContractChanges(unittest.TestCase):
    def test_addition_is_compatible_and_required_request_or_removed_operation_fails(self):
        spec = json.loads(Path("api/openapi.json").read_text())
        with tempfile.TemporaryDirectory() as directory:
            base = Path(directory) / "base.json"
            current = Path(directory) / "current.json"
            base.write_text(json.dumps(spec))
            operation = spec["paths"]["/api/v1/inventory"]["get"]
            parameter = {"name": "extra", "in": "query", "required": False, "schema": {"type": "string"}}
            operation["parameters"].append(parameter)
            current.write_text(json.dumps(spec))
            self.assertEqual(compare(base, current).returncode, 0)
            parameter["required"] = True
            current.write_text(json.dumps(spec))
            result = compare(base, current)
            self.assertEqual(result.returncode, 1)
            self.assertIn("new-required-request-parameter", result.stdout)
            del spec["paths"]["/api/v1/inventory"]
            current.write_text(json.dumps(spec))
            result = compare(base, current)
            self.assertEqual(result.returncode, 1)
            self.assertIn("api-path-removed", result.stdout)


if __name__ == "__main__":
    unittest.main()
