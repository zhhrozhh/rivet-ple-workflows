import unittest
from pathlib import Path

from task_plan import compile_tasks, ready_batch


def node(name, inputs=(), apps=(), delivers=(), milestone="baseline"):
    return {"id": name, "worker": "general", "milestone": milestone,
            "sources": [], "requirements": [], "inputs": list(inputs), "after": [], "apps": list(apps),
            "outputs": [{"id": name, "filename": "data.json", "delivers": list(delivers)}],
            "checks": [{"output": name}]}


def compile_plan(*tasks):
    intake = {"file_catalog": {"files": []}, "constraints": [], "deliverables": [{"target": "package"}]}
    return compile_tasks({"tasks": list(tasks)}, intake, Path("/tmp/job"), ["general"], ["cad"])


class DispatchTest(unittest.TestCase):
    def test_parallelism_dependency_locks_failure_and_capacity(self):
        plan = compile_plan(node("scan", apps=["cad"]), node("survey", apps=["cad"]), node("wind"),
                            node("ship", ["scan", "survey", "wind"], delivers=["package"]),
                            node("optimize", milestone="refinement", delivers=["package"]))
        self.assertEqual(ready_batch(plan, {}, 3), ["scan", "wind"])
        self.assertEqual(ready_batch(plan, {"scan": "running"}, 1), [])
        self.assertEqual(ready_batch(plan, {"scan": "running"}, 3), ["wind"])
        self.assertEqual(ready_batch(plan, {"scan":"failed","survey":"succeeded","wind":"succeeded"}, 3), [])
        done = {k:"succeeded" for k in ("scan","survey","wind")}
        self.assertEqual(ready_batch(plan, done, 3), ["ship"])
        self.assertEqual(ready_batch(plan, dict(done, ship="succeeded"), 3), ["optimize"])
        paths = [t["outputs"][0]["path"] for t in plan["tasks"]]
        self.assertEqual(len(paths), len(set(paths)))

    def test_reject_broken_graphs(self):
        for inputs, message in [
            ([node("ship", ["ship"], delivers=["package"])], "cycle"),
            ([node("ship", ["absent"], delivers=["package"])], "unknown input"),
            ([node("ship")], "missing baseline"),
            ([node("ship", ["opt"], delivers=["package"]), node("opt", milestone="refinement")], "baseline depends"),
            ([node("ship", delivers=["package"]), node("a", delivers=["package"], milestone="refinement"),
              node("b", delivers=["package"], milestone="refinement")], "unordered publishers")]:
            with self.subTest(message=message), self.assertRaisesRegex(ValueError, message):
                compile_plan(*inputs)


if __name__ == "__main__":
    unittest.main()
