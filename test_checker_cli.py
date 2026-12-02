import hashlib
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent


class CheckerPreflight(unittest.TestCase):
    def test_dry_run_and_failure_ownership(self):
        with tempfile.TemporaryDirectory() as root:
            script = Path(root) / 'check.py'
            artifact = Path(root) / 'result.txt'
            artifact.write_text('actual')
            body = """
def make_fixture(outputs, valid):
    outputs['x'].write_text('pass' if valid else 'fail')
    return 'status mismatch'

def check(outputs):
    return [] if outputs['x'].read_text() == 'pass' else ['status mismatch']
"""
            def package(module):
                data = module + f"\nRIVET_OUTPUTS = {{'x': {str(artifact)!r}}}\n" + (HERE / 'checker_cli.py').read_text()
                script.write_text(data)
                return hashlib.sha256(data.encode()).hexdigest()

            def run(*args):
                return subprocess.run([sys.executable, *args], capture_output=True, text=True)

            digest = package(body)
            for stub in ('valid', 'invalid'):
                result = run(script, '--dry-run', '--stub', stub)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(json.loads(result.stdout)['stub'], stub)
            self.assertEqual(artifact.read_text(), 'actual')
            self.assertEqual(run(script).returncode, 1)
            self.assertEqual(run(script, '--dry-run').returncode, 2)
            def preflight(digest):
                return run(HERE / 'check_runner.py', script, digest, script, 'calibrate')
            self.assertEqual(preflight(digest).returncode, 0)
            for replacement in ('[]', "['unrelated']", '1 / 0'):
                digest = package(body.replace("else ['status mismatch']", 'else ' + replacement))
                result = preflight(digest)
                self.assertEqual(result.returncode, 70, result.stderr)
                record = json.loads(script.with_suffix('.preflight.json').read_text())
                self.assertEqual(record['sha256'], digest)
                self.assertEqual([c['passed'] for c in record['cases']], [True, False])
            script.write_text(body)
            self.assertEqual(preflight(digest).returncode, 78)
