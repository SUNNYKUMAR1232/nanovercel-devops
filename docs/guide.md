# NanoVercel user and technical guide

NanoVercel is a self-hosted deployment control plane. It provides a web dashboard, a Go API, project builds, machine agents, Docker management, Caddy routing, backups, deployment history, health telemetry and optional integrations. The control plane stores coordination state; the application workload can run on the control-plane host, a registered Linux machine, a VM runtime or Docker.

This guide is the practical reference for operators, workspace owners and contributors. It complements the focused guides in [`docs/`](./README.md).

## 1. Mental model

```mermaid
flowchart TD
  Browser[Operator browser] --> UI[React + Vite dashboard]
  UI --> API[Go control plane API]
  API --> State[(JSON state + protected key files)]
  API --> Git[Git provider]
  API --> Agent[Machine agent]
  Agent --> VM[Native VM / systemd runtime]
  Agent --> Docker[Docker Engine]
  API --> Proxy[Caddy / HTTPS]
  Visitors[Site visitors] --> Proxy
  Proxy --> VM
  Proxy --> Docker
```

### Components

- **Control plane**: the NanoVercel Go process. It authenticates users, stores projects and deployments, queues jobs, serves the UI and exposes the API.
- **Dashboard**: the React/TypeScript application under `frontend/`. The production build is copied into the Go server's web directory.
- **Machine agent**: a Linux worker installed on each remote host. It sends heartbeats, claims deployment/Docker jobs, runs builds and reports results.
- **Control-plane host**: the local machine running the Go process. It is available as a deployment target only when the process is Linux and `NANOVERCEL_REMOTE_ONLY` is not `true`.
- **Project**: a Git repository plus branch, runtime, build/start commands, environment values, health path, domain and target machine.
- **Deployment**: an immutable attempt to fetch a commit, sync environment, build, start and verify a project.
- **Workspace/tenant**: an isolation boundary for users, projects, machines, GitHub connections and backup visibility.

One control-plane instance should use one state volume. Do not run multiple replicas against the same JSON state file or Compose volume.

## 2. Installation choices

### Local development

Requirements: Git, Go 1.26+, Node.js 24+ and npm.

```bash
git clone https://github.com/SUNNYKUMAR1232/nanovercel-devops.git
cd nanovercel-devops
bash setup.sh
export NANOVERCEL_STATE="$HOME/.nanovercel/state.json"
mkdir -p "$HOME/.nanovercel"
export NANOVERCEL_PUBLIC_IP=127.0.0.1
read -rsp "Choose a local admin password: " NANOVERCEL_PASSWORD && echo
export NANOVERCEL_PASSWORD
./nanovercel
```

Open `http://localhost:9090`. The local process is for development and demonstrations. Do not expose it publicly without HTTPS and access controls.

### Docker Compose

Create `.env` once. Never commit it.

```bash
python3 -c 'import secrets; open(".env","x").writelines(k+"="+secrets.token_hex(32)+"\n" for k in ["NANOVERCEL_PASSWORD","NANOVERCEL_SECRET","NV_LOCAL_AGENT_TOKEN"])'
chmod 600 .env
docker compose up -d --build --wait
```

The `nanovercel` service listens on port 9090 inside the network and binds to `127.0.0.1:${NV_PORT:-9090}` on the host. State is stored in the named `state` volume. The image runs as UID/GID `10001` and has a `/healthz` Docker health check.

For local Docker management, explicitly enable the profile:

```bash
docker compose --profile local-agent up -d --build --wait
```

This mounts `/var/run/docker.sock`; it gives the sidecar host-equivalent Docker authority. Only enable it on a trusted machine. For HTTPS through the bundled Caddy service:

```bash
docker compose --profile https --profile local-agent up -d --build --wait
```

Set `NV_DOMAIN` in `.env`, point DNS to the server and allow ports 80/443. If another reverse proxy terminates TLS, omit the `https` profile and preserve `Host` and `X-Forwarded-Proto` headers.

### Dedicated Ubuntu control plane

Review [`install.sh`](../install.sh) before running it. The installer may install Caddy/PostgreSQL packages, create swap, replace proxy configuration and create a privileged system service.

```bash
git clone https://github.com/SUNNYKUMAR1232/nanovercel-devops.git
cd nanovercel-devops
sudo env NANOVERCEL_REPO="$PWD" bash ./install.sh
systemctl is-active nanovercel caddy
curl -fsS http://127.0.0.1:9090/healthz
```

Use the generated administrator password privately. Put the dashboard behind a stable HTTPS origin before enabling OAuth or enrolling remote machines.

