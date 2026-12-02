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
| [web/index.html](web/index.html) | Embedded dark-mode DevOps dashboard with SVG sparklines, SSE live log viewer, rollback controls, domain editor, and stack presets |

---

## Capabilities

- **Multi-Stack Deployments:** Presets for Next.js (Standalone Compressed), Node.js, Python FastAPI/Uvicorn, Go binaries, and Static sites.
- **1-Click Rollbacks & GitHub Webhooks:** Roll back to any deployed commit hash or wire `/api/webhook/<projectId>?key=...` for push-to-deploy.
- **Watchdog & Auto-Heal:** Checks systemd + HTTP status every `15s`; automatically restarts crashed services and logs incident history.
- **Real-Time SSE Logs & Metrics Sparklines:** Stream live `journalctl -f` logs directly in the browser alongside RAM/CPU load sparklines.
- **PostgreSQL Ops & Backups:** Inspect DB sizes, take on-demand `.sql.gz` `pg_dump` snapshots, and download backups directly.
- **Storage Optimizer:** Post-deploy pruning + on-demand **Clean Storage** button (`npm`/`.next/cache`/`apt`/journal vacuuming) + directory breakdown.
- **Zero-Config SSL & Domains:** Automatic Caddy reverse-proxy + Let's Encrypt HTTPS configuration via UI.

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
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o nanovercel-linux .
```

Environment variables (`/etc/systemd/system/nanovercel.service`):
- `NANOVERCEL_ADDR` (default `127.0.0.1:9090`)
- `NANOVERCEL_PUBLIC_IP` (default `3.107.163.227`)
- `NANOVERCEL_PASSWORD` (admin dashboard password)
- `NANOVERCEL_STATE` (default `/var/lib/nanovercel/state.json`)
