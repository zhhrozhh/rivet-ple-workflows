import hashlib
import json
from pathlib import Path
import tempfile
import unittest

from task_review import resolve_pointer, validate_review


class TaskReviewTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = Path(tmp.name)
        plan = self.dir / "task_plan.json"
        plan.write_text(json.dumps({"tasks": [{"id": "draft", "inputs": []}]}))
        self.digest = hashlib.sha256(plan.read_bytes()).hexdigest()
        (self.dir / "intake.json").write_text('{"file_catalog":{"files":[{"path":"/src/data"}]}}')
        self.issue = {"plan_refs":["/tasks/0/inputs"], "evidence":[
            {"source":"intake.json","locator":"/file_catalog/files/0/path"}]}
        self.report = {"reviewed_tasks":["draft"],"issues":[self.issue]}

    def test_binding(self):
        saved = validate_review(self.report, self.dir, self.digest)
        self.assertEqual(saved["plan_sha256"], self.digest)
        self.assertEqual(self.issue["task_ids"], ["draft"])
        self.assertEqual(self.issue["id"], "R001")

    def test_bad_references(self):
        for ref in ["/tasks/1", "/tasks/-1", "/tasks/00", "/tasks/0/absent", "/tasks/~2", "tasks"]:
            with self.subTest(ref=ref), self.assertRaises(ValueError):
                self.issue["plan_refs"] = [ref]
                validate_review(self.report, self.dir, self.digest)
        self.assertEqual(resolve_pointer({"a/b":{"~":26}}, "/a~1b/~0"), 26)

    def test_input_changes_and_evidence(self):
        with self.assertRaisesRegex(ValueError,"changed"):
            validate_review(self.report, self.dir, "obsolete")
        self.issue["evidence"][0]["source"] = "outside-catalog"
        with self.assertRaisesRegex(ValueError,"unknown evidence"):
            validate_review(self.report, self.dir, self.digest)

    def test_focused_scope(self):
        report = {"reviewed_tasks": [], "issues": []}
        with self.assertRaises(ValueError):
            validate_review(report, self.dir, self.digest)
        self.assertEqual(validate_review(report, self.dir, self.digest, focused=True)["review_scope"],
                         "lesson_patterns_only")
        report["issues"] = [self.issue]
        with self.assertRaisesRegex(ValueError, "outside reviewed_tasks"):
            validate_review(report, self.dir, self.digest, focused=True)