## 3. First-time setup

1. Sign in as the built-in `admin`, or register a workspace only when registration is intentionally enabled.
2. Open **Settings → GitHub** and connect the GitHub account that owns the repositories. A GitHub connection belongs to the current user and workspace.
3. Open **Resources → Add machine** for every remote host. Copy that machine's private install command and run it on the host. The machine becomes online after its first heartbeat.
4. Open **Deploy project**, select a repository and branch, choose the target machine, and select VM or Docker.
5. Add environment values in the project form or project settings. Uploading `.env` is a browser-local parsing action; values are sent over the authenticated API and stored as project secrets.
6. Set a health path that returns success without authentication. For an app, listen on `0.0.0.0` and the configured `PORT`.
7. Deploy, watch the workflow drawer, open the live URL, then configure the domain and HTTPS if needed.

## 4. Deploying projects

### Runtime choices

| Runtime | Build/start behavior | Best for |
| --- | --- | --- |
| `frontend-static` | Builds and serves a publish directory through Caddy | Vite, React, static HTML |
| `node` | Installs dependencies, runs build/start commands and systemd | Express, Nest, Node services |
| `python` | Installs `requirements.txt`, starts Uvicorn by default | FastAPI and Python services |
| `go` / `custom` | Builds a Go/custom binary | Go services |
| `nextjs-standalone` | Builds a standalone Next.js app and starts it | Next.js server apps |
| Dockerfile | Builds committed Dockerfile content on the selected machine | Reproducible container builds |
| Registry image | Pulls a configured image reference | Prebuilt images |

Docker deployments require a connected machine and are not run directly on a remote-only control plane. The worker creates a candidate container, runs the health check, and attempts to restore the previous container if verification fails. Recovery is best effort; database contents are not rolled back.

### Monorepos

Use **Repository root directory** for a subdirectory such as `apps/web`. Set the build command and static publish directory relative to that root. Deploy API and web as separate NanoVercel projects when they need separate processes. Set the web project's **API backend project ID** to route `/api/` through the API service.

### Environment values

Environment values may be required during build and runtime. Values embedded in a browser bundle are public. Keep production secrets in project settings or the supported secret manager, not in Git. A blank existing value means “keep the saved value”; remove a row to delete it.

### Automatic deployment

**Automatic deployment** enables branch polling and webhook-triggered updates. Webhook registration is a separate setting and requires GitHub permission. Automatic deployment uses the configured project branch; the project panel shows the latest recorded change on that branch.

### Workflow stages

The deployment drawer reports:

1. **Source** — fetch the selected branch/commit.
2. **Environment** — write the project environment for the build/runtime.
3. **Build** — install dependencies and compile.
4. **Start** — start systemd or the candidate Docker container.
5. **Verify** — check the configured health path.
6. **Complete** — mark the deployment ready and update routing.

A successful deployment alert includes the project, commit and live URL when one is available. The project side panel shows the latest change, machine, trigger, summary and links to the workflow log and live site.

## 5. Machines and placement

The control plane schedules work; the machine agent executes it. A machine is **online** after a heartbeat and **offline** after approximately two minutes without one. Offline machines queue deployments until they reconnect.

Each machine has:

- a stable machine ID and workspace ownership;
- provider, public IP, status and heartbeat time;
- CPU, memory, disk and uptime telemetry;
- an agent setup command and service information;
- Docker resources when the Docker engine is available.

For Linux agents, the installer can install Docker with `--install-docker`. The agent uses systemd for native applications and Docker/Compose commands for container workloads. Set `NANOVERCEL_AGENT_CONCURRENCY=1` on small hosts with memory-heavy builds. The agent may create a 2 GiB swap file on Linux hosts up to 2 GiB RAM unless `NANOVERCEL_AUTO_SWAP=0` is set.

### Remote terminal

Configure an SSH alias mapping on the control-plane service account:

```json
{"machine-id":"production"}
```

Set it as `NANOVERCEL_TERMINAL_SSH`. Use key authentication, a verified known-host entry and a least-privilege user. Never paste the machine installer or SSH private key into tickets or chat.

## 6. Docker management

The **Containers**, **Images**, **Volumes**, **Networks** and **Compose** views operate on the selected machine. Resources are tenant-scoped and protected containers cannot be changed. NanoVercel-managed volumes and networks carry `nanovercel.managed=true`; removal requires the label and an unused resource. Volume removal destroys data.

