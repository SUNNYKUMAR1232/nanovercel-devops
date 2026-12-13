import os
import runpy
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch


class DockerTests(unittest.TestCase):
    def setUp(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            self.agent = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["docker_action"].__globals__
        self.cli = self.agent["docker_cli"] = Mock(return_value="true")

    def test_protection_and_target(self):
        for target in ["-a", "a" * 64]:
            with self.assertRaises(ValueError):
                self.agent["docker_action"]({"action": "remove", "target": target})
        self.assertEqual(self.cli.call_count, 1)
        self.cli.return_value = ""
        self.agent["docker_action"]({"action": "remove", "target": "a" * 64})
        self.cli.assert_called_with("rm", "a" * 64, timeout=60)

    def test_rollback(self):
        self.agent["report"] = Mock()
        self.agent["verify_project_health"] = Mock(side_effect=RuntimeError("unhealthy"))
        self.cli.side_effect = lambda action, *args, **kw: {"ps": "old", "create": "new"}.get(action, "")
        with self.assertRaisesRegex(RuntimeError, "unhealthy"):
            self.agent["deploy_container"]({"id": "app", "port": 8080, "stack": "docker-image",
                                            "startCmd": "example/app:latest"}, "deploy", ".", "")
        self.assertEqual([c.args for c in self.cli.call_args_list[-2:]], [("rm", "-f", "new"), ("start", "old")])

    def test_resource_ownership(self):
        self.cli.return_value = ""
        with self.assertRaises(ValueError):
            self.agent["docker_action"]({"action": "remove-volume", "target": "external"})
        self.assertEqual(self.cli.call_count, 1)
        self.cli.return_value = "true"
        self.agent["docker_action"]({"action": "remove-network", "target": "my-net"})
        self.cli.assert_called_with("network", "rm", "my-net")

    def test_compose_approval(self):
        self.agent["approved_stacks"] = Mock(return_value=["site"])
        with self.assertRaises(ValueError):
            self.agent["docker_action"]({"action": "stack-up", "target": "other"})
        with self.assertRaises(ValueError):
            self.agent["docker_action"]({"action": "stack-stop", "target": "site"})
        self.cli.return_value = ""
        self.agent["docker_action"]({"action": "stack-up", "target": "site"})
        self.assertEqual(self.cli.call_args.args[-4:], ("up", "-d", "--build", "--wait"))

    def test_inventory_metrics(self):
        self.cli.side_effect = ["abc|site|test|Up||group", "abc|2% CPU", "test | 10MB", "network", "volume"]
        data = self.agent["docker_inventory"]()
        self.assertEqual(data["containers"][0]["usage"], "2% CPU")
        self.assertEqual(data["containers"][0]["stack"], "group")

    def test_env_detection_imports_values_and_reads_example_keys(self):
        with tempfile.TemporaryDirectory() as root:
            work = Path(root)
            (work / ".env").write_text("DATABASE_URL=postgres://db\nEMPTY=\n", encoding="utf-8")
            (work / ".env.example").write_text("DATABASE_URL=\nJWT_SECRET=change-me\n", encoding="utf-8")
            self.assertEqual(self.agent["load_repository_env"](root), {"DATABASE_URL": "postgres://db"})
            self.assertEqual(self.agent["load_repository_env_example"](root), ["DATABASE_URL", "JWT_SECRET"])

    def test_env_example_is_generated_without_values(self):
        with tempfile.TemporaryDirectory() as root:
            self.assertTrue(self.agent["ensure_env_example"](root, {"JWT_SECRET": "secret", "PORT": "3000"}))
            content = (Path(root) / ".env.example").read_text(encoding="utf-8")
            self.assertIn("JWT_SECRET=", content)
            self.assertNotIn("JWT_SECRET=secret", content)

    @patch("os.path.isfile", return_value=True)
    @patch("subprocess.run")
    def test_vm_to_docker_recovery(self, run, _file):
        run.return_value.returncode = 0
        self.agent["report"] = Mock()
        self.agent["verify_project_health"] = Mock(side_effect=RuntimeError("bad health"))
        self.cli.side_effect = lambda action, *args, **kw: "candidate" if action == "create" else ""
        with self.assertRaisesRegex(RuntimeError, "bad health"):
            self.agent["deploy_container"]({"id": "app", "port": 8080, "stack": "docker-image",
                                            "startCmd": "example/app:v1"}, "deploy", ".", "")
        self.assertEqual([c.args[0][1] for c in run.call_args_list], ["is-active", "stop", "start"])
        self.cli.assert_called_with("rm", "-f", "candidate")

    @patch("os.path.exists", return_value=True)
    @patch("shutil.which", return_value="docker")
    @patch("subprocess.run")
    def test_docker_to_vm_recovery(self, run, _which, _exists):
        self.agent["report"] = Mock()
        self.agent["write_service"] = Mock()
        self.agent["verify_project_health"] = Mock(side_effect=RuntimeError("bad health"))
        self.agent["project_containers"] = Mock(return_value=["old"])
        with self.assertRaisesRegex(RuntimeError, "bad health"):
            self.agent["launch_vm"]({"id": "site"}, ".", ".", "deploy", "")
        run.assert_called_once_with(["systemctl", "disable", "--now", "nv-site.service"], check=False, timeout=60)
        self.assertEqual([c.args for c in self.cli.call_args_list], [("stop", "old"), ("start", "old")])
