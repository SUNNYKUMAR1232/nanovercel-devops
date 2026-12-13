import io
import json
import os
from pathlib import Path
import runpy
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import Mock, patch


class WorkerResources(unittest.TestCase):
    def setUp(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy",
                        NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            self.worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))["main"].__globals__

    def test_slots_follow_ram_not_swap(self):
        for mb, expected in [(300, 1), (2048, 1), (3584, 2), (16384, 4)]:
            with patch.dict(self.worker, counters=lambda _: {"MemAvailable": mb * 1024, "SwapFree": 9999999}), \
                    patch.object(Path, "read_text", side_effect=OSError):
                self.assertEqual(self.worker["memory_slots"](4), expected)

    def test_parent_memory_limit(self):
        with patch.dict(self.worker, counters=lambda _: {"MemAvailable": 8192 * 1024}), \
                patch.object(Path, "read_text", side_effect=["0::/system.slice/agent.service", "max",
                    str(1024**3), str(256 * 1024**2)]):
            self.assertEqual(self.worker["build_memory"](), 768)

    def test_build_defaults_preserve_overrides(self):
        tune = self.worker["tune_build"]
        env = {"NPM_CONFIG_MAXSOCKETS": "2", "RAYON_NUM_THREADS": "3"}
        tune("nextjs-standalone", env, 512)
        self.assertNotIn("npm_config_maxsockets", env)
        self.assertEqual(env["RAYON_NUM_THREADS"], "3")
        self.assertEqual(env["CIRCLE_NODE_TOTAL"], "1")
        self.assertEqual(env["npm_config_jobs"], "1")
        self.assertEqual(env["MALLOC_ARENA_MAX"], "2")
        self.assertEqual(tune("node", {}, 4096), [])
        self.assertIn("GOMAXPROCS", tune("go", {}, 768))

    def test_node_setup_resolves_runuser_before_restricting_path(self):
        with patch("shutil.which", return_value="/usr/sbin/runuser"), \
                patch("subprocess.run", return_value=Mock(returncode=0, stdout="")) as run:
            self.worker["node_prefix"]("/app", "/app", "test")
            self.assertEqual(run.call_args.args[0][0], "/usr/sbin/runuser")

    def test_swap_guards(self):
        with patch("subprocess.run") as run, patch("shutil.disk_usage") as disk, patch.object(Path, "exists", return_value=False):
            disk.return_value.free = 1024**3
            for ram, swap in [(4096, 0), (1024, 2048), (1024, 0)]:
                with patch.dict(self.worker, counters=lambda _: {"MemTotal": ram * 1024, "SwapTotal": swap}):
                    self.worker["prepare_swap"]()
            run.assert_not_called()
            disk.assert_called_once()

    def test_npm_wrapped_kill(self):
        for count, message in [(2, "OOM kill"), (1, "cause unconfirmed")]:
            process = Mock(stdout=io.StringIO("Killed\nnpm ERR! Lifecycle script failed\n"))
            process.returncode = 1
            stats = Mock(side_effect=[{"oom_kill": 1}, {"oom_kill": count}])
            with patch.dict(self.worker, report=Mock(), counters=stats, run_as_agent=Mock(return_value=process)):
                with self.assertRaisesRegex(RuntimeError, message):
                    self.worker["stream_command"]("npm run build", ".", {}, "id", "build")

    @unittest.skipUnless(shutil.which("node"), "requires Node.js")
    def test_convertara_node_selection(self):
        env = os.environ.copy()
        npm_modules = Path(shutil.which("node")).parent / "node_modules/npm/node_modules"
        if npm_modules.is_dir():
            env["NODE_PATH"] = str(npm_modules)
        if subprocess.run(["node", "-e", "require('semver')"], env=env, capture_output=True).returncode:
            self.skipTest("node-semver unavailable")
        with tempfile.TemporaryDirectory() as root:
            Path(root, "package.json").write_text(json.dumps({"engines": {"node": ">=20 <23"}}))
            script = r"""
Object.defineProperty(process,'version',{value:'v18.19.1'})
const platform = 'linux-'+process.arch
const calls = []
require('child_process').execFileSync = (cmd,args) => {
  calls.push(cmd)
  const url = args.find(a=>a.startsWith('https:')) || ''
  if (url.endsWith('index.json')) return JSON.stringify(
    ['v24.1.0','v22.15.0','v20.1.0'].map(version=>({version,files:[platform],lts:true})))
  if (url.endsWith('SHASUMS256.txt')) return 'hash  node-'+url.split('/').at(-2)+'-'+platform+'.tar.xz'
  if (cmd === 'tar' && calls.at(-2) !== 'sha256sum') throw Error('unchecked archive')
}
""" + self.worker["NODE_SETUP"].replace("/home/nanovercel-agent/.cache/nanovercel-node", "./cache")
            for pin, expected in [("22", "22.15.0"), ("20", "20.1.0")]:
                if pin == "20":
                    Path(root, ".nvmrc").write_text(pin)
                result = subprocess.check_output(["node", "-e", script, root], cwd=root, env=env, text=True)
                self.assertEqual(result.strip(), expected + " cached")
                self.assertTrue(Path(root, "cache", expected).is_dir())
