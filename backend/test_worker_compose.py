import os
import runpy
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch


class ComposeSafetyTest(unittest.TestCase):
    def load(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy", NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            return runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))

    def test_purge_targets_compose_and_skips_missing_unit(self):
        remove = self.load()["remove_project"]
        cid = "a" * 64
        docker = Mock(side_effect=["", cid, "", "network-id", "nv-app_pgdata", "", ""])
        report = Mock()
        with tempfile.TemporaryDirectory() as root, patch.dict(
                remove.__globals__, APP_ROOT=root, SYSTEMD_UNIT_ROOT=root,
                docker_cli=docker, report=report, sync_machine_config=Mock()), \
                patch("shutil.which", return_value="docker"), patch("subprocess.run") as run:
            remove({"id": "app", "stack": "compose"}, "job")
            self.assertEqual(docker.call_args_list[1].args[-1], "label=com.docker.compose.project=nv-app")
            docker.assert_any_call("rm", "-f", cid, timeout=90)
            docker.assert_any_call("network", "ls", "-q", "--filter", "label=com.docker.compose.project=nv-app")
            docker.assert_any_call("volume", "ls", "-q", "--filter", "label=com.docker.compose.project=nv-app")
            docker.assert_any_call("network", "rm", "network-id", timeout=90)
            docker.assert_called_with("volume", "rm", "nv-app_pgdata", timeout=90)
            run.assert_not_called()
            self.assertEqual(report.call_args.kwargs["status"], "ready")

    def test_busy_volume_keeps_cleanup_from_reporting_success(self):
        remove = self.load()["remove_project"]
        docker = Mock(side_effect=["", "", "", "nv-app_pgdata", RuntimeError("volume in use")])
        report = Mock()
        with patch.dict(remove.__globals__, docker_cli=docker, report=report), \
                patch("shutil.which", return_value="docker"), patch("shutil.rmtree") as delete:
            with self.assertRaisesRegex(RuntimeError, "volume in use"):
                remove({"id": "app", "stack": "compose"}, "job")
            delete.assert_not_called()
            self.assertFalse(any(call.kwargs.get("status") == "ready" for call in report.call_args_list))

    def test_purge_rejects_invalid_inventory_before_deleting_files(self):
        remove = self.load()["remove_project"]
        docker = Mock(side_effect=["", "--all"])
        with patch.dict(remove.__globals__, docker_cli=docker, report=Mock()), \
                patch("shutil.which", return_value="docker"), patch("shutil.rmtree") as delete:
            with self.assertRaisesRegex(RuntimeError, "inventory"):
                remove({"id": "app", "stack": "compose"}, "job")
            delete.assert_not_called()
            self.assertEqual(docker.call_count, 2)

    def test_controls_skip_migrations_and_one_offs(self):
        control = self.load()["compose_control"]
        rows = "a" * 64 + " web False\n" + "b" * 64 + " migrate False\n" + "c" * 64 + " web True"
        docker = Mock(return_value=rows)
        with patch.dict(control.__globals__, docker_cli=docker):
            control({"id": "app", "migrationServices": ["migrate"]}, "restart")
            docker.assert_called_with("restart", "a" * 64, timeout=90)

    def test_project_name_is_bounded(self):
        worker = self.load()
        self.assertEqual(worker["compose_project_name"]("Stagepass_1"), "nv-stagepass_1")
        with self.assertRaises(ValueError): worker["compose_project_name"]("bad/name")

    def test_compose_file_stays_inside_project(self):
        worker = self.load()
        with tempfile.TemporaryDirectory() as root:
            config = Path(root) / "compose.yaml"
            config.write_text("services: {}")
            self.assertEqual(worker["compose_file_for"](root), config.resolve())
            with self.assertRaises(ValueError): worker["compose_file_for"](root, "../compose.yaml")

    def test_release_compose_filename_is_supported(self):
        worker = self.load()
        with tempfile.TemporaryDirectory() as root:
            config = Path(root) / "compose.release.yaml"
            config.write_text("services: {}")
            self.assertEqual(worker["compose_file_for"](root, "compose.release.yaml"), config.resolve())


if __name__ == "__main__": unittest.main()
