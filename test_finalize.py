import hashlib
import json
import tempfile
import unittest
from pathlib import Path

from check_intake import schema_errors
from task_plan import compile_tasks
from task_review import resolve_pointer
from test_task_plan import node


# The harness sends these helpers to the task container as a single script.
namespace = dict(schema_errors=schema_errors, resolve_pointer=resolve_pointer,
                 compile_tasks=compile_tasks)
exec(Path(__file__).with_name("finalize.py").read_text(), namespace)
finalize = namespace["finalize"]


class FinalizeTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.directory = Path(tmp.name)
        self.intake = {"constraints": [], "file_catalog": {"files": []},
                       "deliverables": [{"target": "package"}]}
        self.catalog = {"workers": ["general"], "apps": []}
        row = node("ship", delivers=["package"])
        row["title"] = "draft title"
        plan = compile_tasks({"tasks": [row]}, self.intake, self.directory, ["general"], [])
        self.before = json.dumps(plan).encode()
        review = {"issues": [{"id": "R001"}],
                  "plan_sha256": hashlib.sha256(self.before).hexdigest()}
        raw = json.dumps(review).encode()
        (self.directory / "task_plan.json").write_bytes(self.before)
        (self.directory / "task_review.json").write_bytes(raw)
        (self.directory / "intake.json").write_text(json.dumps(self.intake))
        self.digest = hashlib.sha256(raw).hexdigest()
        self.decision = dict(issue_id="R001", verdict="partial", action="fix", severity="minor",
                             evidence=[dict(source="task_plan.json", locator="/tasks/0/title")])
        self.edit = dict(issue_ids=["R001"], path="/tasks/0/title", value_json='"final title"')

    def apply(self, decisions, edits):
        # The production task schema is exercised by the native harness test.
        schema = dict(type="object", required=["tasks"], properties={}, additionalProperties=True)
        return finalize(dict(decisions=decisions, edits=edits), self.directory,
                        self.digest, schema, self.catalog)

    def test_partial_fix_preserves_draft_and_recompiles(self):
        result = self.apply([self.decision], [self.edit])
        self.assertEqual(result["tasks"][0]["title"], "final title")
        self.assertEqual(result["tasks"][0]["depends_on"], [])
        self.assertEqual((self.directory / "task_plan.json").read_bytes(), self.before)

    def test_retain_and_disallow_unjustified_edits(self):
        decision = dict(self.decision, verdict="false_positive", severity="none", action="retain")
        result = self.apply([decision], [])
        self.assertEqual(result["tasks"], json.loads(self.before)["tasks"])
        with self.assertRaisesRegex(ValueError, "fix decisions"):
            self.apply([decision], [self.edit])

    def test_reject_invalid_changes(self):
        for decisions, edits, message in [
            ([], [], "every review issue"),
            ([self.decision] * 2, [], "every review issue"),
            ([self.decision], [], "missing edit"),
            ([self.decision], [self.edit] * 2, "overlapping"),
            ([self.decision], [dict(self.edit, path="/tasks/0/after", value_json='["ship"]')], "cycle"),
        ]:
            with self.subTest(message=message), self.assertRaisesRegex(ValueError, message):
                self.apply(decisions, edits)
        (self.directory / "task_review.json").write_text('{"issues":[]}')
        with self.assertRaisesRegex(ValueError, "review changed"):
            self.apply([self.decision], [self.edit])
