#!/usr/bin/env python3
import hashlib
from concurrent.futures import ThreadPoolExecutor
import http.client
import json
import os
from pathlib import Path
import queue
import re
import shlex
import shutil
import signal
import socket
import ssl
import subprocess
import sys
import threading
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

SERVER = os.environ["NANOVERCEL_AGENT_SERVER"].rstrip("/")
TOKEN = os.environ["NANOVERCEL_AGENT_TOKEN"]
APP_ROOT = "/var/lib/nanovercel/apps"
SYSTEMD_ROOT = "/etc/nanovercel/apps"
SYSTEMD_UNIT_ROOT = "/etc/systemd/system"
AGENT_USER = "nanovercel-agent"
TLS_CONTEXT = ssl.create_default_context()
TLS_CONTEXT.minimum_version = ssl.TLSVersion.TLSv1_2
NODE_STACKS = ('node', 'nextjs-standalone', 'frontend-static', 'custom')
active_jobs = {}
package_lock = threading.Lock()
proxy_lock = threading.Lock()
slot_available = threading.Event()
active_job_lock = threading.Lock()
claim_gate = threading.Lock()
stop_event = threading.Event()


def api_post(path, payload):
    body = dict(payload)
    body["token"] = TOKEN
    request = urllib.request.Request(
        SERVER + path,
        data=json.dumps(body).encode("utf-8"),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(request, timeout=20, context=TLS_CONTEXT) as response:
        return json.loads(response.read().decode("utf-8"))


def retryable_post(path, payload):
    # Only use for config reads and final reports. Claims and progress logs
    # cannot be safely replayed when the response is lost.
    for delay in (1, 2):
        try:
            return api_post(path, payload)
        except urllib.error.HTTPError as error:
            if error.code not in (408, 429, 500, 502, 503, 504):
                raise
        except (OSError, http.client.HTTPException):
            pass
        time.sleep(delay)
    return api_post(path, payload)


def public_ip():
    request = urllib.request.Request("https://api.ipify.org", headers={"User-Agent": "NanoVercel-Machine-Agent"})
    with urllib.request.urlopen(request, timeout=8, context=TLS_CONTEXT) as response:
        value = response.read(64).decode("ascii").strip()
    if not re.fullmatch(r"(?:[0-9]{1,3}\.){3}[0-9]{1,3}", value):
        return ""
    return value


previous_cpu = None


def collect_host_metrics():
    global previous_cpu
    metrics = {}
    try:
        with open("/proc/uptime", encoding="ascii") as f:
            minutes = int(float(f.read().split()[0])) // 60
            metrics["uptime"] = f"{minutes // 1440}d {minutes // 60 % 24}h {minutes % 60}m"
        with open("/proc/stat", encoding="ascii") as f:
            ticks = list(map(int, f.readline().split()[1:9]))
        total, idle = sum(ticks), ticks[3] + ticks[4]
        if previous_cpu and total > previous_cpu[0]:
            busy = 1 - (idle - previous_cpu[1]) / (total - previous_cpu[0])
            metrics["cpuPercent"] = round(max(0, min(100, busy * 100)), 1)
        previous_cpu = total, idle
    except (OSError, IndexError, ValueError):
        pass
    try:
        metrics["load1m"] = round(os.getloadavg()[0], 2)
    except Exception:
        pass
    try:
        meminfo = {}
        with open("/proc/meminfo", "r", encoding="utf-8") as f:
            for line in f:
                parts = line.split(":", 1)
                if len(parts) == 2:
                    val = parts[1].strip().split()[0]
                    if val.isdigit():
                        meminfo[parts[0]] = int(val)
        total_kb = meminfo.get("MemTotal", 0)
        avail_kb = meminfo.get("MemAvailable", meminfo.get("MemFree", 0))
        if total_kb > 0:
            used_kb = max(0, total_kb - avail_kb)
            metrics["memTotalMB"] = total_kb // 1024
            metrics["memUsedMB"] = used_kb // 1024
            metrics["memPercent"] = round((used_kb / total_kb) * 100, 1)
    except Exception:
        pass
    try:
        du = shutil.disk_usage("/")
        if du.total > 0:
            gb = 1024 ** 3
            metrics["diskUsed"] = f"{du.used / gb:.1f}G"
            metrics["diskTotal"] = f"{du.total / gb:.1f}G"
            metrics["diskPctNum"] = round((du.used / du.total) * 100, 1)
    except Exception:
        pass
    return metrics


def collect_services():
    services = {}
    for action in ("list-unit-files", "list-units"):
        output = subprocess.check_output(
            ["systemctl", action, "--type=service", "--all", "--no-legend",
             "--no-pager", "--plain", "--full"],
            timeout=5, text=True, stderr=subprocess.DEVNULL,
        )
        for line in output.splitlines():
            cols = line.split()
            if len(cols) < 2 or not cols[0].endswith(".service"):
                continue
            if action == "list-unit-files":
                services[cols[0]] = "not loaded"
            elif len(cols) >= 4:
                services[cols[0]] = "failed" if cols[2] == "failed" else cols[3]
    return services


def probe_local(check):
    port, path = check["port"], check["path"]
    if not 1024 <= port <= 65535 or not path.startswith("/") or path.startswith("//"):
        return None
    # Use loopback only. Never follow a redirect or inherit an HTTP proxy.
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=2)
    start = time.monotonic()
    try:
        conn.request("GET", path)
        code = conn.getresponse().status
    except (OSError, ValueError, http.client.HTTPException):
        code = 0
    finally:
        conn.close()
    return dict(check, code=code, latencyMs=int((time.monotonic() - start) * 1000))


def docker_cli(*args, timeout=20, stdin=None, deployment_id=None, report_stage="build"):
    command = ["docker", *args]
    if deployment_id:
        process = subprocess.Popen(command, stdin=stdin, stdout=subprocess.PIPE,
                                   stderr=subprocess.STDOUT, text=True, errors="replace", bufsize=1,
                                   start_new_session=True,
                                   env={"PATH": os.environ["PATH"], "HOME": "/root"})
        tail = ""
        for line in live_output(process, deployment_id, report_stage, timeout):
            tail = (tail + line)[-65536:]
        return_code = process.returncode
        if return_code:
            raise RuntimeError("Docker {} failed: {}".format(args[0], tail[-1024:]))
        return tail.strip()
    result = subprocess.run(command, stdin=stdin, stdout=subprocess.PIPE,
                            stderr=subprocess.STDOUT, timeout=timeout,
                            env={"PATH": os.environ["PATH"], "HOME": "/root"})
    if result.returncode:
        raise RuntimeError("Docker {} failed: {}".format(args[0], result.stdout[-1024:].decode(errors="replace")))
    return result.stdout.decode(errors="replace").strip()


STACK_ROOT = Path("/etc/nanovercel/stacks")

def compose_project_name(project_id):
    value = str(project_id or "").lower()
    if not re.fullmatch(r"[a-z0-9][a-z0-9_-]{0,62}", value):
        raise ValueError("invalid Compose project name")
    return "nv-" + value


def compose_file_for(app_dir, configured=None):
    root = Path(app_dir).resolve()
    candidate = (root / (configured or "compose.yaml")).resolve()
    if root not in candidate.parents or not re.fullmatch(
            r"(?:docker-)?compose(?:\.[a-z0-9_-]+)?\.ya?ml", candidate.name.lower()):
        raise ValueError("invalid Compose configuration path")
    if not candidate.is_file():
        raise ValueError("Compose configuration was not found")
    return candidate


def deploy_compose(project, deployment_id, app_dir, commit):
    config = compose_file_for(app_dir, project.get("composeFile"))
    stack = compose_project_name(project.get("id"))
    # Keep runtime secrets outside the checkout and Docker build context.
    fd, env_path = tempfile.mkstemp(prefix="nv-compose-")
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as env_file:
            for name, value in (project.get("envVars") or {}).items():
                if not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", str(name)) or "\x00" in str(value): raise ValueError("invalid Compose environment variable")
                env_file.write("{}={}\n".format(name, json.dumps(str(value))))
        compose_args = ("compose", "-p", stack, "--env-file", str(env_path), "-f", str(config))
        report(deployment_id, "validate", "Validating Compose configuration.\n", commit=commit)
        docker_cli(*compose_args, "config", "--quiet", timeout=60, deployment_id=deployment_id, report_stage="validate")
        for service in project.get("migrationServices") or []:
            if not re.fullmatch(r"[a-z0-9][a-z0-9_-]{0,62}", str(service)): raise ValueError("invalid migration service name")
            report(deployment_id, "migrate", "Running migration service {}.\n".format(service), commit=commit)
            docker_cli(*compose_args, "run", "--rm", str(service), timeout=900, deployment_id=deployment_id, report_stage="migrate")
        report(deployment_id, "start", "Starting Compose services.\n", commit=commit)
        docker_cli(*compose_args, "up", "-d", "--wait", timeout=900, deployment_id=deployment_id, report_stage="start")
        health = docker_cli(*compose_args, "ps", "--services", "--status", "running", timeout=60,
                            deployment_id=deployment_id, report_stage="verify")
        if not health.strip(): raise RuntimeError("Compose stack started without a running service")
        public = project.get("composePublicService")
        if public:
            if public not in health.splitlines():
                raise RuntimeError("Selected public Compose service is not running")
            report(deployment_id, "verify", "Checking the service on the local port.\n", commit=commit)
            verify_project_health(project)
            report(deployment_id, "verify", "Local check passed. Synchronizing Caddy routes.\n", commit=commit)
            config = sync_machine_config()
            message = compose_tls_status(project_id=project["id"], config=config)
            if message:
                report(deployment_id, "verify", message, commit=commit)
        report(deployment_id, "done", "Compose services are running.\n", status="ready", commit=commit)
    finally:
        try: os.unlink(env_path)
        except FileNotFoundError: pass
    return stack


