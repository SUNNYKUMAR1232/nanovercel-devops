#!/usr/bin/env python3
import hashlib
import http.client
import json
import os
import re
import shlex
import shutil
import signal
import ssl
import subprocess
import sys
import threading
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
active_job = ""
active_job_lock = threading.Lock()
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


def heartbeat_loop():
    while not stop_event.is_set():
        try:
            ip = public_ip()
            with active_job_lock:
                job_id = active_job
            payload = {"publicIp": ip, "jobId": job_id}
            payload.update(collect_host_metrics())
            try:
                services = collect_services()
                if len(services) <= 8192 and len(json.dumps(services)) < 1500000:
                    payload["serviceStatuses"] = services
            except (OSError, subprocess.SubprocessError, UnicodeError):
                pass  # Keep reporting resource usage if systemd is unavailable.
            api_post("/api/machines/heartbeat", payload)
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
    if not blocks:
        blocks.append(':80 {\n  respond "No projects are assigned to this machine" 404\n}\n')
    return "# Managed by NanoVercel machine agent\n" + "\n".join(blocks)


def sync_machine_config():
    config = api_post("/api/machines/config", {})
    text = render_caddy_config(config)
    digest = hashlib.sha256(text.encode("utf-8")).hexdigest()
    marker = "/var/lib/nanovercel/.caddy-config-sha256"
    try:
        with open(marker, "r", encoding="ascii") as source:
            if source.read().strip() == digest:
                return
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


def report(deployment_id, stage, log="", status="", commit=""):
    payload = {
        "deploymentId": deployment_id,
        "stage": stage,
        "log": log,
        "status": status,
        "commit": commit,
    }
    try:
        api_post("/api/machines/jobs/report", payload)
    except Exception as error:
        print("Could not report deployment progress: {}".format(error), file=sys.stderr, flush=True)


def run_as_agent(command, cwd, env=None, capture=True):
    return subprocess.Popen(
        ["runuser", "-u", AGENT_USER, "--", "/bin/bash", "-lc", command],
        cwd=cwd,
        env=env,
        stdout=subprocess.PIPE if capture else subprocess.DEVNULL,
        stderr=subprocess.STDOUT if capture else subprocess.DEVNULL,
        text=True,
        bufsize=1,
    )


def stream_command(command, cwd, env, deployment_id, stage, display=None, secret=""):
    shown_command = display or command
    print("$ " + shown_command, flush=True)
    report(deployment_id, stage, "$ " + shown_command + "\n")
    process = run_as_agent(command, cwd, env)
    output = []
    for line in process.stdout:
        clean = line.rstrip("\r\n")
        if secret:
            clean = clean.replace(secret, "<repository>")
        print(clean, flush=True)
        output.append(clean)
        if len(output) >= 24:
            report(deployment_id, stage, "\n".join(output) + "\n")
            output = []
    result = process.wait()
    if output:
        report(deployment_id, stage, "\n".join(output) + "\n")
    if result != 0:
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
    if stack in ("nextjs-standalone", "frontend-static", "node", "custom"):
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
            "git clone --branch {} -- {} {}".format(shlex.quote(branch), shlex.quote(repo), shlex.quote(app_dir)),
            os.path.dirname(app_dir),
            None,
            deployment_id,
            "git",
            display="git clone --branch {} <repository> {}".format(shlex.quote(branch), shlex.quote(app_dir)),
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
            "git fetch origin {}".format(shlex.quote(branch)),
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


