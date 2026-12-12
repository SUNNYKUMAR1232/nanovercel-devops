# NanoVercel — Lightweight EC2 DevOps Host Engine

A single-binary Go (`<15 MB` RAM) Vercel-like DevOps Host Engine built specifically for `1 GB` RAM EC2 Free-Tier instances. Manage multiple GitHub applications, reverse proxy SSL routes, PostgreSQL snapshots, and live telemetry without touching SSH.

---

## Project Structure & Architecture

- **`backend/`** — Go backend (`go.mod`, `main.go`, `deployer.go`, `metrics.go`, `postgres_ops.go`, `security.go`, `domains.go`, `dns_auto.go`, `github_auto.go`, `groq_ai.go`, `rag.go`, `terminal.go`, `tunnel.go`, `types.go`)
- **`frontend/`** — React + TypeScript + Vite + Ant Design (`antd`) dashboard
- **`setup.sh`** — One-command setup for Linux / macOS
- **`setup.ps1`** — One-command setup for Windows (PowerShell)

| Component | Responsibility |
| :--- | :--- |
| [backend/main.go](backend/main.go) | HTTP router, HMAC cookie auth, SSE log streaming, backup/cleanup endpoints, GitHub webhook receiver |
| [backend/types.go](backend/types.go) | Project, Deployment, Incident, Backup, and Telemetry structs |
| [backend/metrics.go](backend/metrics.go) | `/proc` telemetry, 60-sample history ring buffer, HTTP latency probe, 15s auto-heal watchdog & daily storage cleanup |
| [backend/deployer.go](backend/deployer.go) | Git clone/pull/rollback, `.env` sync, `systemd` unit generation, Caddy reverse proxy & SSL reload, post-deploy cache pruning |
| [backend/postgres_ops.go](backend/postgres_ops.go) | PostgreSQL database inspection and gzipped `pg_dump` snapshot engine (10-backup retention) |
| [frontend/src/App.tsx](frontend/src/App.tsx) | React + Ant Design DevOps dashboard (Overview, Projects, Domains, AI Assistant, Security) |

---

## Capabilities

- **Frontend, Backend & Fullstack Deployments:** Presets for Next.js (`nextjs-standalone`), React / Vite / Vue Static SPAs (`frontend-static` at `0 MB` RAM via Caddy), Node.js / Express (`node`), Python FastAPI/Uvicorn (`python`), and Go (`go`).
- **Monorepo `rootDir` Support:** Deploy multiple services from one repository by targeting subdirectories (e.g., `frontend`, `backend`, `apps/api`).
- **Zero-CORS `/api/*` Proxy Linking:** Link a `frontend` or `fullstack` app to a `backend` service via `apiBackendId` so Caddy routes `/api/*` straight to the backend's internal port on the same origin.
- **1-Click Rollbacks & GitHub Webhooks:** Roll back to any deployed commit hash or wire `/api/webhook/<projectId>?key=...` for push-to-deploy.
- **Per-Project Deployment Settings:** Configure a repository branch, runtime, build/start commands, directories, health path, and masked environment variables. New projects are deployed automatically by default; configuration and environment changes, GitHub pushes, and branch polling trigger redeploys when auto-deploy is enabled.
- **Watchdog & Auto-Heal:** Checks systemd + HTTP status every `15s`; automatically restarts crashed services and logs incident history.
- **Real-Time SSE Logs & Metrics Sparklines:** Stream live `journalctl -f` logs directly in the browser alongside RAM/CPU load sparklines.
- **PostgreSQL Ops & Backups:** Inspect DB sizes, take on-demand `.sql.gz` `pg_dump` snapshots, and download backups directly.
- **Storage Optimizer:** Post-deploy pruning + on-demand **Clean Storage** button (`npm`/`.next/cache`/`apt`/journal vacuuming) + directory breakdown.
- **Zero-Config SSL & Domains:** Automatic Caddy reverse-proxy + Let's Encrypt HTTPS configuration via UI.

---

