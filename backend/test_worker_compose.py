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
