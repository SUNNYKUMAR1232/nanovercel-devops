import os
import runpy
import unittest
import urllib.error
from pathlib import Path
from unittest.mock import MagicMock, patch


class HealthTest(unittest.TestCase):
    def setUp(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy",
                        NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            self.check = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["verify_project_health"]
        self.elapsed = 0
        clock = MagicMock()
        clock.monotonic.side_effect = lambda: self.elapsed
        clock.sleep.side_effect = lambda delay: setattr(self, "elapsed", self.elapsed + delay)
        self.check.__globals__["time"] = clock
        self.project = {"port": 3000, "healthPath": "/ready"}

    def test_last_project_removal_leaves_no_caddy_site(self):
        render = self.check.__globals__["render_caddy_config"]
        config = {"mainDomain": "example.org", "projects": [{"id": "app", "port": 3000}]}
        self.assertIn("app.example.org {", render(config))
        config["projects"].clear()
        self.assertFalse([line for line in render(config).splitlines()
                          if line.strip() and not line.startswith("#")])

    @patch("http.client.HTTPConnection")
    def test_local_report_stays_on_loopback(self, connect):
        probe = self.check.__globals__["probe_local"]
        check = {"port": 3000, "path": "/ready"}
        conn = connect.return_value
        conn.getresponse.return_value.status = 302
        self.assertEqual(probe(check)["code"], 302)
        connect.assert_called_once_with("127.0.0.1", 3000, timeout=2)
        conn.request.assert_called_once_with("GET", "/ready")
        conn.close.assert_called_once()
        conn.request.side_effect = TimeoutError()
        self.assertEqual(probe(check)["code"], 0)
        self.assertIsNone(probe({"port": 3000, "path": "//other.example"}))

    @patch("urllib.request.urlopen")
    def test_late_start_and_warmup(self, fetch):
        def probe(request, timeout):
            self.assertEqual(request.full_url, "http://127.0.0.1:3000/ready")
            if self.elapsed < 48:
                raise ConnectionRefusedError()
            if self.elapsed < 75:
                raise urllib.error.HTTPError(request.full_url, 503, "", {}, None)
            response = MagicMock()
            response.__enter__.return_value.status = 200
            return response
        fetch.side_effect = probe
        self.check(self.project)
        self.assertGreaterEqual(self.elapsed, 75)

    @patch("urllib.request.urlopen")
    def test_persistent_error(self, fetch):
        fetch.side_effect = urllib.error.HTTPError("", 500, "", {}, None)
        with self.assertRaisesRegex(RuntimeError, "20.0s .*HTTP 500"):
            self.check(self.project)
        self.assertLess(fetch.call_count, 12)