## Frontend, Backend & Monorepo Deployments

NanoVercel supports fullstack apps as well as split Frontend + Backend architectures (from separate repositories or a single monorepo):

### 1. Frontend Static SPA (`frontend-static` — `0 MB` RAM Hosting)
- Ideal for React, Vite, Vue, Svelte, or static SPAs.
- Runs your build command (e.g. `npm install --no-audit --no-fund && npm run build && rm -rf node_modules`), requires **no internal port** (`port: 0`) and **no `startCmd`**, and consumes **0 MB runtime RAM**.
- Caddy serves the built **Publish Directory** (`publishDir`, default `dist`, or `build` / `out` / `.`) directly from disk with SPA fallback (`try_files {path} /index.html`).
- Status shows `LIVE · 200 · <ms>ms` when Caddy serves HTTP `200–399` (`serviceState: "static"`).

### 2. Monorepo `rootDir` Support
- Set **Monorepo Root Dir (`rootDir`)** (e.g., `frontend`, `backend`, `apps/web`, `apps/api`) when registering or editing an app.
- Git clones/pulls the repository once per project, while `.env` files, build commands, and `systemd` service `WorkingDirectory` execute inside `<appDir>/<rootDir>`.

### 3. Linked Frontend ↔ Backend `/api/*` Zero-CORS Proxying
- Assign each app a **Service Role** (`frontend`, `backend`, or `fullstack`) for clean filtering and architecture visibility.
- On any `frontend` or `fullstack` project, choose a target backend in **Proxy `/api/*` to Backend (`apiBackendId`)**.
- Caddy automatically rewrites `/api/*` on the frontend's public domain (and Primary `/`) directly to `127.0.0.1:<backendPort>`, eliminating CORS preflights and cross-origin cookie issues in production.

---

## One-Command EC2 / VPS Setup

Run on any fresh Ubuntu `amd64`/`arm64` EC2 or VPS (automatically sets up `2 GB` swap, PostgreSQL, Node.js 22 LTS, Caddy, `nanovercel`, and Cloudflare Tunnel):

```bash
curl -fsSL https://raw.githubusercontent.com/SUNNYKUMAR1232/nanovercel-devops/main/install.sh | sudo bash
```

Optional custom password:
```bash
curl -fsSL https://raw.githubusercontent.com/SUNNYKUMAR1232/nanovercel-devops/main/install.sh | sudo NANOVERCEL_PASSWORD="YourStrongPassword" bash
```

### Coding Agent Auto-Setup Prompt
Paste this into **any coding agent** (Antigravity, Claude Code, Cursor, Codex):

> Set up NanoVercel DevOps Host Engine on my Ubuntu EC2/VPS via SSH by running `curl -fsSL https://raw.githubusercontent.com/SUNNYKUMAR1232/nanovercel-devops/main/install.sh | sudo bash`, capture the printed Cloudflare HTTPS `/_deploy/` URL and password, deploy my GitHub repository using `nextjs-standalone` (or my app stack), and verify HTTP 200 over HTTPS.

---

## One-Command Local Setup (Any Machine)

### Linux / macOS
```bash
chmod +x setup.sh && ./setup.sh
```
Then run:
```bash
./nanovercel
```

The control plane serves its built UI from `frontend/dist`; the setup scripts build it alongside the backend. Set `NANOVERCEL_WEB_DIR` when the UI build is stored elsewhere.

### Windows (PowerShell)
```powershell
powershell -ExecutionPolicy Bypass -File .\setup.ps1
```
Then run:
```powershell
.\nanovercel.exe
```

### Development Mode
- **Backend:** `cd backend && go run .`
- **Frontend (React + Ant Design):** `cd frontend && npm run dev`

---

## Build & Run

```bash
cd backend
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o ../nanovercel-linux .
```

