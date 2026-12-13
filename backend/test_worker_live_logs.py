import io
import os
from pathlib import Path
import runpy
import threading
import unittest
from unittest.mock import Mock, patch


class LiveLogs(unittest.TestCase):
    def setUp(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy",
                        NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            self.worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["main"].__globals__
        self.report = self.worker["report"] = Mock()

    def test_sparse_line_flushes_before_eof(self):
        sent = threading.Event()
        self.report.side_effect = lambda *_: sent.set()

        lines = iter(["first\n", "last\n", ""])

        def output(_):
            line = next(lines)
            if line == "last\n" and not sent.wait(3):
                raise AssertionError("waited for EOF")
            return line

        process = Mock()
        process.stdout.readline.side_effect = output
        list(self.worker["live_output"](process, "dep", "git", 5))
        self.assertEqual([c.args[2] for c in self.report.call_args_list], ["first\n", "last\n"])

    def test_burst_redaction_and_limits(self):
        self.worker["job_context"].project = {"envVars": {"JWT_SECRET": "sensitive"}}
        process = Mock(stdout=io.StringIO("sensitive dummy https://user:pass@example.org\n" +
                                         "x" * 10000 + "\n" + "progress\n" * 2000))
        list(self.worker["live_output"](process, "dep", "start", 5))
        chunks = [c.args[2] for c in self.report.call_args_list]
        text = "".join(chunks)
        self.assertNotRegex(text, "sensitive|dummy|user:pass|xxxxx")
        self.assertEqual(text.count("progress"), 2000)
        self.assertTrue(1 < len(chunks) < 10)

    def test_cancel_and_timeout_stop_process(self):
        cancelled = self.worker["DeploymentCancelled"]
        for timeout, error in [(0, TimeoutError), (5, cancelled)]:
            process = Mock(stdout=io.StringIO("building\n"))
            process.poll.return_value = None
            self.report.side_effect = cancelled()
            with patch.object(os, "killpg", create=True) as kill, patch("signal.SIGKILL", 9, create=True), self.assertRaises(error):
                list(self.worker["live_output"](process, "dep", "build", timeout))
            kill.assert_called_once_with(process.pid, 9)
