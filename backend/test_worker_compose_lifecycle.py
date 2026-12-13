import os
import runpy
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch


class ComposeLifecycleTest(unittest.TestCase):
    def test_validates_migrates_then_starts(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))
        with tempfile.TemporaryDirectory() as root:
            Path(root, "compose.yaml").write_text("services: {}")
            calls = []
            def docker(*args, **kwargs):
                calls.append(args)
                return "web" if "--status" in args else ""
            worker["deploy_compose"].__globals__["docker_cli"] = docker
            worker["deploy_compose"].__globals__["report"] = Mock()
            worker["deploy_compose"]({"id": "stagepass", "migrationServices": ["migrate"]}, "dep", root, "abc")
            self.assertIn("--quiet", calls[0])
            self.assertEqual(calls[1][-2:], ("--rm", "migrate"))
            self.assertEqual(calls[2][-3:], ("up", "-d", "--wait"))
            self.assertIn("--status", calls[3])
            self.assertEqual(worker["deploy_compose"].__globals__["report"].call_args.kwargs["status"], "ready")
            self.assertFalse(Path(calls[0][calls[0].index("--env-file") + 1]).exists())

    def test_missing_public_service_cannot_report_success(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))
        with tempfile.TemporaryDirectory() as root:
            Path(root, "compose.release.yaml").write_text("services: {}")
            docker = Mock(return_value="db")
            with patch.dict(worker["deploy_compose"].__globals__, docker_cli=docker, report=Mock()):
                with self.assertRaisesRegex(RuntimeError, "public Compose service"):
                    worker["deploy_compose"]({"id": "app", "composeFile": "compose.release.yaml",
                                             "composePublicService": "web"}, "dep", root, "abc")
            args = docker.call_args.args
            self.assertEqual(Path(args[args.index("-f") + 1]).name, "compose.release.yaml")
            self.assertFalse(Path(args[args.index("--env-file") + 1]).exists())

    def test_runtime_env_file_is_removed_and_not_in_args(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))
        with tempfile.TemporaryDirectory() as root:
            Path(root, "compose.yaml").write_text("services: {}")
            calls = []
            worker["deploy_compose"].__globals__["docker_cli"] = lambda *args, **kwargs: calls.append(args) or ("web" if "--status" in args else "")
            worker["deploy_compose"].__globals__["report"] = Mock()
            worker["deploy_compose"]({"id": "stagepass", "envVars": {"DB_PASSWORD": "never-log-me"}}, "dep", root, "abc")
            self.assertFalse((Path(root) / ".nanovercel.compose.env").exists())
            self.assertNotIn("never-log-me", repr(calls))

    def test_empty_running_service_report_fails_and_cleans_up(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))
        with tempfile.TemporaryDirectory() as root:
            Path(root, "compose.yaml").write_text("services: {}")
            worker["deploy_compose"].__globals__["docker_cli"] = lambda *args, **kwargs: ""
            worker["deploy_compose"].__globals__["report"] = Mock()
            with self.assertRaises(RuntimeError): worker["deploy_compose"]({"id": "stagepass"}, "dep", root, "abc")
            self.assertFalse((Path(root) / ".nanovercel.compose.env").exists())


    def test_verify_progress_identifies_route_sync_failure(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["deploy_compose"].__globals__
        with tempfile.TemporaryDirectory() as root:
            Path(root, "compose.yaml").write_text("services: {}")
            report = Mock()
            with patch.dict(worker, docker_cli=Mock(return_value="web"), report=report,
                            verify_project_health=Mock(), sync_machine_config=Mock(side_effect=TimeoutError)):
                with self.assertRaises(TimeoutError):
                    worker["deploy_compose"]({"id": "app", "composePublicService": "web"}, "dep", root, "abc")
            self.assertEqual(report.call_args.args[1], "verify")
            self.assertIn("Caddy", report.call_args.args[2])
            self.assertNotIn("status", report.call_args.kwargs)

    def test_final_report_retries_only_transient_failures(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["report"].__globals__
        denied = worker["urllib"].error.HTTPError("https://example.invalid", 401, "Denied", {}, None)
        for status, error, count in [("ready", ConnectionResetError(), 3), ("failed", TimeoutError(), 3),
                                     ("ready", denied, 1), ("", TimeoutError(), 1)]:
            post = Mock(side_effect=[error, error, {}])
            with patch.dict(worker, api_post=post), patch("time.sleep"), patch("builtins.print"):
                worker["report"]("dep", "verify", status=status)
            self.assertEqual(post.call_count, count)

    def test_config_read_recovers_before_applying_routes(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["apply_machine_config"].__globals__
        post = Mock(side_effect=[ConnectionResetError(), {"projects": []}])
        with patch.dict(worker, api_post=post, render_caddy_config=Mock(side_effect=ValueError("stop before write"))), patch("time.sleep"):
            with self.assertRaisesRegex(ValueError, "stop before write"):
                worker["apply_machine_config"]()
        self.assertEqual(post.call_count, 2)

    @patch("socket.create_connection")
    def test_tls_check_uses_loopback_and_actual_domain(self, connect):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))
        config = {"projects": [{"id": "app", "host": "app.example.org"}]}
        check = worker["compose_tls_status"]
        self.assertEqual(check("other", config), "")
        connect.assert_not_called()
        connect.side_effect = OSError()
        self.assertIn("WARNING", check("app", config))
        connect.assert_called_once_with(("127.0.0.1", 443), timeout=4)
        connect.side_effect = None
        with patch.object(worker["TLS_CONTEXT"], "wrap_socket") as wrap:
            self.assertIn("valid certificate", check("app", config))
            self.assertEqual(wrap.call_args.kwargs["server_hostname"], "app.example.org")


if __name__ == "__main__": unittest.main()
