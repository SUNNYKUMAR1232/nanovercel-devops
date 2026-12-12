import os
import runpy
import threading
import unittest
from pathlib import Path
from unittest.mock import Mock, patch


class ParallelTest(unittest.TestCase):
    def test_concurrent_and_legacy_claims(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy",
                        NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            fill = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["fill_slots"]
        worker = fill.__globals__
        for parallel, count in [(True, 2), (None, 1)]:
            gate = threading.Event()
            started = [threading.Event() for _ in range(count)]

            def run(job):
                started[int(job["deploymentId"])].set()
                gate.wait(5)

            claim = Mock(side_effect=[
                {"parallel": parallel, "job": {"deploymentId": str(i), "project": {"id": str(i)}}}
                for i in range(count)])
            with patch.dict(worker, api_post=claim, run_job=run, build_memory=lambda: 8192):
                with worker["ThreadPoolExecutor"](max_workers=2) as pool:
                    try:
                        fill(pool, 2)
                        fill(pool, 2)
                        self.assertTrue(all(event.wait(2) for event in started))
                        self.assertEqual(len(worker["active_jobs"]), count)
                        self.assertEqual(claim.call_count, count)
                    finally:
                        gate.set()
                self.assertFalse(worker["active_jobs"])
