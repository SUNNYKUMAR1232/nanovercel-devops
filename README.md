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
- `NANOVERCEL_PASSWORD` (admin dashboard password)
- `NANOVERCEL_STATE` (default `/var/lib/nanovercel/state.json`)
- `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` (Google sign-up/sign-in)
- `GITHUB_APP_ID` and `GITHUB_APP_SLUG` (GitHub App identity)
- `GITHUB_APP_PRIVATE_KEY_FILE` (optional; defaults to `/var/lib/nanovercel/github_app_private_key.pem`)
- `GITHUB_APP_WEBHOOK_SECRET` (secret configured in the GitHub App webhook settings)

### Google Sign-Up and Sign-In

Create a Google OAuth 2.0 web client and add `https://<your-domain>/api/auth/google/callback` as an authorized redirect URI. Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` in the NanoVercel systemd service environment, then restart the service. Google sign-in creates a workspace for a new verified email and links to an existing account with the same verified email.

### GitHub App Repository Access

Create a GitHub App under **Settings → Developer settings → GitHub Apps**. Grant **Contents: Read-only** and **Metadata: Read-only** repository permissions, set its **Setup URL** to `https://<your-domain>/api/auth/github/callback`, and set the webhook URL to `https://<your-domain>/api/webhook/github-app` with the **Push** event enabled. Add `GITHUB_APP_ID` and `GITHUB_APP_SLUG` to the NanoVercel service environment, set `GITHUB_APP_WEBHOOK_SECRET` to the same webhook secret, and restart the service. Store the downloaded private key using **Secret Manager → GitHub App private key**, or set `GITHUB_APP_PRIVATE_KEY_FILE` to a protected key file.

After the platform administrator configures the GitHub App credentials, each NanoVercel user can choose **Install GitHub App** in Settings and select repositories from their own GitHub account. NanoVercel stores installations per user, shows only that user's installed repositories, and uses the project creator's installation for deployments. It creates short-lived GitHub App installation credentials on the server; no personal access token is entered or persisted.

### Admin Secret Manager

The global super-admin can manage file-backed GitHub/Groq/Cloudflare/DNS credentials and machine-agent tokens from **Secret Manager**. Project environment secrets are excluded and remain managed through project settings. Existing integration values are never returned and can be replaced or deleted, while machine tokens can be rotated and are shown only once. Secrets managed through host or systemd environment variables remain read-only and must be changed on the server. Rotating a machine token invalidates its previous token.

Machine setup installs a restricted systemd service that sends an outbound heartbeat to the control plane. It does not install the NanoVercel control plane, modify firewall rules, or run project deployments. The machine needs Linux with systemd and outbound HTTPS access.

### Shared Demo Account

The global super-admin can create or rotate a shared demo login from **Admin Matrix**. Demo users share a 10-message chatbot quota per UTC day and can create up to two sample project records. The single demo machine is simulated; demo projects are never built or deployed, and demo sessions cannot access real machine controls, terminal, secrets, or admin APIs. Chat prompts go to the configured AI provider, so demo users should not enter confidential data. The generated password is shown only once.