Compose stack definitions must be operator-reviewed files under `/etc/nanovercel/stacks/<name>/compose.yaml` on the full Linux agent. Use lowercase letters, numbers, hyphens and underscores in stack names. Keep the file tree root-owned and non-writable by group/other. Review bind mounts, privileged mode, build contexts and host networking before deploying a stack.

Docker audit history retains the latest 100 requests per machine with actor, target, action and status. Command output is limited and temporary; treat it as sensitive operational data.

## 7. Backups

Open **Settings → Project backups**. Backup visibility is owner-scoped: a user sees only their own projects; the primary admin sees admin-owned projects and the control plane. Environment values and webhook keys are never returned in backup project listings.

Create a policy with:

- project;
- deployment machine or control plane;
- daily, weekly or monthly frequency;
- UTC hour;
- retention count;
- enabled/paused state;
- optional immediate run.

Control-plane backups archive the control-plane state directory. Remote project backups run on the target agent. Keep backup directories access-controlled and copy critical backups off-host. A backup is not a database transaction rollback and does not restore external databases, DNS, GitHub settings or machine credentials automatically.

Before upgrades, stop the service and preserve:

- the state JSON;
- the adjacent encryption/key files;
- `.env` or systemd environment configuration;
- project databases and external data;
- backup archives.

Restore the state and its matching key together. Never use `docker compose down -v` unless intentionally deleting the state volume.

## 8. Domains, routing and analytics

Set a workspace main domain, point DNS at the serving machine and assign a project hostname in **Domains**. Caddy handles HTTPS when configured. Verify both the browser route and the health path after changing a domain.

For analytics, use **Web Analytics** and install the generated tracking script in the deployed site. Analytics stores paths without query strings/fragments, referrer hostnames, browser family, timestamps and hashed visitor IDs. It skips browsers signaling Global Privacy Control. Avoid sensitive information in paths or event names. A 30-minute gap starts a new session; reports cover the latest seven UTC calendar days.

## 9. Authentication, users and secrets

- Password sessions expire after seven days.
- Public registration is disabled unless `NANOVERCEL_ALLOW_REGISTRATION=true`.
- Google registration is separately controlled by `NANOVERCEL_ALLOW_GOOGLE=true`.
- GitHub OAuth needs `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` and a correct `NANOVERCEL_PUBLIC_URL` callback origin.
- GitHub repository credentials are per user/workspace and encrypted in the state directory.
- The admin Secret Manager can rotate machine tokens and integration credentials. Values are not returned after storage.
- Demo accounts are synthetic and cannot access real machine, terminal, secret or admin controls.

Treat the dashboard as host administration software. Builds, terminal commands, Docker sockets and Compose stacks can reach sensitive host resources. Restrict dashboard access, use HTTPS and deploy only trusted source.

## 10. Configuration reference

| Variable | Purpose / default |
| --- | --- |
| `NANOVERCEL_ADDR` | Listen address; default `127.0.0.1:9090` |
| `NANOVERCEL_PUBLIC_URL` | HTTPS dashboard origin used by OAuth |
| `NANOVERCEL_PUBLIC_IP` | Public host address used for generated routes |
| `NANOVERCEL_USERNAME` | Admin username; default `admin` |
| `NANOVERCEL_PASSWORD` | Admin password |
| `NANOVERCEL_SECRET` | Session signing secret; preserve across restarts |
| `NANOVERCEL_STATE` | State file; default `/var/lib/nanovercel/state.json` |
| `NANOVERCEL_WEB_DIR` | Built dashboard directory |
| `NANOVERCEL_CADDYFILE` | Caddy configuration path |
| `NANOVERCEL_BACKUP_DIR` | Backup directory; default `/var/lib/nanovercel/backups` |
| `NANOVERCEL_DEPLOY_LOG_DIR` | Deployment log directory adjacent to state by default |
| `NANOVERCEL_REMOTE_ONLY` | Set `true` to disable local host deployment |
| `NANOVERCEL_TERMINAL_SSH` | JSON machine-ID to SSH-alias mapping |
| `NANOVERCEL_ALLOW_REGISTRATION` | Enable password registration when `true` |
| `NANOVERCEL_ALLOW_GOOGLE` | Enable Google signup when `true` |
| `GITHUB_CLIENT_ID/SECRET` | GitHub OAuth application |
| `GOOGLE_CLIENT_ID/SECRET` | Google OAuth application |
| `NV_LOCAL_AGENT_TOKEN` | Local Docker sidecar token; use 32+ random characters |
| `NANOVERCEL_AGENT_CONCURRENCY` | Per-agent build concurrency |
| `NANOVERCEL_AUTO_SWAP` | Set `0` to skip automatic small-host swap setup |
| `GROQ_API_KEY`, `OPENROUTER_API_KEY`, `NANOVERCEL_GEMINI_TOKEN` | Optional AI providers |
| `BESZEL_URL`, `BESZEL_TOKEN` | Optional external Beszel monitoring |
| `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` | Optional alert delivery |