def compose_control(project, action):
    # Control jobs omit secrets. Target existing services without re-running migrations.
    stack = compose_project_name(project["id"])
    rows = docker_cli("ps", "-a", "--no-trunc", "--filter", "label=com.docker.compose.project=" + stack,
                      "--format", '{{.ID}} {{.Label "com.docker.compose.service"}} {{.Label "com.docker.compose.oneoff"}}')
    targets = []
    for row in rows.splitlines():
        fields = row.split()
        if len(fields) != 3 or not re.fullmatch("[0-9a-f]{64}", fields[0]):
            raise RuntimeError("Unexpected Compose inventory. Review Docker resources.")
        if fields[2].lower() == "false" and fields[1] not in (project.get("migrationServices") or []):
            targets.append(fields[0])
    if not targets:
        raise RuntimeError("No Compose services found. Deploy the stack first.")
    docker_cli(action, *targets, timeout=90)


def approved_stacks():
    result = []
    for config in STACK_ROOT.glob("*/compose.yaml"):
        if not re.fullmatch(r"[a-z0-9][a-z0-9_-]{0,62}", config.parent.name):
            continue
        paths = (STACK_ROOT.parent, STACK_ROOT, config.parent, config)
        if config.is_file() and all(not path.is_symlink() and path.stat().st_uid == 0
                                    and not path.stat().st_mode & 0o022 for path in paths):
            result.append(config.parent.name)
    return sorted(result)


def docker_inventory():
    containers = []
    template = '{{.ID}}|{{.Names}}|{{.Image}}|{{.Status}}|{{.Label "nanovercel.protected"}}|{{.Label "com.docker.compose.project"}}'
    for line in docker_cli("ps", "-a", "--no-trunc", "--format", template).splitlines():
        cid, name, image, status, protected, stack = line.split("|", 5)
        containers.append(dict(id=cid, name=name, image=image, status=status,
                               protected=protected.lower() == "true", stack=stack))
    try:
        usage = {}
        for line in docker_cli("stats", "--no-stream", "--no-trunc", "--format",
                               "{{.ID}}|{{.CPUPerc}} CPU / {{.MemUsage}} RAM / {{.NetIO}} network", timeout=5).splitlines():
            cid, values = line.split("|", 1)
            usage[cid] = values
        for container in containers:
            container["usage"] = usage.get(container["id"], "")
    except (RuntimeError, ValueError, subprocess.SubprocessError):
        pass
    return dict(available=True, cleanup=True, containers=containers, stacks=approved_stacks(),
                images=docker_cli("image", "ls", "--format", "{{.Repository}}:{{.Tag}} | {{.Size}}").splitlines(),
                networks=docker_cli("network", "ls", "--format", "{{.Name}} | {{.Driver}}").splitlines(),
                volumes=docker_cli("volume", "ls", "--format", "{{.Name}}").splitlines())


def clean_docker_storage():
    # Keep the heartbeat lock free during pruning, but prevent new deployment claims.
    if not claim_gate.acquire(blocking=False):
        raise RuntimeError("Checking for deployments. Retry shortly.")
    try:
        with active_job_lock:
            if active_jobs:
                raise RuntimeError("Wait for active deployments and backups to finish.")
        rows = docker_cli("ps", "-a", "--no-trunc", "--filter", "status=exited",
                          "--format", '{{.ID}}|{{.Label "nanovercel.protected"}}')
        ids = []
        for row in rows.splitlines():
            cid, protected = row.split("|", 1)
            if re.fullmatch("[a-f0-9]{64}", cid) and protected.lower() != "true":
                ids.append(cid)
        # No --force or -v. Docker will refuse a container that restarted.
        if ids:
            docker_cli("rm", *ids, timeout=180)
        images = docker_cli("image", "prune", "--all", "--force",
                            "--filter", "label!=nanovercel.protected=true", timeout=300)
        cache = docker_cli("builder", "prune", "--all", "--force", timeout=300)
        return "Removed {} exited containers. Images: {}. Build cache: {}.".format(
            len(ids), images.splitlines()[-1] if images else "no output",
            cache.splitlines()[-1] if cache else "no output")
    finally:
        claim_gate.release()


def docker_action(job):
    action, target = job["action"], job["target"]
    if action == "cleanup" and target == "unused":
        return clean_docker_storage()
    if action in ("pull", "remove-image"):
        if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.:/@-]{0,254}", target):
            raise ValueError("Invalid image reference")
        if action == "pull":
            docker_cli("pull", target, timeout=900)
        else:
            docker_cli("image", "rm", target)
        return ""
    if action in ("create-network", "create-volume", "remove-network", "remove-volume"):
        if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}", target):
            raise ValueError("Invalid Docker resource name")
        operation, resource = action.split("-")
        if operation == "create":
            docker_cli(resource, "create", "--label", "nanovercel.managed=true", target)
        else:
            managed = docker_cli(resource, "inspect", "--format", '{{index .Labels "nanovercel.managed"}}', target)
            if managed != "true":
                raise ValueError("Only resources created by NanoVercel can be removed")
            docker_cli(resource, "rm", target)
        return ""
    if action in ("stack-up", "stack-stop", "stack-restart"):
        if target not in approved_stacks():
            raise ValueError("Compose stack is not approved on this machine")
        project = "nv-stack-" + target
        if docker_cli("ps", "-aq", "--filter", "label=com.docker.compose.project=" + project,
                      "--filter", "label=nanovercel.protected=true"):
            raise ValueError("Stack contains protected containers")
        args = ["up", "-d", "--build", "--wait"] if action == "stack-up" else [action.split("-")[1]]
        docker_cli("compose", "-p", project, "-f", str(STACK_ROOT / target / "compose.yaml"),
                   *args, timeout=900 if action == "stack-up" else 75)
        return ""
    if action not in ("start", "stop", "restart", "remove", "logs") or not re.fullmatch("[a-f0-9]{64}", target):
        raise ValueError("Invalid Docker operation")
    protected = docker_cli("inspect", "--type", "container", "--format",
                           '{{index .Config.Labels "nanovercel.protected"}}', target)
    if protected.lower() == "true":
        raise ValueError("Protected container")
    if action == "logs":
        return docker_cli("logs", "--tail", "100", target)[-8000:] or "No logs"
    docker_cli("rm" if action == "remove" else action, target, timeout=60)
    return ""


def docker_loop():
    result = {}
    while not stop_event.is_set():
        try:
            inventory = docker_inventory()
        except (OSError, RuntimeError, ValueError, subprocess.SubprocessError):
            inventory = {"available": False}
        try:
            response = api_post("/api/machines/docker/poll", dict(report=inventory, **result))
            result = {}
            job = response.get("job")
            if job:
                try:
                    result = dict(id=job["id"], status="done", output=docker_action(job))
                except Exception as error:
                    result = dict(id=job["id"], status="failed", output=str(error)[:1024])
                continue
        except Exception as error:
            print("Docker poll failed: {}".format(error), file=sys.stderr, flush=True)
        stop_event.wait(10 if inventory["available"] else 30)


def heartbeat_loop():
    checks = {}
    offset = 0
    while not stop_event.is_set():
        try:
            try:
                ip = public_ip()
            except (OSError, ValueError):
                ip = ""
            with active_job_lock:
                job_ids = list(active_jobs)
            payload = {"publicIp": ip, "jobIds": job_ids}
            if len(job_ids) == 1:
                payload["jobId"] = job_ids[0]
            payload.update(collect_host_metrics())
            try:
                services = collect_services()
                if len(services) <= 8192 and len(json.dumps(services)) < 1500000:
                    payload["serviceStatuses"] = services
            except (OSError, subprocess.SubprocessError, UnicodeError):
                pass  # Keep reporting resource usage if systemd is unavailable.
            if checks:
                # Bound probe work so slow apps cannot delay lease renewal indefinitely.
                ids = sorted(checks)
                batch = (ids[offset:] + ids[:offset])[:16]
                offset = (offset + len(batch)) % len(ids)
                with ThreadPoolExecutor(max_workers=4) as pool:
                    results = pool.map(probe_local, [checks[key] for key in batch])
                    payload["projectChecks"] = {key: result for key, result in zip(batch, results) if result}
            response = api_post("/api/machines/heartbeat", payload)
            checks = response.get("projectChecks") or {}
        except Exception as error:
            print("Machine heartbeat failed: {}".format(error), file=sys.stderr, flush=True)
        stop_event.wait(30)


def valid_project_id(value):
    return bool(re.fullmatch(r"[a-z0-9][a-z0-9-]{0,62}", value or ""))


