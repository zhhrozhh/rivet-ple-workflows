import json
from pathlib import Path
import tempfile
import unittest
from candidates import candidate_operation
from task_plan import validate_candidate_policies


class CandidateTest(unittest.TestCase):
    def test_publish_rollback_select_and_invalidate(self):
        with tempfile.TemporaryDirectory() as d:
            root=Path(d)
            target=root/"published.zip"
            target.write_bytes(b"original")
            private=root/"private.zip"
            metrics=root/"metrics.json"
            req={"policy":{"files":[{"target":str(target),"output":"zip"}],
                           "metrics":[{"name":n,"role":r,"unit":u,"output":"metrics","pointer":"/"+n}
                           for n,r,u in [("cost","minimize","USD"),("margin","guard_min","ratio")]]},
                 "outputs":{"zip":str(private),"metrics":str(metrics)},"evidence":"independent verification"}
            def act(action,**kw):
                return candidate_operation(root/"candidates",{**req,"action":action,**kw})
            def accept(name,cost,margin):
                private.write_text(name)
                metrics.write_text(json.dumps({"cost":cost,"margin":margin}))
                return act("accept",id=name,milestone="baseline" if name=="first" else "refinement")
            act("begin")
            self.assertEqual(accept("first",100,1)["selected"],"first")
            self.assertEqual(accept("unsafe",80,0.9)["selected"],"first")
            self.assertEqual(accept("worse",110,1)["selected"],"first")
            self.assertEqual(accept("tie",100,1)["selected"],"first")
            self.assertEqual(accept("better",90,1)["selected"],"better")
            target.write_text("interrupted worker")
            act("restore")
            self.assertEqual(target.read_text(),"better")
            act("reconcile",eligible=["first","unsafe","worse","tie"])
            self.assertEqual(target.read_text(),"first")
            act("reconcile",eligible=[])
            self.assertEqual(target.read_text(),"original")
            metrics.write_text('{"cost":false,"margin":1}')
            with self.assertRaisesRegex(ValueError,"finite"):
                act("measure")
            self.assertEqual(target.read_text(),"original")

    def test_plan_rejects_unbound_candidate(self):
        with self.assertRaisesRegex(ValueError,"requires a candidate policy"):
            validate_candidate_policies([],{"package.zip":{"a","b"}},Path("/tmp/job"),"1.2")
        validate_candidate_policies([],{"package.zip":{"a","b"}},Path("/tmp/job"),"1.1")
