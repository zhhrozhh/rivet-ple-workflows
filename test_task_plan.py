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


class RuleTest(unittest.TestCase):
    def test_interval_boundary_provenance(self):
        task = node("ship")
        rule = {"operation": "interval_count", "basis_kind": "derived",
                "reference_indices": ["0"], "assumptions": []}
        task["checks"][0]["rule"] = rule
        plan = {"schema_version": "1.1", "tasks": [task]}
        intake = {"references": [{"quote": "at most eight units apart"}], "constraints": [],
                  "deliverables": [], "file_catalog": {"files": []}}
        with self.assertRaisesRegex(ValueError, "endpoint coverage"):
            compile_tasks(plan, intake, Path("/tmp/example"), ["general"], [])
        rule.update(basis_kind="unresolved", assumptions=["End offsets unspecified"])
        compile_tasks(plan, intake, Path("/tmp/example"), ["general"], [])
        rule.update(basis_kind="derived", boundary_reference_indices=["1"])
        with self.assertRaisesRegex(ValueError, "outside intake"):
            compile_tasks(plan, intake, Path("/tmp/example"), ["general"], [])
        intake["references"].append({"quote": "one item at each end"})
        compile_tasks(plan, intake, Path("/tmp/example"), ["general"], [])

    def test_fixed_predicates(self):
        from task_plan import check_predicate
        doc = {"rows":[{"id":"a","x":3},{"id":"b","x":7}],"unit":"ft"}
        def check(pointer, operator, expected):
            return check_predicate(doc, dict(pointer=pointer, operator=operator, expected_json=expected))
        for p, op, expected in [("/rows/*/id","unique","true"),("/rows/*","count","2"),
                                ("/unit","equals",'"ft"'),("/rows/*/x","at_most","7"),
                                ("/rows/*/x","at_least","3"),("/rows","type",'"array"')]:
            self.assertIsNone(check(p,op,expected))
        self.assertIn("7",check("/rows/*/x","at_most","6"))
        self.assertIn("cannot select",check("/rows/*/missing","equals","null"))
        doc["rows"][1]["id"]="a"
        self.assertIn("duplicates",check("/rows/*/id","unique","true"))

    def test_cross_artifact_comparison_and_dependency_contract(self):
        from task_plan import check_predicate
        pred = dict(pointer="/summary/*", operator="equals_artifact",
                    expected_json='{"artifact":"source","pointer":"/rows/*"}')
        task = node("report", inputs=["source"])
        source = node("source")
        for t in (task, source):
            t["checks"][0]["rule"] = dict(operation="other", basis_kind="explicit", reference_indices=["0"])
        task["checks"][0]["rule"]["predicates"] = [pred]
        plan = {"schema_version":"1.1","tasks":[task, source]}
        intake = dict(references=[{}], deliverables=[], constraints=[], file_catalog={"files":[]})
        compile_tasks(plan, intake, Path("/tmp/test"), ["general"], [])
        self.assertEqual(task["depends_on"], ["source"])
        for a, b, ok in [([1,2],[1,2],True), ([1,2],[2,1],False),
                         ([{"v":True}],[{"v":1}],False), ([],[],False)]:
            self.assertEqual(check_predicate({"summary":a}, pred, {"source":{"rows":b}}) is None, ok)
        task["inputs"].clear()
        with self.assertRaisesRegex(ValueError, "different declared"):
            compile_tasks(plan, intake, Path("/tmp/test"), ["general"], [])
