import hashlib
import json
from pathlib import Path
import tempfile
import unittest

# The runner combines the same workspace scripts before invoking the helpers.
def batch_runtime():
    ns = {"__name__": "checkpoint_test"}
    for name in ("check_intake", "task_review", "final_batches"):
        path = Path(__file__).with_name(name + ".py")
        exec(compile(path.read_text(), str(path), "exec"), ns)
    return ns


class BatchTest(unittest.TestCase):
    def test_failed_update_keeps_previous_batch_and_retries_are_idempotent(self):
        run = batch_runtime()
        schema = json.loads(Path(__file__).with_name("final_task_plan.schema.json").read_text())
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            draft = b'{"tasks":[{"goal":"old"}]}'
            (directory / "task_plan.json").write_bytes(draft)
            review = json.dumps({"plan_sha256": hashlib.sha256(draft).hexdigest(),
                                 "issues": [{"id": "R001"}]}).encode()
            (directory / "task_review.json").write_bytes(review)
            with run["batch_store"](directory, hashlib.sha256(review).hexdigest()) as root:
                edit = {"path": "/tasks/0/goal", "issue_ids": ["R001"], "value_json": '"new"'}
                batch = {"batch_id": "part", "decisions": [], "edits": [edit]}
                save = lambda req: run["stage_batch"](root, directory, req, schema)
                receipt = save(batch)
                self.assertEqual(receipt, save(batch))
                with self.assertRaises(ValueError):
                    save(dict(batch, edits=[dict(edit, value_json="[")]))
                with self.assertRaisesRegex(ValueError, "existing revision"):
                    save(dict(batch, edits=[]))
                self.assertEqual(run["collect_batches"](root)["edits"], [edit])
                save(dict(batch, edits=[], replaces=receipt["revision"]))
                self.assertEqual(run["collect_batches"](root)["edits"], [])
            (directory / "task_plan.json").write_bytes(b"{}")
            with self.assertRaisesRegex(ValueError, "version changed"):
                with run["batch_store"](directory, hashlib.sha256(review).hexdigest()):
                    self.fail("accepted changed draft")