Use `.env.example` as a minimal starting point. Do not copy production values into it.

## 11. API and event model

The UI uses cookie-authenticated JSON endpoints. Important endpoint groups include:

| Area | Routes |
| --- | --- |
| Auth | `/api/auth/login`, `/api/auth/register`, `/api/auth/me`, `/api/auth/logout` |
| Projects | `/api/projects`, `/api/projects/env`, `/api/projects/action`, `/api/projects/logs` |
| Deployments | `/api/deployments/log`, `/api/deployments/stream` (SSE) |
| Machines | `/api/machines`, `/api/machines/heartbeat`, `/api/machines/jobs/claim`, `/api/machines/jobs/report` |
| Backups | `/api/backups/projects`, `/api/machines/backups/report` |
| GitHub | `/api/github/config`, `/api/github/repos`, OAuth callback routes |
| Metrics | `/api/metrics`, `/api/monitoring/beszel/overview`, `/api/monitoring/beszel/history` |
| Admin | `/api/admin/matrix`, `/api/admin/secrets/*`, `/api/admin/demo-account` |

Long-running deployment output is streamed as Server-Sent Events. The client falls back to polling when an SSE connection drops. Machine jobs are claimed once; reports must include the matching machine token and job ID. Do not expose machine tokens in logs or client bundles.

## 12. Troubleshooting

### Health check refused

Confirm the process listens on `0.0.0.0`, uses the configured port and exposes the selected health path without authentication. In Docker, the app's internal port and `NV_CONTAINER_PORT` must agree. Inspect the deployment workflow log and the candidate container logs.

### Machine stuck offline or deployment queued

Check the agent service, dashboard reachability, token validity, system clock, firewall and last heartbeat. Re-run the current installer on an existing host after upgrading NanoVercel. Offline queues are intentionally retained until the machine reconnects.

### Private repository fetch fails

Reconnect GitHub for the project owner and verify repository permission. Remote agents may need their own Git credentials. The control plane's GitHub token is not automatically copied to remote hosts.

### Docker action unavailable

Verify Docker is installed, the agent user can run `docker ps`, the Docker socket is reachable and the machine is not protected. Check the Docker audit panel for the exact target and status.

### Login fails after restart

Preserve `NANOVERCEL_SECRET`, check the configured password environment and inspect the systemd/Compose environment without sharing it. A changed session secret invalidates existing sessions; a changed admin password affects only password login.

### Logs or live URL missing

Refresh dashboard metrics, confirm the project has a successful deployment and check that the project has a public URL/domain. A successful build can still fail runtime health verification.

## 13. Development and release workflow

Install dependencies and run checks from the repository root:

```bash
cd backend && go test ./...
cd ../frontend && npm ci && npm run build && npm test -- --run
```

Use focused branches such as `feat/<name>`, `fix/<name>`, `chore/<name>` or `docs/<name>`. Never edit `main` directly. Review `git diff --check`, keep secrets out of commits, push the branch, open a pull request and merge only after required checks pass. Keep backend and frontend changes compatible; deploy a matching Go binary and frontend build.

Useful files:

- [`backend/main.go`](../backend/main.go) — HTTP server startup. See [routes](../backend/routes.go) and the [feature map](CODE_MAP.md).
- [`backend/types.go`](../backend/types.go) — persisted project/deployment models.
- [`backend/machine-agent-worker.py`](../backend/machine-agent-worker.py) — machine protocol worker.
- [`frontend/src/App.tsx`](../frontend/src/App.tsx) — dashboard shell and navigation.
- [`frontend/src/components/projects/ProjectsPage.tsx`](../frontend/src/components/ProjectsPage.tsx) — project/deployment UI.
- [`compose.yaml`](../compose.yaml) and [`Dockerfile`](../Dockerfile) — container build and services.
- [`AGENTS.md`](../AGENTS.md) — repository agent workflow and safety rules.

## Further reading

- [Quickstart](quickstart.md)
- [Server installation](server.md)
- [Docker operations](docker.md)
- [Project deployment](deploy.md)
- [Machines and analytics](operations.md)
- [Accounts and access](access.md)
- [Troubleshooting](troubleshooting.md)
- [Development](development.md)
