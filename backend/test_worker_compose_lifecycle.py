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


if __name__ == "__main__": unittest.main()
