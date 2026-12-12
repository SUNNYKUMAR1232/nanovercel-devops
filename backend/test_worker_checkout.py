import os
import runpy
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch


class CheckoutTest(unittest.TestCase):
    def test_scan_tracks_only_manifest_features(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy",
                        NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            scan = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["repository_files"]
        tree = (b"100644 blob a\tfrontend/package.json\0"
                b"100644 blob b\tbackend/requirements.txt\0"
                b"100644 blob c\tbackend/app/main.py\0"
                b"100644 blob d\tdocker-compose.yaml\0"
                b"100644 blob e\tnode_modules/pkg/package.json\0"
                b"120000 blob f\tlinked/package.json\0")
        manifest = b'{"scripts":{"start":"next start -p 3000","build":"next build"},"dependencies":{"next":"14"}}'
        with patch("subprocess.check_output", side_effect=[tree, b"130", manifest, b"20", b"fastapi\nuvicorn"]):
            found = scan("/app")
        self.assertEqual(set(found), {"frontend", "backend", "backend/app", "."})
        self.assertIn("next-start", found["frontend"])
        self.assertIn("dep:uvicorn", found["backend"])
        self.assertNotIn("3000", str(found))

    def test_install_git_before_first_clone(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy",
                        NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            run = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["run_job"]
        worker = run.__globals__
        events = []

        def package(cmd, **kwargs):
            if cmd[0] == "dpkg-query":
                return Mock(returncode=0, stdout="install ok installed")
            if "install" in cmd:
                events.append(cmd[-1])

        def checkout(*args):
            events.append("checkout")
            raise RuntimeError("stop before build")

        with tempfile.TemporaryDirectory() as root, patch.dict(worker, {
            "APP_ROOT": root, "report": Mock(), "git_checkout": checkout,
            "pwd_uid": Mock(return_value=0), "pwd_gid": Mock(return_value=0),
        }), patch.object(os, "chown", create=True), patch("subprocess.run", package), \
                patch("shutil.which", side_effect=lambda name: name != "git" or bool(events)), \
                patch("sys.stderr"):
            run({"deploymentId": "test", "project": {"id": "demo", "stack": "node"}})
        self.assertEqual(events, ["git", "checkout"])