def write_service(project, app_dir, work_dir, deployment_id):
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
        start_command = "python3 -m http.server {} --bind 0.0.0.0 --directory {}".format(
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
        command=shlex.quote(start_command),
    )
    with open(wrapper, "w", encoding="utf-8") as output:
        output.write(script)
    os.chown(wrapper, 0, 0)
    os.chmod(wrapper, 0o755)
    unit = (
        "[Unit]\nDescription=NanoVercel project {}\nAfter=network.target\n\n"
        "[Service]\nType=simple\nUser={}\nGroup={}\nWorkingDirectory={}\n"
        "Environment=PORT={}\nEnvironment=HOST=0.0.0.0\nEnvironment=HOSTNAME=0.0.0.0\n"
        "ExecStart=/bin/bash {}\nRestart=always\nRestartSec=3\n"
        "NoNewPrivileges=true\nProtectSystem=full\nProtectHome=true\nPrivateTmp=true\n"
        "ReadWritePaths={}\n\n[Install]\nWantedBy=multi-user.target\n"
    ).format(
        project_id,
        AGENT_USER,
        AGENT_USER,
        systemd_escape(work_dir),
        int(project.get("port") or 0),
        wrapper,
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


def remove_project(project, deployment_id):
    project_id = project.get("id", "")
    if not valid_project_id(project_id):
        raise ValueError("invalid project ID")
    service_name = project.get("serviceName") or "nv-" + project_id
    unit_path = os.path.join(SYSTEMD_UNIT_ROOT, service_name + ".service")
    report(deployment_id, "systemd", "Stopping and removing {}.service\n".format(service_name))
    subprocess.run(["systemctl", "disable", "--now", service_name], check=False, timeout=60)
    if os.path.exists(unit_path):
        os.remove(unit_path)
    subprocess.run(["systemctl", "daemon-reload"], check=False, timeout=30)
    app_dir = os.path.join(APP_ROOT, project_id)
    if os.path.isdir(app_dir):
        shutil.rmtree(app_dir)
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


def run_job(job):
    deployment_id = job.get("deploymentId", "")
    project = job.get("project") or {}
    project_id = project.get("id", "")
    commit = ""
    try:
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
        ensure_runtime(stack, deployment_id, project.get("buildCmd") or "")
        if not shutil.which("git"):
            raise RuntimeError("Git is missing from the worker PATH after dependency setup")
        commit = git_checkout(project, app_dir, deployment_id, job.get("targetCommit") or "")
        report(deployment_id, "env", "Syncing project environment variables.\n", commit=commit)
        write_environment(project, app_dir)
        root_dir = safe_relative_path(project.get("rootDir"), ".")
        work_dir = os.path.realpath(os.path.join(app_dir, root_dir))
        if not work_dir.startswith(os.path.realpath(app_dir) + os.sep) and work_dir != os.path.realpath(app_dir):
            raise ValueError("repository root escapes project directory")
        if not os.path.isdir(work_dir):
            raise ValueError("repository root directory does not exist")
        os.chown(work_dir, pwd_uid(), pwd_gid())
        env = os.environ.copy()
        env.update({str(key): str(value) for key, value in (project.get("envVars") or {}).items()})
        build_command = (project.get("buildCmd") or "").strip()
        build_command = build_command.replace(
            "if ! command -v go >/dev/null 2>&1; then apt-get update -qq && apt-get install -y -qq golang-go; fi && ",
            "",
        )
        if build_command:
            report(deployment_id, "build", "=== Building project ===\n", commit=commit)
            stream_command(build_command, work_dir, env, deployment_id, "build")
        report(deployment_id, "systemd", "=== Starting project ===\n", commit=commit)
        allow_project_port(int(project.get("port") or 0))
        write_service(project, app_dir, work_dir, deployment_id)
        verify_project_health(project)
        try:
            sync_machine_config()
        except Exception as error:
            raise RuntimeError("machine Caddy configuration failed: {}".format(error))
        report(deployment_id, "proxy", "Machine domain and TLS routes synchronized.\n", commit=commit)
        report(deployment_id, "done", "=== Deployment succeeded on selected machine ===\n", status="ready", commit=commit)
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


def main():
    global active_job
    threading.Thread(target=heartbeat_loop, daemon=True).start()
    threading.Thread(target=terminal_loop, daemon=True).start()
    print("NanoVercel machine deployment agent started.", flush=True)
    while not stop_event.is_set():
        try:
            sync_machine_config()
        except Exception as error:
            print("Could not synchronize machine domains: {}".format(error), file=sys.stderr, flush=True)
        try:
            response = api_post("/api/machines/jobs/claim", {})
            job = response.get("job")
            if job:
                with active_job_lock:
                    active_job = job.get("deploymentId", "")
                run_job(job)
                with active_job_lock:
                    active_job = ""
        except Exception as error:
            print("Machine job poll failed: {}".format(error), file=sys.stderr, flush=True)
        stop_event.wait(10)


def stop_agent(_signum, _frame):
    stop_event.set()


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, stop_agent)
    signal.signal(signal.SIGINT, stop_agent)
    main()