Environment variables (`/etc/systemd/system/nanovercel.service`):
- `NANOVERCEL_ADDR` (default `127.0.0.1:9090`)
- `NANOVERCEL_PUBLIC_IP` (default `3.107.163.227`)
- `NANOVERCEL_USERNAME` defaults to `admin`. Choose a name distinct from tenant emails.
- `NANOVERCEL_PASSWORD` enables administrator password sign-in. Direct builds have no fallback password. The Linux installer generates one when omitted.
- `NANOVERCEL_STATE` (default `/var/lib/nanovercel/state.json`)
- `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` (Google sign-up/sign-in)

### Dashboard sign-in

Set the environment variables on the Go server and restart it. Existing tenant users can enter their email and password. Sign out from the dashboard toolbar. Sessions expire after seven days. Use HTTPS outside localhost.

For GitHub sign-in, create a dedicated GitHub OAuth app. Set the homepage to the dashboard origin and the callback to that origin followed by `/api/auth/github/callback`. For local development use `http://localhost:9090/api/auth/github/callback` and open the dashboard using the same hostname.

- Set `NANOVERCEL_PUBLIC_URL` to the dashboard origin, defaulting to `http://localhost:9090`.
- Set `GITHUB_CLIENT_ID` and `GITHUB_CLIENT_SECRET` on the server.
- Optionally set `NANOVERCEL_GITHUB_USER_ID` to a single trusted numeric GitHub ID for administrator sign-in. Without it the administrator can link repositories after password login, but GitHub login cannot grant administrator privileges.

GitHub sign-in uses state and PKCE and requests the [GitHub OAuth repo scope](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps). This permission includes write access to public and private repositories and webhooks. Deploy project loads authorized repositories and fills the clone URL and default branch. First-time GitHub users get a separate workspace only when registration is enabled. Existing password users should sign in first and connect from Settings > GitHub or Deploy project. Accounts are linked by numeric GitHub ID, never by matching email.

Settings > GitHub also accepts a personal access token when OAuth is unavailable. Connections are per user and workspace. The legacy server token is not shared with users. Credentials are encrypted in the state file with a generated key beside it, named after the state file with a `.github.key` suffix. Protect both files and back up the key separately. Only run trusted code and grant access to trusted users on this host. The built-in terminal and build processes share host privileges.

Control-plane Git operations use the project owner's connection for HTTPS github.com repository URLs. Remote machine agents need their own private-repository credentials. Automatic webhook creation is opt-in for new projects. Disconnect removes the saved token locally. It preserves the sign-in identifier for GitHub-only accounts. Existing webhooks remain. To revoke the OAuth grant, visit [Authorized OAuth Apps](https://github.com/settings/applications).

### Google Sign-Up and Sign-In

Public registration and Google workspace creation are disabled by default. Enable the Sign up form with `NANOVERCEL_ALLOW_REGISTRATION=true` on trusted networks only. New accounts receive workspace access immediately, including deployment tools. Google registration is separately controlled by `NANOVERCEL_ALLOW_GOOGLE=true`.