def safe_relative_path(value, default):
    value = (value or default).strip().replace("\\", "/")
    if value.startswith("/") or any(part == ".." for part in value.split("/")) or re.search(r"[\x00-\x1f\x7f]", value):
        raise ValueError("project directory must stay inside the app directory")
    return value or default


def systemd_escape(value):
    return value.replace("\\", "\\\\").replace('"', '\\"').replace(" ", "\\x20")


def project_host(project, config):
    main_domain = (config.get("mainDomain") or "").strip().lower().strip(".")
    host = (project.get("host") or "").strip().lower().strip(".")
    if host and host != main_domain:
        return host
    project_id = project.get("id", "")
    return project_id + "." + main_domain if main_domain and project_id else ""


def render_caddy_config(config):
    blocks = []
    for project in config.get("projects") or []:
        project_id = project.get("id", "")
        host = project_host(project, config)
        if not valid_project_id(project_id) or not re.fullmatch(r"(?=.{1,253}$)(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", host):
            continue
        if project.get("stack") in ("static", "frontend-static"):
            app_dir = os.path.join(APP_ROOT, project_id)
            root_dir = safe_relative_path(project.get("rootDir"), ".")
            publish_dir = safe_relative_path(project.get("publishDir"), "dist" if project.get("stack") == "frontend-static" else ".")
            root = os.path.realpath(os.path.join(app_dir, root_dir, publish_dir))
            if not root.startswith(os.path.realpath(app_dir) + os.sep) and root != os.path.realpath(app_dir):
                raise ValueError("static publish directory escapes project directory")
            blocks.append(
                "{} {{\n"
                "  root * {}\n"
                "  try_files {{path}} /index.html\n"
                "  file_server {{\n"
                "    hide .env .env.sh\n"
                "  }}\n"
                "}}\n".format(host, json.dumps(root))
            )
        else:
            port = int(project.get("port") or 0)
            if port < 1024 or port > 65535:
                continue
            blocks.append("{} {{\n  reverse_proxy 127.0.0.1:{}\n}}\n".format(host, port))
    # This file is imported by the host Caddyfile, which may already own :80.
    return "# Managed by NanoVercel machine agent\n" + "\n".join(blocks)


def compose_tls_status(project_id, config):
    # Certificate issuance is asynchronous. Check Caddy locally with the actual
    # SNI name, without dialing a repository-controlled hostname.
    for route in config.get("projects") or []:
        if route.get("id") != project_id:
            continue
        host = project_host(route, config)
        if not host:
            return ""
        try:
            with socket.create_connection(("127.0.0.1", 443), timeout=4) as conn:
                with TLS_CONTEXT.wrap_socket(conn, server_hostname=host):
                    return "Caddy presented a valid certificate locally. Public connectivity is unverified.\n"
        except (OSError, ValueError):
            return ("WARNING: Local HTTPS is not ready. Check Caddy certificate logs, "
                    "domain DNS and public ports 80 and 443. Certificate issuance may still be pending.\n")
    return ""


def sync_machine_config():
    with proxy_lock:
        return apply_machine_config()


def apply_machine_config():
    config = retryable_post("/api/machines/config", {})
    text = render_caddy_config(config)
    digest = hashlib.sha256(text.encode("utf-8")).hexdigest()
    marker = "/var/lib/nanovercel/.caddy-config-sha256"
    try:
        with open(marker, "r", encoding="ascii") as source:
            if source.read().strip() == digest:
                return config
    except FileNotFoundError:
        pass
    os.makedirs("/etc/caddy", mode=0o755, exist_ok=True)
    managed_file = "/etc/caddy/nanovercel.caddy"
    temporary = managed_file + ".tmp"
    with open(temporary, "w", encoding="utf-8") as output:
        output.write(text)
    os.chmod(temporary, 0o644)
    caddyfile = "/etc/caddy/Caddyfile"
    import_line = "import /etc/caddy/nanovercel.caddy"
    original_caddyfile = None
    if os.path.exists(caddyfile):
        with open(caddyfile, "r", encoding="utf-8") as source:
            caddyfile_text = source.read()
        original_caddyfile = caddyfile_text
    else:
        caddyfile_text = ""
    wildcard_import = re.search(r"(?m)^\s*import\s+.*\*\.caddy\b", caddyfile_text)
    has_import = import_line in caddyfile_text or wildcard_import
    previous_managed = None
    if os.path.exists(managed_file):
        with open(managed_file, "rb") as source:
            previous_managed = source.read()
    os.replace(temporary, managed_file)
    if not has_import:
        backup = caddyfile + ".nanovercel-backup"
        if caddyfile_text and not os.path.exists(backup):
            shutil.copy2(caddyfile, backup)
        caddyfile_text += "\n" + import_line + "\n"
        with open(caddyfile, "w", encoding="utf-8") as output:
            output.write(caddyfile_text)
    try:
        subprocess.run(["caddy", "validate", "--config", caddyfile], check=True, timeout=30)
    except Exception:
        if previous_managed is None:
            os.remove(managed_file)
        else:
            with open(managed_file, "wb") as output:
                output.write(previous_managed)
        if not has_import:
            if original_caddyfile is None:
                os.remove(caddyfile)
            else:
                with open(caddyfile, "w", encoding="utf-8") as output:
                    output.write(original_caddyfile)
        raise
    subprocess.run(["systemctl", "enable", "--now", "caddy"], check=True, timeout=60)
    subprocess.run(["systemctl", "reload", "caddy"], check=True, timeout=30)
    with open(marker, "w", encoding="ascii") as output:
        output.write(digest)
    print("Caddy routes synchronized for {} project(s).".format(len(config.get("projects") or [])), flush=True)
    return config


class DeploymentCancelled(Exception):
    pass


def report(deployment_id, stage, log="", status="", commit="", imported_env=None):
    payload = {
        "deploymentId": deployment_id,
        "stage": stage,
        "log": log,
        "status": status,
        "commit": commit,
    }
    if imported_env:
        payload["importedEnvVars"] = imported_env
    post = retryable_post if status in ("ready", "failed") else api_post
    try:
        response = post("/api/machines/jobs/report", payload)
    except Exception as error:
        if stage == "systemd" and not status:
            raise
        print("Could not report deployment progress: {}".format(error), file=sys.stderr, flush=True)
        return
    if response and response.get("cancelled"):
        raise DeploymentCancelled()


def counters(path):
    try:
        return {p[0].rstrip(":"): int(p[1]) for line in Path(path).read_text().splitlines()
                if len(p := line.split()) >= 2 and p[1].isdigit()}
    except OSError:
        return {}


