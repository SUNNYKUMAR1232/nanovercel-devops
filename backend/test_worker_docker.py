import os
import runpy
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch


class DockerTests(unittest.TestCase):
    def test_service_stop_uses_project_container(self):
        self.agent["report"] = Mock()
        self.agent["project_containers"] = Mock(return_value=["a"*64])
        self.cli.return_value = "false"
        self.agent["run_job"]({"deploymentId": "d", "action": "stop", "project": {"id": "app", "stack": "docker"}})
        self.cli.assert_called_with("stop", "a"*64, timeout=60)

    def test_cancel_before_launch(self):
        self.agent["api_post"] = Mock(return_value={"cancelled": True})
        with self.assertRaises(self.agent["DeploymentCancelled"]):
            self.agent["report"]("d", "systemd")

    def setUp(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            self.agent = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["docker_action"].__globals__
        self.cli = self.agent["docker_cli"] = Mock(return_value="true")

    @patch("os.path.isdir", return_value=True)
    @patch("shutil.disk_usage")
    def test_storage_pressure_only_prunes_old_build_cache(self, usage, _isdir):
        gib = 1024**3
        healthy = Mock(total=20*gib, used=10*gib, free=10*gib)
        low = Mock(total=20*gib, used=19*gib, free=gib)
        self.agent["report"] = Mock()
        usage.side_effect = [healthy, healthy, healthy, low, healthy]
        self.agent["prepare_build_storage"]("deploy")
        self.cli.assert_not_called()
        self.agent["prepare_build_storage"]("deploy")
        self.cli.assert_called_once_with("builder", "prune", "--force", "--filter", "until=168h", timeout=120)
        self.assertIn("10.0 GiB free on /var/lib/containerd", self.agent["report"].call_args.args[2])

    @patch("shutil.disk_usage", return_value=Mock(total=100, used=90, free=10))
    def test_prune_failure_does_not_cancel_build(self, _usage):
        self.agent["report"] = Mock()
        self.cli.side_effect = RuntimeError("unsupported")
        self.agent["prepare_build_storage"]("deploy")
        self.assertIn("Continuing build", self.agent["report"].call_args.args[2])

    def test_cleanup_scope_and_summary(self):
        cid = "a" * 64
        self.cli.side_effect = [cid + "|\n" + "b" * 64 + "|TRUE", cid, "deleted\n1 GB", "2 MB"]
        result = self.agent["docker_action"]({"action": "cleanup", "target": "unused"})
        commands = [c.args for c in self.cli.call_args_list]
        self.assertIn("status=exited", commands[0])
        self.assertEqual(commands[1:], [
            ("rm", cid),
            ("image", "prune", "--all", "--force", "--filter", "label!=nanovercel.protected=true"),
            ("builder", "prune", "--all", "--force"),
        ])
        self.assertIn("1 GB", result)
        self.assertIn("2 MB", result)

    def test_cleanup_excludes_jobs_and_releases_gate_after_failure(self):
        with self.assertRaises(ValueError):
            self.agent["docker_action"]({"action": "cleanup", "target": "volumes"})
        with patch.dict(self.agent["active_jobs"], {"deployment": ("site", True)}):
            with self.assertRaisesRegex(RuntimeError, "deployments"):
                self.agent["clean_docker_storage"]()
        with self.agent["claim_gate"]:
            self.agent["fill_slots"](Mock(), 2)
            with self.assertRaisesRegex(RuntimeError, "Retry"):
                self.agent["clean_docker_storage"]()
        self.cli.assert_not_called()
        self.cli.side_effect = RuntimeError("offline")
        with self.assertRaisesRegex(RuntimeError, "offline"):
            self.agent["clean_docker_storage"]()
        self.assertFalse(self.agent["claim_gate"].locked())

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