Create a Google OAuth 2.0 web client and add `https://<your-domain>/api/auth/google/callback` as an authorized redirect URI. Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` in the NanoVercel systemd service environment, then restart the service. Google sign-in creates a workspace for a new verified email and links to an existing account with the same verified email.

### Compact builds

Setup and update scripts use `npm run build:compact` in the frontend and `go build -trimpath -ldflags="-s -w"` for the server. The release keeps one gzip copy of each compressed JavaScript and CSS asset. NanoVercel serves the original URLs, decompressing on demand for clients without gzip support. Deploy the compact frontend with the matching Go server.

Use `npm run build` for a conventional static build, including Vite preview. Use a regular Go build when debugging with symbols.

### Users and marketing preferences

Super-admins can open **Settings → Users** to search accounts by email, GitHub username or workspace. The directory excludes the built-in administrator and shared demo account. Sign-in counts start with this release and include registration. Earlier activity is not reconstructed.

Marketing email is optional and off by default. People with an account email can change their choice in **Settings → Email preferences**. GitHub-only accounts without an email address cannot subscribe. **Export subscribers** checks subscriptions again and downloads only matching email addresses. Export a fresh list before each campaign because existing CSV files do not reflect later opt-outs. NanoVercel does not send campaigns or verify ownership of password-registration email addresses.

### Admin Secret Manager

The global super-admin can manage file-backed GitHub/Groq/Cloudflare/DNS credentials and machine-agent tokens from **Secret Manager**. Project environment secrets are excluded and remain managed through project settings. Existing integration values are never returned and can be replaced or deleted, while machine tokens can be rotated and are shown only once. Secrets managed through host or systemd environment variables remain read-only and must be changed on the server. Rotating a machine token invalidates its previous token.

Machine setup installs a restricted systemd service that sends an outbound heartbeat to the control plane. It does not install the NanoVercel control plane, modify firewall rules, or run project deployments. The machine needs Linux with systemd and outbound HTTPS access.

### Shared Demo Account

The global super-admin can create or rotate a shared demo login from **Admin Matrix**. Demo users share a 10-message chatbot quota per UTC day and can create up to two sample project records. The single demo machine is simulated; demo projects are never built or deployed, and demo sessions cannot access real machine controls, terminal, secrets, or admin APIs. Chat prompts go to the configured AI provider, so demo users should not enter confidential data. The generated password is shown only once.

## Live web analytics

Open Web Analytics and select a project, or choose More > Web Analytics from its Projects row. NanoVercel Control Plane automatically measures signed-in pageviews for the current workspace. For other projects, expand Set up tracking and copy the script tag shown in the report into the site's HTML and redeploy. The site's dedicated NanoVercel domain must serve `/_deploy/analytics.js` and forward `/_deploy/api/analytics/event` to this server through Caddy. Shared path-only deployments are unsupported. To record a named event, call `window.nanoTrack?.('checkout')` after the script loads.

Reports refresh every ten seconds. The seven UTC calendar days include today. A visitor is a random browser identifier stored locally, scoped to the source. Browsers that block storage can count again after reload. A 30-minute gap starts a new session. Duration spans the first and last pageview, and a single-page session counts as a bounce. Custom events are counted separately. The collector stores paths without query strings or fragments, referrer hostnames, browser family, timestamps and hashed visitor IDs. Avoid sensitive data in paths or event names. The tracker skips browsers signaling Global Privacy Control.

Daily event files live in the state file's adjacent `.analytics` directory. Each source has a 4 MiB daily limit and expired files are pruned on the next write. No historical visits are imported. Client-side counts can be affected by blockers or automated traffic.

## Machine resources

Resources shows NanoVercel Control Plane first when host metrics are available, followed by the registered machines visible in the workspace. Use Add machine to register a Linux host. Configure a reachable HTTPS main domain before installing the agent. Open the machine details and choose Agent setup to copy its private installation command. Run the command on the target Linux host with systemd. A machine stays pending until its first heartbeat and goes offline after two minutes without a heartbeat.

The page polls every ten seconds. CPU percentage requires two samples. Older agents can report one-minute load instead of CPU percentage. Reinstall the current agent to report CPU usage and uptime. Windows control plane disk usage refers to the drive containing the working directory.

Select a machine to open Services. Administrators can inspect the control plane's Windows services or systemd units. Other machines report systemd services through the Linux agent heartbeat. Reinstall older agents to enable this feature. The list refreshes every 15 seconds, and older reports are marked stale. The Resources tab retains CPU, memory, disk and agent setup details.

### Machine terminals

Terminal uses the Machines list. The control plane is available to the administrator and uses PowerShell on Windows or Bash on Linux. Commands run separately. Use a standalone `cd` to change directory.

For remote Linux machines, configure an OpenSSH host alias under the control plane service account with a least-privilege login, key authentication and a verified known-host entry. Set `NANOVERCEL_TERMINAL_SSH` to a JSON object such as `{"machine-id":"production"}` and restart NanoVercel. Each mapping grants the machine workspace owner and server administrator command access as that SSH user. The agent must be online. The UI shows the machine ID when configuration is missing.