def build_memory():
    """Available MiB, respecting systemd and parent cgroup v2 memory limits."""
    info = counters("/proc/meminfo")
    available = info.get("MemAvailable", info.get("MemFree"))
    if available is None:
        return None
    available //= 1024
    try:
        group = next(line[3:] for line in Path("/proc/self/cgroup").read_text().splitlines()
                     if line.startswith("0::/"))
        root = Path("/sys/fs/cgroup")
        current = root / group.lstrip("/")
        while current != root and ".." not in current.parts:
            maximum = (current / "memory.max").read_text().strip()
            if maximum != "max":
                used = int((current / "memory.current").read_text())
                available = min(available, max(0, int(maximum) - used) // 1024**2)
            current = current.parent
    except (OSError, ValueError, StopIteration):
        pass
    return available


def memory_slots(limit):
    available = build_memory()
    if available is None:
        return limit
    # Reserve 512 MiB for services and allow 1.5 GiB per build. Never count swap as RAM.
    return max(1, min(limit, (available - 512) // 1536))


def tune_build(stack, env, available):
    if available is None or available >= 3584:
        return []
    defaults = {"MALLOC_ARENA_MAX": "2"}
    if stack in NODE_STACKS:
        defaults.update(CIRCLE_NODE_TOTAL="1", RAYON_NUM_THREADS="1",
                        npm_config_maxsockets="4", npm_config_jobs="1")
    elif stack == "go":
        defaults["GOMAXPROCS"] = "1"
    applied = []
    for key, value in defaults.items():
        if key not in env and key.upper() not in env:
            env[key] = value
            applied.append(key)
    return applied


def prepare_swap():
    info = counters("/proc/meminfo")
    if (not 0 < info.get("MemTotal", 0) <= 2 * 1024**2 or info.get("SwapTotal")
            or os.getenv("NANOVERCEL_AUTO_SWAP", "1") == "0"):
        return
    # Reactivate on worker startup instead of modifying the host's fstab.
    path = Path("/nanovercel.swap")
    created = False
    try:
        if not path.exists():
            if shutil.disk_usage("/").free < 4 * 1024**3:
                raise RuntimeError("need 4 GiB free to reserve 2 GiB swap")
            with tempfile.NamedTemporaryFile(dir="/", delete=False) as tmp:
                temp = Path(tmp.name)
                try:
                    subprocess.run(["dd", "if=/dev/zero", "bs=1M", "count=2048", "status=none"],
                                   stdout=tmp, check=True, timeout=300)
                    subprocess.run(["mkswap", str(temp)], check=True)
                    os.link(temp, path)
                    created = True
                finally:
                    temp.unlink()
        if path.is_symlink() or not path.is_file() or path.stat().st_uid or path.stat().st_mode & 0o077:
            raise RuntimeError("unexpected swap file owner, type or permissions")
        subprocess.run(["swapon", str(path)], check=True)
        print("Activated NanoVercel swap at {}".format(path), flush=True)
    except (OSError, RuntimeError, subprocess.SubprocessError) as exc:
        if created:
            path.unlink(missing_ok=True)
        print("Automatic swap unavailable: {}".format(exc), file=sys.stderr, flush=True)


def run_as_agent(command, cwd, env=None, capture=True):
    return subprocess.Popen(
        ["runuser", "-u", AGENT_USER, "--", "/bin/bash", "-lc", command],
        cwd=cwd,
        env=env,
        stdout=subprocess.PIPE if capture else subprocess.DEVNULL,
        stderr=subprocess.STDOUT if capture else subprocess.DEVNULL,
        text=True, errors="replace",
        start_new_session=True,
        bufsize=1,
    )


# Keep the reader bounded while a progress POST is in flight. A separate reader
# lets the reporting deadline fire even when the child stops writing.
LOG_BATCH_SECONDS = 0.5
LOG_BATCH_BYTES = 8192
job_context = threading.local()


def clean_output(text, secret=None):
    values = [secret, TOKEN]
    for key, value in (getattr(job_context, "project", {}).get("envVars") or {}).items():
        if re.search(r"password|secret|token|key|credential|database_url", key, re.I):
            values.append(value)
    for value in values:
        if value:
            text = text.replace(str(value), "[redacted]")
    return re.sub(r"(https?://)[^/\s@]+@", r"\1[redacted]@", text)


def live_output(process, deployment_id, stage, timeout, secret=None):
    pending = queue.Queue(maxsize=64)
    stopped = threading.Event()

    def enqueue(item):
        while not stopped.is_set():
            try:
                pending.put(item, timeout=LOG_BATCH_SECONDS)
                return
            except queue.Full:
                continue

    def read():
        try:
            while not stopped.is_set():
                line = process.stdout.readline(4096)
                if not line:
                    break
                if len(line) == 4096 and not line.endswith("\n"):
                    enqueue("[oversized output line omitted]\n")
                    while line and not line.endswith("\n") and not stopped.is_set():
                        line = process.stdout.readline(4096)
                else:
                    enqueue(line)
        except Exception as error:
            enqueue(error)
        finally:
            enqueue(None)

    reader = threading.Thread(target=read, daemon=True)
    reader.start()
    deadline = time.monotonic() + timeout
    batch = []
    size = 0
    flush_at = None
    try:
        while True:
            now = time.monotonic()
            if now >= deadline:
                raise TimeoutError("{} command timed out after {} seconds".format(stage, timeout))
            if batch and (now >= flush_at or size >= LOG_BATCH_BYTES):
                report(deployment_id, stage, "".join(batch))
                batch.clear()
                size = 0
                flush_at = None
                continue
            try:
                item = pending.get(timeout=min(deadline, flush_at or deadline) - now)
            except queue.Empty:
                continue
            if item is None:
                if batch:
                    report(deployment_id, stage, "".join(batch))
                process.wait(timeout=max(1, deadline - time.monotonic()))
                return
            if isinstance(item, Exception):
                raise item
            line = clean_output(item, secret)
            if len(json.dumps(line)) > LOG_BATCH_BYTES:
                line = "[oversized output line omitted]\n"
            if not batch:
                flush_at = time.monotonic() + LOG_BATCH_SECONDS
            batch.append(line)
            size += len(json.dumps(line))
            yield line
    finally:
        stopped.set()
        if process.poll() is None:
            # The worker runs on Linux. Stop the isolated command group including
            # children of runuser so a timed-out build cannot keep running.
            try:
                os.killpg(process.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            process.wait(timeout=10)
        reader.join(timeout=1)
        if not reader.is_alive():
            process.stdout.close()


def stream_command(command, cwd, env, deployment_id, stage, display=None, secret=""):
    shown_command = clean_output(display or command, secret)
    print("$ " + shown_command, flush=True)
    report(deployment_id, stage, "$ " + shown_command + "\n")
    before = counters("/proc/vmstat").get("oom_kill")
    killed = heap = False
    process = run_as_agent(command, cwd, env)
    timeout = 600 if stage == "git" else 3600
    for line in live_output(process, deployment_id, stage, timeout, secret):
        clean = line.rstrip("\r\n")
        killed |= bool(re.search(r"\b(Killed|SIGKILL)\b", clean))
        heap |= "heap out of memory" in clean.lower()
        print(clean, flush=True)
    result = process.returncode
    if result != 0:
        if stage == "build":
            if heap:
                raise RuntimeError("Node.js heap exhausted. Check available RAM and NODE_OPTIONS heap limits.")
            if killed or result in (137, -9):
                oom = before is not None and counters("/proc/vmstat").get("oom_kill", 0) > before
                reason = "Linux recorded an OOM kill on this host during the build" if oom else "cause unconfirmed"
                raise RuntimeError("Build killed (exit {}, {}). Check kernel logs, RAM, swap and service memory limits.".format(result, reason))
        raise RuntimeError("command failed with exit code {}".format(result))


def write_environment(project, app_dir):
    values = project.get("envVars") or {}
    env_lines = []
    shell_lines = []
    for key in sorted(values):
        value = str(values[key])
        if not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", key) or "\x00" in value:
            raise ValueError("invalid environment variable {}".format(key))
        escaped = value.replace("\\", "\\\\").replace('"', '\\"').replace("\n", "\\n").replace("\r", "\\r")
        env_lines.append('{}="{}"'.format(key, escaped))
        shell_lines.append("{}={}".format(key, shlex.quote(value)))
    for name, content in ((".env", env_lines), (".env.sh", shell_lines)):
        path = os.path.join(app_dir, name)
        with open(path, "w", encoding="utf-8") as output:
            output.write("\n".join(content) + ("\n" if content else ""))
        os.chown(path, pwd_uid(), pwd_gid())
        os.chmod(path, 0o600)


def pwd_uid():
    import pwd
    return pwd.getpwnam(AGENT_USER).pw_uid


def pwd_gid():
    import pwd
    return pwd.getpwnam(AGENT_USER).pw_gid


def ensure_runtime(stack, deployment_id, build_command):
    packages = {"curl", "caddy"}
    if stack in NODE_STACKS:
        packages.update(("node-semver", "xz-utils"))
        if not shutil.which("node") or not shutil.which("npm"):
            packages.update(("nodejs", "npm"))
    if stack == "python":
        packages.update(("python3", "python3-venv", "python3-pip"))
    if stack == "go" or "go build" in build_command or "golang-go" in build_command:
        packages.update(("golang-go", "build-essential"))
    missing = [] if shutil.which("git") else ["git"]
    for package in sorted(packages):
        installed = subprocess.run(
            ["dpkg-query", "-W", "-f=${Status}", package],
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            text=True,
        )
        if installed.returncode != 0 or installed.stdout.strip() != "install ok installed":
            missing.append(package)
    if not missing:
        return
    report(deployment_id, "build", "Installing required system packages: {}\n".format(", ".join(missing)))
    subprocess.run(["apt-get", "update", "-qq"], check=True, timeout=600)
    subprocess.run(["apt-get", "-o", "DPkg::Lock::Timeout=60", "install", "-y", "-qq"] + missing, check=True, timeout=1200)


def git_checkout(project, app_dir, deployment_id, target_commit):
    branch = (project.get("branch") or "main").strip()
    repo = (project.get("repoUrl") or "").strip()
    if not repo or not branch:
        raise ValueError("repository URL and branch are required")
    if not os.path.isdir(os.path.join(app_dir, ".git")):
        os.makedirs(os.path.dirname(app_dir), exist_ok=True)
        os.chown(os.path.dirname(app_dir), pwd_uid(), pwd_gid())
        stream_command(
            "git clone --progress --branch {} -- {} {}".format(shlex.quote(branch), shlex.quote(repo), shlex.quote(app_dir)),
            os.path.dirname(app_dir),
            None,
            deployment_id,
            "git",
            display="git clone --progress --branch {} <repository> {}".format(shlex.quote(branch), shlex.quote(app_dir)),
            secret=repo,
        )
    else:
        stream_command(
            "git remote set-url origin {}".format(shlex.quote(repo)),
            app_dir,
            None,
            deployment_id,
            "git",
            display="git remote set-url origin <repository>",
            secret=repo,
        )
        stream_command(
            "git fetch --progress origin {}".format(shlex.quote(branch)),
            app_dir,
            None,
            deployment_id,
            "git",
            secret=repo,
        )
        stream_command("git checkout --force -B {} origin/{}".format(shlex.quote(branch), shlex.quote(branch)), app_dir, None, deployment_id, "git")
    if target_commit:
        if not re.fullmatch(r"[0-9a-fA-F]{7,40}", target_commit):
            raise ValueError("invalid rollback commit")
        stream_command("git checkout --force --detach {}".format(shlex.quote(target_commit)), app_dir, None, deployment_id, "git")
    result = subprocess.run(
        ["runuser", "-u", AGENT_USER, "--", "git", "-C", app_dir, "rev-parse", "--short", "HEAD"],
        capture_output=True,
        text=True,
        timeout=30,
    )
    if result.returncode:
        detail = result.stderr.strip().replace(repo, "<repository>")
        raise RuntimeError("git rev-parse failed (exit {}): {}".format(result.returncode, detail))
    return result.stdout.strip()


# Resolve npm ranges with Debian's node-semver, under the unprivileged agent account.
NODE_SETUP = r"""
const fs = require('fs'), semver = require('semver')
const run = (cmd, args, cwd) => require('child_process').execFileSync(cmd, args,
  {cwd, encoding: 'utf8', timeout: 90000, maxBuffer: 8 * 1024 * 1024})
const cache = '/home/nanovercel-agent/.cache/nanovercel-node'
const dirs = [...new Set(process.argv.slice(1))]
let range = '', pin = '', found = false
for (const dir of dirs) {
  if (!range && fs.existsSync(dir+'/package.json')) {
    found = true
    range = JSON.parse(fs.readFileSync(dir+'/package.json','utf8')).engines?.node || ''
  }
  for (const file of ['.nvmrc','.node-version']) {
    if (pin) break
    if (!fs.existsSync(dir+'/'+file)) continue
    const value = fs.readFileSync(dir+'/'+file,'utf8').trim()
    if (value && semver.validRange(value)) {
      pin = value
      break
    }
  }
  if (range && pin) break
}
if (!found && !pin) process.exit(0)
range ||= pin || '>=22'
if (!semver.validRange(range)) throw Error('Invalid engines.node range')
const matches = v => semver.satisfies(v,range) && (!pin || semver.satisfies(v,pin))
fs.mkdirSync(cache, {recursive:true})
let version = semver.maxSatisfying(fs.readdirSync(cache).filter(v =>
  semver.valid(v) && matches(v) && fs.existsSync(cache+'/'+v+'/bin/npm')), range)
if (!version && matches(process.version)) {
  console.log(process.versions.node+' system')
  process.exit(0)
}
if (!version) {
  const arch = 'linux-'+process.arch
  const curl = ['-4fsS','--proto','=https','--retry','2','--max-time','60']
  const base = 'https://nodejs.org/dist/'
  const releases = JSON.parse(run('curl',[...curl,base+'index.json']))
    .filter(r=>r.files.includes(arch) && matches(r.version))
  const selected = releases.find(r=>r.lts) || releases[0]
  if (!selected) throw Error('No Linux Node.js release matches '+range+' '+pin)
  version = semver.clean(selected.version)
  const tmp = fs.mkdtempSync(cache+'/download-')
  try {
    const url = base+'v'+version+'/'
    const file = 'node-v'+version+'-'+arch+'.tar.xz'
    const line = run('curl',[...curl,url+'SHASUMS256.txt']).split('\n').find(s=>s.endsWith('  '+file))
    if (!line) throw Error('Missing Node.js release checksum')
    fs.writeFileSync(tmp+'/checksum',line+'\n')
    run('curl',[...curl,url+file,'-o',file],tmp)
    run('sha256sum',['-c','checksum'],tmp)
    fs.mkdirSync(tmp+'/runtime')
    run('tar',['-xJf',file,'--strip-components=1','-C','runtime'],tmp)
    fs.renameSync(tmp+'/runtime',cache+'/'+version)
  } finally { fs.rmSync(tmp,{recursive:true,force:true}) }
}
console.log(version+' cached')
"""


def node_prefix(work_dir, app_dir, deployment_id):
    result = subprocess.run(
        [shutil.which("runuser") or "/usr/sbin/runuser", "-u", AGENT_USER, "--", "node", "-e", NODE_SETUP, work_dir, app_dir],
        cwd="/", env={"PATH": "/usr/local/bin:/usr/bin:/bin", "NODE_PATH": "/usr/share/nodejs"}, capture_output=True,
        text=True, timeout=320)
    if result.returncode:
        error = next((line for line in result.stderr.splitlines() if line.startswith("Error:")), "check Node.js, semver and connectivity to nodejs.org")
        raise RuntimeError("Node.js setup failed: " + error[:240])
    if not result.stdout.strip():
        return ""
    match = re.fullmatch(r"(\d+\.\d+\.\d+) (system|cached)", result.stdout.strip())
    if not match:
        raise RuntimeError("Invalid Node.js resolver response")
    version, source = match.groups()
    report(deployment_id, "build", "Using Node.js {} ({}).\n".format(version, source))
    if source == "system":
        return ""
    return 'export PATH="/home/nanovercel-agent/.cache/nanovercel-node/{}/bin:$PATH"; '.format(version)


def write_service(project, app_dir, work_dir, deployment_id, prefix=""):
    project_id = project["id"]
    service_name = "nv-" + project_id
    stack = project.get("stack") or ""
    start_command = (project.get("startCmd") or "").strip()
    if stack in ("static", "frontend-static"):
        root_dir = safe_relative_path(project.get("rootDir"), ".")
        publish_dir = safe_relative_path(project.get("publishDir"), "dist" if stack == "frontend-static" else ".")
        static_dir = os.path.realpath(os.path.join(app_dir, root_dir, publish_dir))
        if not static_dir.startswith(os.path.realpath(app_dir) + os.sep) and static_dir != os.path.realpath(app_dir):
            raise ValueError("static publish directory escapes project directory")
        if not os.path.isfile(os.path.join(static_dir, "index.html")):
            raise ValueError("No index.html in the static publish directory. Check the build output and Publish directory.")
        start_command = "python3 -m http.server {} --bind 127.0.0.1 --directory {}".format(
            int(project.get("port") or 0),
            shlex.quote(static_dir),
        )
    elif stack == "nextjs-standalone":
        start_command = start_command.replace("HOSTNAME=127.0.0.1", "HOSTNAME=0.0.0.0")
    elif stack == "python":
        start_command = start_command.replace("--host 127.0.0.1", "--host 0.0.0.0")
    start_command = start_command.replace("NANOVERCEL_ADDR=127.0.0.1:", "NANOVERCEL_ADDR=0.0.0.0:")
    if not start_command:
        raise ValueError("start command is required for non-static projects")
    service_dir = os.path.join(SYSTEMD_ROOT, project_id)
    os.makedirs(service_dir, mode=0o755, exist_ok=True)
    wrapper = os.path.join(service_dir, "start.sh")
    script = (
        "#!/bin/bash\n"
        "set -e\n"
        "set -a\n"
        "if [ -f {envfile} ]; then . {envfile}; fi\n"
        "set +a\n"
        "exec /bin/bash -lc {command}\n"
    ).format(
        envfile=shlex.quote(os.path.join(app_dir, ".env.sh")),
        command=shlex.quote(prefix + start_command),
    )
    with open(wrapper, "w", encoding="utf-8") as output:
        output.write(script)
    os.chown(wrapper, 0, 0)
    os.chmod(wrapper, 0o755)
    home_policy = ("ProtectHome=tmpfs\nBindReadOnlyPaths=/home/nanovercel-agent/.cache/nanovercel-node\n"
                   if prefix else "ProtectHome=true\n")
    unit = (
        "[Unit]\nDescription=NanoVercel project {}\nAfter=network.target\n\n"
        "[Service]\nType=simple\nUser={}\nGroup={}\nWorkingDirectory={}\n"
        "Environment=PORT={}\nEnvironment=HOST=0.0.0.0\nEnvironment=HOSTNAME=0.0.0.0\n"
        "ExecStart=/bin/bash {}\nRestart=always\nRestartSec=3\n"
        "NoNewPrivileges=true\nProtectSystem=full\n{}PrivateTmp=true\n"
        "ReadWritePaths={}\n\n[Install]\nWantedBy=multi-user.target\n"
    ).format(
        project_id,
        AGENT_USER,
        AGENT_USER,
        systemd_escape(work_dir),
        int(project.get("port") or 0),
        wrapper,
        home_policy,
        systemd_escape(app_dir),
    )
    unit_path = os.path.join(SYSTEMD_UNIT_ROOT, service_name + ".service")
    with open(unit_path, "w", encoding="utf-8") as output:
        output.write(unit)
    os.chown(unit_path, 0, 0)
    os.chmod(unit_path, 0o644)
    subprocess.run(["systemctl", "daemon-reload"], check=True, timeout=30)
    subprocess.run(["systemctl", "enable", service_name], check=True, timeout=30)
    subprocess.run(["systemctl", "restart", service_name], check=True, timeout=90)
    report(deployment_id, "systemd", "Enabled and restarted {}.service\n".format(service_name))


def allow_project_port(port):
    if port < 1024 or port > 65535:
        raise ValueError("invalid application port")
    if shutil.which("ufw") and subprocess.run(
        ["ufw", "status"], capture_output=True, text=True, timeout=15
    ).stdout.startswith("Status: active"):
        subprocess.run(["ufw", "allow", "{}/tcp".format(port)], check=True, timeout=30)


def project_containers(project_id):
    return docker_cli("ps", "-aq", "--no-trunc", "--filter", "label=nanovercel.project=" + project_id).splitlines()


def launch_vm(project, app_dir, work_dir, deployment_id, prefix):
    project_id = project["id"]
    previous = project_containers(project_id) if shutil.which("docker") and os.path.exists("/var/run/docker.sock") else []
    if len(previous) > 1:
        raise RuntimeError("Multiple project containers found. Review Docker inventory.")
    if previous:
        report(deployment_id, "systemd", "Switching from Docker to the VM.\n")
        docker_cli("stop", previous[0], timeout=60)
    try:
        write_service(project, app_dir, work_dir, deployment_id, prefix)
        verify_project_health(project)
        sync_machine_config()
    except Exception:
        if previous:
            try:
                subprocess.run(["systemctl", "disable", "--now", "nv-" + project_id + ".service"],
                               check=False, timeout=60)
            finally:
                docker_cli("start", previous[0])
        raise
    if previous:
        docker_cli("rm", previous[0])


cache_cleanup_lock = threading.Lock()


def prepare_build_storage(deployment_id):
    # Docker and containerd can store layers on separate filesystems.
    with cache_cleanup_lock:
        paths = [p for p in ("/var/lib/docker", "/var/lib/containerd") if os.path.isdir(p)]
        try:
            for path in paths or ["/"]:
                usage = shutil.disk_usage(path)
                if usage.free >= 4 * 1024**3 and usage.used < usage.total * 0.85:
                    continue
                report(deployment_id, "build", (
                    "Low disk space on {} ({:.1f} GiB free). Removing dangling Docker "
                    "build cache older than seven days.\n").format(path, usage.free / 1024**3))
                docker_cli("builder", "prune", "--force", "--filter", "until=168h", timeout=120)
                remaining = shutil.disk_usage(path).free
                report(deployment_id, "build", "After cleanup: {:.1f} GiB free on {}.\n".format(
                    remaining / 1024**3, path))
                break
        except (OSError, RuntimeError, subprocess.TimeoutExpired):
            report(deployment_id, "build", "Storage check or cache cleanup failed. Continuing build.\n")


def deploy_container(project, deployment_id, work_dir, commit):
    project_id = project["id"]
    port = int(project["port"])
    if not 1024 <= port <= 65535:
        raise ValueError("Invalid Docker host port")
    variables = dict(project.get("envVars") or {})
    example_keys = load_repository_env_example(work_dir)
    if not variables:
        imported = load_repository_env(work_dir)
        if imported:
            variables.update(imported)
            project["envVars"] = variables
            report(deployment_id, "env", "Imported environment variables from the committed .env file on first deployment.\n", commit=commit, imported_env=imported)
        elif example_keys:
            report(deployment_id, "env", "Detected .env.example keys: {}. Set their values in Project Settings before deploying.\n".format(", ".join(example_keys)), commit=commit)
    # Keep the public/project port independent from the port the process uses
    # inside the image.  Dockerfiles commonly expose 3000 while users choose a
    # different host port (for example 3003).  Prefer an explicit override,
    # then the Dockerfile EXPOSE declaration, and finally the project port.
    internal = int(variables.pop("NV_CONTAINER_PORT", detect_dockerfile_port(work_dir, port)))
    if not 1 <= internal <= 65535:
        raise ValueError("Invalid NV_CONTAINER_PORT")
    variables.setdefault("PORT", str(internal))
    ensure_env_example(work_dir, variables)
    if project["stack"] == "docker-image":
        image = project.get("startCmd", "").strip()
        if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.:/@-]{0,254}", image):
            raise ValueError("Set Start command to a registry image reference")
        report(deployment_id, "build", "Pulling Docker image.\n")
        docker_cli("pull", image, timeout=900, deployment_id=deployment_id)
    else:
        image = "nv-{}:{}".format(project_id, commit[:12])
        prepare_build_storage(deployment_id)
        report(deployment_id, "build", "Building Dockerfile from committed files.\n", commit=commit)
        with tempfile.TemporaryFile() as archive:
            subprocess.run(["runuser", "-u", AGENT_USER, "--", "git", "archive", "--format=tar", "HEAD", "."],
                           cwd=work_dir, stdout=archive, check=True, timeout=120)
            archive.seek(0)
            docker_cli("build", "-t", image, "-", timeout=1200, stdin=archive, deployment_id=deployment_id)
    previous = project_containers(project_id)
    if len(previous) > 1:
        raise RuntimeError("Multiple project containers found. Review Docker inventory.")
    report(deployment_id, "systemd", "Starting Docker container and checking health.\n")
    with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8") as env:
        for key, value in variables.items():
            if not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", key) or re.search(r"[\r\n\x00]", str(value)):
                raise ValueError("Invalid Docker environment variable")
            env.write("{}={}\n".format(key, value))
        env.flush()
        candidate = docker_cli("create", "--name", "nv-" + project_id + "-" + deployment_id,
                               "--label", "nanovercel.project=" + project_id,
                               "--env-file", env.name, "--restart", "unless-stopped",
                               "-p", "127.0.0.1:{}:{}".format(port, internal), image).splitlines()[-1]
    unit = "nv-" + project_id + ".service"
    vm_active = False
    vm_installed = os.path.isfile(os.path.join(SYSTEMD_UNIT_ROOT, unit))
    try:
        if vm_installed:
            vm_active = subprocess.run(["systemctl", "is-active", "--quiet", unit], timeout=15).returncode == 0
            if vm_active:
                report(deployment_id, "systemd", "Switching from the VM to Docker.\n")
                subprocess.run(["systemctl", "stop", unit], check=True, timeout=60)
        if previous:
            docker_cli("stop", previous[0], timeout=60)
        docker_cli("start", candidate)
        verify_project_health(project)
        sync_machine_config()
        if vm_installed:
            subprocess.run(["systemctl", "disable", unit], check=True, timeout=30)
    except Exception:
        try:
            docker_cli("rm", "-f", candidate)
        finally:
            if vm_active:
                subprocess.run(["systemctl", "start", unit], check=True, timeout=60)
            if previous:
                docker_cli("start", previous[0])
        raise
    if previous:
        docker_cli("rm", previous[0])
    report(deployment_id, "done", "Docker deployment healthy.\n", status="ready", commit=commit)


def remove_project(project, deployment_id):
    project_id = project.get("id", "")
    if not valid_project_id(project_id):
        raise ValueError("invalid project ID")
    stack = project.get("stack")
    service_name = "nv-" + project_id
    unit_path = os.path.join(SYSTEMD_UNIT_ROOT, service_name + ".service")
    report(deployment_id, "systemd", "Removing project runtime.\n")
    if stack in ("compose", "docker", "docker-image") or (shutil.which("docker") and os.path.exists("/var/run/docker.sock")):
        if not shutil.which("docker"):
            raise RuntimeError("Docker is required for cleanup. Check Docker on the machine.")
        # A project can have containers from an earlier runtime. Never execute checkout files here.
        containers = set(project_containers(project_id))
        if stack == "compose":
            label = "label=com.docker.compose.project=" + compose_project_name(project_id)
            containers.update(docker_cli("ps", "-aq", "--no-trunc", "--filter", label).splitlines())
        if any(not re.fullmatch("[0-9a-f]{64}", cid) for cid in containers):
            raise RuntimeError("Unexpected Docker inventory. Review Docker resources.")
        if containers:
            docker_cli("rm", "-f", *sorted(containers), timeout=90)
        if stack == "compose":
            # Only remove Compose-owned resources for this exact project. External
            # volumes/networks and host bind mounts are not owned by this stack.
            resources = []
            for kind in ("network", "volume"):
                names = docker_cli(kind, "ls", "-q", "--filter", label).splitlines()
                if any(not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]*", name) for name in names):
                    raise RuntimeError("Unexpected Docker inventory. Review Docker resources.")
                resources.append((kind, names))
            for kind, names in resources:
                if names:
                    # Do not force removal: an in-use resource must fail cleanup.
                    docker_cli(kind, "rm", *names, timeout=90)
    if os.path.exists(unit_path):
        subprocess.run(["systemctl", "disable", "--now", service_name], check=True, timeout=60)
        os.remove(unit_path)
        subprocess.run(["systemctl", "daemon-reload"], check=True, timeout=30)
    report(deployment_id, "build", "Removing project files.\n")
    app_dir = os.path.join(APP_ROOT, project_id)
    if os.path.isdir(app_dir):
        shutil.rmtree(app_dir)
    report(deployment_id, "proxy", "Synchronizing proxy routes.\n")
    sync_machine_config()
    report(deployment_id, "done", "Removed project files, service, and proxy route.\n", status="ready")


def verify_project_health(project):
    port = int(project.get("port") or 0)
    if port < 1024 or port > 65535:
        raise ValueError("invalid application port")
    health_path = (project.get("healthPath") or "/").strip()
    if not health_path.startswith("/"):
        health_path = "/" + health_path
    if re.search(r"[\x00-\x1f\x7f]", health_path):
        raise ValueError("invalid health-check path")
    started = time.monotonic()
    deadline = started + 60
    responding = False
    delay = 0.5
    last_error = "no response"
    while time.monotonic() < deadline:
        code = None
        try:
            request = urllib.request.Request("http://127.0.0.1:{}{}".format(port, health_path))
            with urllib.request.urlopen(request, timeout=min(8, max(0.1, deadline - time.monotonic()))) as response:
                if 200 <= response.status < 400:
                    return
                code = response.status
                last_error = "HTTP {}".format(response.status)
        except urllib.error.HTTPError as error:
            error.close()
            if not (project.get("healthPath") or "").strip() and 400 <= error.code < 500:
                return
            code = error.code
            last_error = "HTTP {}".format(error.code)
        except Exception as error:
            last_error = str(error)
        now = time.monotonic()
        if code is not None and not responding:
            responding = True
            delay = 0.5
            deadline = min(started + 120, now + (60 if code in (502, 503, 504) else 20))
        time.sleep(max(0, min(delay, deadline - now)))
        delay = min(4, delay * 2)
    hint = "Check service logs and dependencies" if responding else "Check the start command and PORT"
    raise RuntimeError("health check failed after {:.1f}s ({}). {}".format(
        time.monotonic() - started, last_error, hint))


def load_repository_env(work_dir):
    """Read real values from a committed .env once."""
    return parse_env_file(os.path.join(work_dir, ".env"), require_value=True)


def load_repository_env_example(work_dir):
    """Read only variable names from .env.example; placeholders are never secrets."""
    return sorted(parse_env_file(os.path.join(work_dir, ".env.example"), require_value=False))


def parse_env_file(path, require_value):
    try:
        lines = Path(path).read_text(encoding="utf-8").splitlines()
    except (OSError, UnicodeError):
        return {}
    values = {}
    for raw in lines:
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        if line.startswith("export "):
            line = line[7:].lstrip()
        if "=" not in line:
            continue
        key, value = line.split("=", 1)
        key = key.strip()
        if not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", key):
            continue
        value = value.strip()
        if len(value) >= 2 and value[0] == value[-1] and value[0] in ("'", '"'):
            value = value[1:-1]
        if (value or not require_value) and "\x00" not in value:
            values[key] = value
    return values


def ensure_env_example(work_dir, variables):
    """Create a local, non-secret .env.example when a project lacks one."""
    path = Path(work_dir) / ".env.example"
    if path.exists() or not variables:
        return False
    try:
        lines = ["# Generated by NanoVercel; fill values in Project Settings."]
        lines.extend("{}=".format(key) for key in sorted(variables)
                     if re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", key))
        path.write_text("\n".join(lines) + "\n", encoding="utf-8")
        os.chmod(path, 0o644)
        return True
    except OSError:
        return False


def run_project_backup(job):
    """Create a private, machine-local archive for one deployed project."""
    project = job.get("project") or {}
    project_id = project.get("id", "")
    if not valid_project_id(project_id):
        raise ValueError("invalid project ID")
    app_dir = os.path.realpath(os.path.join(APP_ROOT, project_id))
    app_root = os.path.realpath(APP_ROOT) + os.sep
    if not app_dir.startswith(app_root) or not os.path.isdir(app_dir):
        raise ValueError("project directory is not available on this machine")
    backup_root = Path("/var/lib/nanovercel/backups/projects") / project_id
    backup_root.mkdir(mode=0o700, parents=True, exist_ok=True)
    stamp = time.strftime("%Y%m%d-%H%M%S", time.gmtime())
    archive = backup_root / (project_id + "-" + stamp + ".tar.gz")
    temporary = backup_root / ("." + archive.name + ".tmp")
    excludes = [".git", "node_modules", ".next/cache", "dist", "build", ".venv", "coverage"]
    command = ["tar", "--create", "--gzip", "--file", str(temporary)]
    for item in excludes:
        command.append("--exclude=" + item)
    command.extend(["--directory", app_dir, "."])
    try:
        subprocess.run(command, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, timeout=900)
        os.chmod(temporary, 0o600)
        os.replace(temporary, archive)
        retention = max(1, min(100, int(job.get("retention") or 14)))
        archives = sorted((path for path in backup_root.glob("*.tar.gz") if path.is_file()), key=lambda path: path.stat().st_mtime, reverse=True)
        for old in archives[retention:]:
            try:
                old.unlink()
            except OSError:
                pass
        size = archive.stat().st_size
        if size < 1024 * 1024:
            size_text = "{:.1f} KB".format(size / 1024)
        else:
            size_text = "{:.2f} MB".format(size / (1024 * 1024))
        api_post("/api/machines/backups/report", {
            "backupId": job.get("backupId") or job.get("deploymentId"),
            "status": "ready", "name": archive.name, "size": size_text,
        })
    except Exception as error:
        try:
            temporary.unlink()
        except OSError:
            pass
        api_post("/api/machines/backups/report", {
            "backupId": job.get("backupId") or job.get("deploymentId"),
            "status": "failed", "error": str(error)[:1024],
        })
        raise


def detect_dockerfile_port(work_dir, fallback):
    """Return the first valid EXPOSE port from the committed Dockerfile."""
    path = os.path.join(work_dir, "Dockerfile")
    try:
        lines = Path(path).read_text(encoding="utf-8").splitlines()
    except (OSError, UnicodeError):
        return fallback
    for raw in lines:
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        match = re.match(r"(?i)^EXPOSE\s+([0-9]{1,5})(?:/(?:tcp|udp))?(?:\s|$)", line)
        if not match:
            continue
        candidate = int(match.group(1))
        if 1 <= candidate <= 65535:
            return candidate
    return fallback


def repository_files(app_dir):
    # Ignore old build output, untracked files and symlinks. Read tracked
    # manifests as the deployment account, never with the worker's privileges.
    git = ["runuser", "-u", AGENT_USER, "--", "git", "-C", app_dir]
    tree = subprocess.check_output(git + ["ls-tree", "-rz", "HEAD"], timeout=30)
    files = {}
    markers = {"package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb",
               "requirements.txt", "pyproject.toml", "main.py", "app.py", "manage.py", "go.mod", "main.go",
               "server.js", "index.js", "index.html", "Dockerfile", "compose.yml", "compose.yaml",
               "docker-compose.yml", "docker-compose.yaml"}
    ignored = {".git", "node_modules", "vendor", ".venv", "venv", ".next", "dist", "build", "coverage", "__pycache__"}
    for entry in tree.split(b"\0"):
        if not entry.startswith(b"100"):
            continue
        meta, name = entry.decode("utf8", "replace").split("\t", 1)
        directory, _, file = name.rpartition("/")
        if (file not in markers and not file.startswith("Dockerfile.")) or ignored.intersection(directory.split("/")):
            continue
        features = files.setdefault(directory or ".", [])
        features.append(file)
        if file not in ("package.json", "requirements.txt", "pyproject.toml"):
            continue
        blob = meta.split()[-1]
        if int(subprocess.check_output(git + ["cat-file", "-s", blob], timeout=10)) > 1024**2:
            raise ValueError("Manifest exceeds 1 MiB: " + name)
        data = subprocess.check_output(git + ["cat-file", "blob", blob], timeout=10).decode("utf8", "replace")
        if file == "package.json":
            try:
                pkg = json.loads(data)
                scripts = pkg.get("scripts") or {}
                for key in ("build", "start"):
                    if scripts.get(key, "").strip():
                        features.append("script:" + key)
                if re.match(r"^next\s+start(?:\s|$)", scripts.get("start", "").strip()):
                    features.append("next-start")
                if "workspaces" in pkg:
                    features.append("workspaces")
                for dep in ("next", "vite", "react-scripts", "express", "nuxt", "astro", "@nestjs/core", "fastify", "react", "vue"):
                    if dep in (pkg.get("dependencies") or {}) or dep in (pkg.get("devDependencies") or {}):
                        features.append("dep:" + dep)
            except (ValueError, AttributeError, TypeError):
                features.append("invalid-json")
        else:
            features.extend("dep:" + dep for dep in ("fastapi", "uvicorn", "flask", "django", "gunicorn") if dep in data.lower())
    return files


def run_job(job):
    deployment_id = job.get("deploymentId", "")
    project = job.get("project") or {}
    project_id = project.get("id", "")
    commit = ""
    try:
        action = job.get("action")
        if action in ("start", "stop", "restart"):
            if not valid_project_id(project_id):
                raise ValueError("invalid project ID")
            report(deployment_id, "start", "Service action: {}\n".format(action))
            if project.get("stack") == "compose":
                compose_control(project, action)
            elif project.get("stack") in ("docker", "docker-image"):
                containers = project_containers(project_id)
                if len(containers) != 1:
                    raise RuntimeError("Expected one project container. Check Resources.")
                docker_action({"action": action, "target": containers[0]})
            else:
                subprocess.run(["systemctl", action, "nv-" + project_id + ".service"], check=True, timeout=90)
            report(deployment_id, "done", "Service action completed.\n", status="ready")
            return
        if job.get("action") == "backup":
            run_project_backup(job)
            return
        if job.get("action") == "remove":
            remove_project(project, deployment_id)
            return
        if not valid_project_id(project_id):
            raise ValueError("invalid project ID")
        app_dir = os.path.join(APP_ROOT, project_id)
        os.makedirs(app_dir, mode=0o755, exist_ok=True)
        os.chown(app_dir, pwd_uid(), pwd_gid())
        report(deployment_id, "git", "=== Preparing deployment on selected machine ===\n")
        # Git must be available on a fresh worker before the first checkout.
        stack = project.get("stack") or "node"
        with package_lock:
            if job.get("inspectRepository"):
                ensure_runtime("checkout", deployment_id, "")
            else:
                ensure_runtime(stack, deployment_id, project.get("buildCmd") or "")
        if not shutil.which("git"):
            raise RuntimeError("Git is missing from the worker PATH after dependency setup")
        if stack == "docker-image":
            deploy_container(project, deployment_id, app_dir, "")
            return
        commit = git_checkout(project, app_dir, deployment_id, job.get("targetCommit") or "")
        if job.get("inspectRepository"):
            plan = api_post("/api/machines/jobs/inspect", {
                "deploymentId": deployment_id, "files": repository_files(app_dir)})
            report(deployment_id, "git", plan["note"] + "\n", commit=commit)
            if plan.get("error"):
                raise ValueError(plan["error"])
            choice = plan["choice"]
            if choice.get("stack"):
                project.update({key: choice.get(key, "") for key in ("rootDir", "stack", "buildCmd", "startCmd", "publishDir")})
            stack = project.get("stack") or "node"
            with package_lock:
                ensure_runtime(stack, deployment_id, project.get("buildCmd") or "")
        if stack == "compose":
            deploy_compose(project, deployment_id, os.path.realpath(app_dir), commit)
            return
        root_dir = safe_relative_path(project.get("rootDir"), ".")
        work_dir = os.path.realpath(os.path.join(app_dir, root_dir))
        if not work_dir.startswith(os.path.realpath(app_dir) + os.sep) and work_dir != os.path.realpath(app_dir):
            raise ValueError("repository root escapes project directory")
        if not os.path.isdir(work_dir):
            raise ValueError("Repository folder '{}' does not exist. Check the branch and root directory in Settings.".format(root_dir))
        if stack == "docker":
            deploy_container(project, deployment_id, work_dir, commit)
            return
        report(deployment_id, "env", "Syncing project environment variables.\n", commit=commit)
        write_environment(project, app_dir)
        os.chown(work_dir, pwd_uid(), pwd_gid())
        prefix = ""
        if stack in NODE_STACKS:
            with package_lock:
                prefix = node_prefix(work_dir, app_dir, deployment_id)
        env = os.environ.copy()
        env.pop("NANOVERCEL_AGENT_TOKEN", None)
        env.update({str(key): str(value) for key, value in (project.get("envVars") or {}).items()})
        build_command = (project.get("buildCmd") or "").strip()
        build_command = build_command.replace(
            "if ! command -v go >/dev/null 2>&1; then apt-get update -qq && apt-get install -y -qq golang-go; fi && ",
            "",
        )
        if build_command:
            report(deployment_id, "build", "=== Building project ===\n", commit=commit)
            available = build_memory()
            applied = tune_build(stack, env, available)
            if available is not None:
                swap = counters("/proc/meminfo").get("SwapFree", 0) // 1024
                message = "Available build memory: {} MiB; free swap: {} MiB.\n".format(available, swap)
                if applied:
                    message += "Low-memory build defaults: {}.\n".format(", ".join(applied))
                report(deployment_id, "build", message)
            stream_command(prefix + build_command, work_dir, env, deployment_id, "build", display=build_command)
        report(deployment_id, "systemd", "=== Starting project ===\n", commit=commit)
        if stack not in ("static", "frontend-static"):
            allow_project_port(int(project.get("port") or 0))
        launch_vm(project, app_dir, work_dir, deployment_id, prefix)
        report(deployment_id, "proxy", "Machine domain and TLS routes synchronized.\n", commit=commit)
        report(deployment_id, "done", "=== Deployment succeeded on selected machine ===\n", status="ready", commit=commit)
    except DeploymentCancelled:
        return
    except Exception as error:
        report(deployment_id, "failed", "ERROR: {}\n".format(error), status="failed", commit=commit)
        print("Deployment {} failed: {}".format(deployment_id, error), file=sys.stderr, flush=True)


class TerminalConnection:
    """Keep the authenticated poll and its output on the same TLS connection."""

    def __init__(self):
        origin = urllib.parse.urlsplit(SERVER)
        if origin.scheme != "https" or not origin.hostname:
            raise ValueError("terminal requires HTTPS")
        self.client = http.client.HTTPSConnection(
            origin.hostname, origin.port, timeout=20, context=TLS_CONTEXT
        )
        self.last_response = 0

    def post(self, payload):
        body = json.dumps(dict(payload, token=TOKEN)).encode()
        try:
            if time.monotonic() - self.last_response > 15:
                self.client.close()
            if self.client.sock is None:
                # Only retry before HTTP bytes are sent. A lost response may
                # already have been accepted by the control plane.
                for attempt in range(6):
                    try:
                        self.client.connect()
                        break
                    except (ConnectionResetError, ssl.SSLEOFError):
                        self.client.close()
                        if attempt == 5 or stop_event.wait(0.25 * (attempt + 1)):
                            raise
            self.client.request("POST", "/api/machines/terminal", body,
                                {"Content-Type": "application/json"})
            with self.client.getresponse() as response:
                data = response.read()
                self.last_response = time.monotonic()
                if response.status != 200:
                    raise RuntimeError("terminal HTTP {}".format(response.status))
                return json.loads(data)
        except Exception:
            self.client.close()
            raise


def terminal_loop():
    connection = TerminalConnection()
    while not stop_event.is_set():
        job = {}
        try:
            job = connection.post({})
            if not job.get("id"):
                stop_event.wait(1)
                continue

            def send(chunk):
                connection.post({"id": job["id"], "chunk": chunk})

            # Never pass the root worker environment or its token to a shell.
            with subprocess.Popen(
                ["/usr/sbin/runuser", "-u", AGENT_USER, "--", "timeout", "-k", "3", "145",
                 "/bin/bash", "-c", 'cd "$HOME" || exit 1; exec /bin/bash -c "$1"',
                 "terminal", job["command"]],
                cwd="/", env={"PATH": "/usr/local/bin:/usr/bin:/bin", "LANG": "C.UTF-8"},
                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                text=True, errors="replace",
            ) as process:
                for line in iter(lambda: process.stdout.readline(8192), ""):
                    send({"type": "out", "text": line})
                send({"type": "exit", "code": process.wait()})
        except Exception as error:
            print("Terminal connection failed: {}".format(error), file=sys.stderr, flush=True)
            if job.get("id"):
                try:
                    connection.post({"id": job["id"], "chunk": {
                        "type": "out", "text": "Terminal interrupted. Check command outcome before retrying.\n"}})
                    connection.post({"id": job["id"], "chunk": {"type": "exit", "code": 1}})
                except Exception as report_error:
                    print("Terminal interruption report failed: {}".format(report_error), file=sys.stderr, flush=True)
            stop_event.wait(2 if isinstance(error, ConnectionError) else 10)


def execute_claim(job):
    job_context.project = job.get("project") or {}
    try:
        run_job(job)
    finally:
        del job_context.project
        with active_job_lock:
            active_jobs.pop(job.get("deploymentId") or job.get("backupId"), None)
        slot_available.set()


def fill_slots(pool, limit):
    if not claim_gate.acquire(blocking=False):
        return
    try:
        claim_slots(pool, limit)
    finally:
        claim_gate.release()


def claim_slots(pool, limit):
    while not stop_event.is_set():
        with active_job_lock:
            busy = [project for project, _ in active_jobs.values()]
            serial = any(not parallel for _, parallel in active_jobs.values())
        if serial or len(busy) >= memory_slots(limit):
            return
        response = api_post("/api/machines/jobs/claim", {"busyProjects": busy, "jobControls": True, "composeJobs": True})
        job = response.get("job")
        if not job:
            return
        project_id = job["project"]["id"]
        with active_job_lock:
            if project_id in busy:
                raise RuntimeError("Duplicate project lease")
            active_jobs[job.get("deploymentId") or job.get("backupId")] = (project_id, response.get("parallel"))
        pool.submit(execute_claim, job)
        if not response.get("parallel"):
            return


def main():
    if os.getenv("NV_DOCKER_ONLY") == "true":
        if len(TOKEN) < 32:
            raise RuntimeError("Set NV_LOCAL_AGENT_TOKEN to at least 32 characters")
        docker_loop()
        return
    prepare_swap()
    try:
        limit = max(1, min(8, int(os.getenv("NANOVERCEL_AGENT_CONCURRENCY", "2"))))
    except ValueError:
        print("Invalid NANOVERCEL_AGENT_CONCURRENCY, using one slot", file=sys.stderr, flush=True)
        limit = 1
    threading.Thread(target=docker_loop, daemon=True).start()
    threading.Thread(target=heartbeat_loop, daemon=True).start()
    threading.Thread(target=terminal_loop, daemon=True).start()
    print("NanoVercel agent started with {} deployment slots".format(limit), flush=True)
    with ThreadPoolExecutor(max_workers=limit) as pool:
        while not stop_event.is_set():
            slot_available.clear()
            try:
                fill_slots(pool, limit)
            except Exception as error:
                print("Machine job poll failed: {}".format(error), file=sys.stderr, flush=True)
            try:
                sync_machine_config()
            except Exception as error:
                print("Could not synchronize machine domains: {}".format(error), file=sys.stderr, flush=True)
            slot_available.wait(10)


def stop_agent(_signum, _frame):
    stop_event.set()
    slot_available.set()


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, stop_agent)
    signal.signal(signal.SIGINT, stop_agent)
    main()
