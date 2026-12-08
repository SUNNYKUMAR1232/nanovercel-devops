# NanoVercel — Lightweight EC2 DevOps Host Engine

A single-binary Go (`<15 MB` RAM) Vercel-like DevOps Host Engine built specifically for `1 GB` RAM EC2 Free-Tier instances. Manage multiple GitHub applications, reverse proxy SSL routes, PostgreSQL snapshots, and live telemetry without touching SSH.

---

## Architecture

| File | Responsibility |
| :--- | :--- |
| [main.go](main.go) | HTTP router, HMAC cookie auth, SSE log streaming, backup/cleanup endpoints, GitHub webhook receiver |
| [types.go](types.go) | Project, Deployment, Incident, Backup, and Telemetry structs |
| [metrics.go](metrics.go) | `/proc` telemetry, 60-sample history ring buffer, HTTP latency probe, 15s auto-heal watchdog & daily storage cleanup |
| [deployer.go](deployer.go) | Git clone/pull/rollback, `.env` sync, `systemd` unit generation, Caddy reverse proxy & SSL reload, post-deploy cache pruning |
| [postgres_ops.go](postgres_ops.go) | PostgreSQL database inspection and gzipped `pg_dump` snapshot engine (10-backup retention) |
| [../frontend/](../frontend/) | React + Vite dashboard source; production builds are served from `frontend/dist` |

---

## Capabilities

- **Frontend, Backend & Fullstack Deployments:** Presets for Next.js (`nextjs-standalone`), React / Vite / Vue Static SPAs (`frontend-static` at `0 MB` RAM via Caddy), Node.js / Express (`node`), Python FastAPI/Uvicorn (`python`), and Go (`go`).
- **Monorepo `rootDir` Support:** Deploy multiple services from one repository by targeting subdirectories (e.g., `frontend`, `backend`, `apps/api`).
- **Zero-CORS `/api/*` Proxy Linking:** Link a `frontend` or `fullstack` app to a `backend` service via `apiBackendId` so Caddy routes `/api/*` straight to the backend's internal port on the same origin.
- **1-Click Rollbacks & GitHub Webhooks:** Roll back to any deployed commit hash or wire `/api/webhook/<projectId>?key=...` for push-to-deploy.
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

## Build & Run

```bash
cd ../frontend && npm ci && npm run build
cd ../backend
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o ../nanovercel-linux .
cd ..
NANOVERCEL_WEB_DIR=frontend/dist ./nanovercel-linux
```

`NANOVERCEL_WEB_DIR` selects the external frontend build directory. By default, NanoVercel looks for `frontend/dist` next to its executable. The VPS installer builds the frontend and installs it at `/var/lib/nanovercel/web`.

Environment variables (`/etc/systemd/system/nanovercel.service`):
- `NANOVERCEL_ADDR` (default `127.0.0.1:9090`)
- `NANOVERCEL_PUBLIC_IP` (default `3.107.163.227`)
- `NANOVERCEL_PASSWORD` (admin dashboard password)
- `NANOVERCEL_STATE` (default `/var/lib/nanovercel/state.json`)
- `NANOVERCEL_WEB_DIR` (default `frontend/dist` next to the executable)
- `GITHUB_APP_ID` and `GITHUB_APP_SLUG` (GitHub App identity)
- `GITHUB_APP_PRIVATE_KEY_FILE` (optional; defaults to `/var/lib/nanovercel/github_app_private_key.pem`)
- `GITHUB_APP_WEBHOOK_SECRET` (secret configured in the GitHub App webhook settings)

Create a GitHub App with **Contents: Read-only** and **Metadata: Read-only** repository permissions. Set its Setup URL to `https://<your-domain>/api/auth/github/callback`, configure its webhook URL as `https://<your-domain>/api/webhook/github-app`, and subscribe to **Push** events. Set `GITHUB_APP_ID`, `GITHUB_APP_SLUG`, and `GITHUB_APP_WEBHOOK_SECRET` in the NanoVercel service environment. Store the downloaded private key in **Secret Manager → GitHub App private key** or point `GITHUB_APP_PRIVATE_KEY_FILE` at a protected key file. After the platform administrator configures the App, each NanoVercel user installs it from Settings and selects repositories from their own GitHub account. Installations and repository lists are user-specific; a project deploys with the installation of the user who created it. NanoVercel creates short-lived installation credentials server-side, so no personal access token is required. Remote deployment machines receive a short-lived token scoped to the deployed repository through their authenticated control-plane channel; tokens are not persisted.
