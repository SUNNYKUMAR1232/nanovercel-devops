# NanoVercel — Product Features & Architecture Reference

NanoVercel is a single-binary Go (`<15 MB` RAM) DevOps Host Engine designed for `1 GB` RAM EC2/VPS instances. It unifies GitHub deployments, Caddy reverse proxy & Auto-HTTPS, AutoDNS, PostgreSQL backups, security hardening, live telemetry, and an AI SRE assistant into one control plane.

---

## 1. Deployment Engine & Supported Stacks

NanoVercel manages application lifecycles via `systemd` and Caddy (`deployer.go`):

| Stack | Runtime | Port | Notes |
| :--- | :--- | :--- | :--- |
| `nextjs-standalone` | Node.js / Next.js SSR | Custom (e.g. `3000`) | Builds standalone output and runs via `systemd`. |
| `frontend-static` | Caddy Static File Server | `0` (0 MB RAM) | Serves `publishDir` (`dist`, `build`, `out`, `.`) with SPA fallback (`try_files {path} /index.html`). |
| `node` | Node.js / Express | Custom | Runs `npm install` + `startCmd` via `systemd`. |
| `python` | Python / FastAPI / Uvicorn | Custom | Runs Python app via `systemd`. |
| `go` | Compiled Go Binary | Custom | Compiles and runs native binary via `systemd`. |

### Key Deployment Capabilities
- **Monorepo `rootDir` Support**: Clone/pull once per project while running `.env` sync, build commands, and `systemd` `WorkingDirectory` inside `<appDir>/<rootDir>`.
- **Zero-CORS `/api/*` Proxy (`apiBackendId`)**: Link any `frontend` or `fullstack` project to a `backend` project; Caddy routes `/api/*` directly to `127.0.0.1:<backendPort>` on the same origin.
- **1-Click Rollbacks**: Roll back any project to a previous deployed commit hash.
- **GitHub Push-to-Deploy Webhooks**: `POST /api/webhook/<projectId>?key=<webhookKey>` triggers automated pull, build, and restart.
- **Post-Deploy Cache Pruning & Storage Cleanup**: Automatically prunes build caches after deploy; on-demand cleanup via `POST /api/system/cleanup` vacuums `npm`, `.next/cache`, `apt`, and `journalctl` logs.

---

## 2. Domains, Caddy Reverse Proxy & AutoDNS

- **Domain Management (`domains.go`)**:
  - `GET/POST /api/domains/check`: Verify DNS resolution and domain readiness.
  - `POST /api/domains/connect`: Attach a custom domain to a project and regenerate Caddy routes.
  - `GET/POST /api/domains/main`: Configure `MainDomain` and `MainDomainSSL` (Let's Encrypt Auto-HTTPS).
- **AutoDNS (`dns_auto.go`)**:
  - `GET/POST /api/domains/auto-dns`: Automatically sync A/CNAME records with supported DNS providers (e.g., Cloudflare, Route53) to point to the EC2 public IP.

---

## 3. PostgreSQL Operations & Backups

- **Snapshot Engine (`postgres_ops.go`)**:
  - `POST /api/backups/create`: Executes gzipped `pg_dump` (`.sql.gz`) snapshots with automatic 10-backup retention.
  - `GET /api/backups/download`: Downloads `.sql.gz` backup archives directly from the dashboard.
  - Inspects local PostgreSQL database and table sizes.

---

## 4. Security, Rate Limiting & Cloudflare

- **Authentication (`main.go`)**:
  - `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/me` using HMAC-signed HTTP-only cookies.
- **Security Controls (`security.go`)**:
  - `GET/POST /api/security`: Configure rate limiting (`requestsPerMin`, `burstSize`), security headers (HSTS, X-Frame-Options, etc.), and view/clear login lockouts.
  - `GET /api/metrics` uses a separate, higher-capacity rate-limit bucket so dashboard polling does not consume the general API quota.
  - `POST /api/security/block`: Block or unblock specific IP addresses.
  - `POST /api/security/cloudflare`: Configure Cloudflare integration/IP trust settings.

---

## 5. Observability, Watchdog & Remote Ops

- **Metrics & 15s Auto-Heal Watchdog (`metrics.go`)**:
  - `GET /api/metrics`: Returns `/proc` CPU, RAM, swap, and disk usage, a 60-sample history ring buffer, HTTP latency probes, and incident history.
  - Every `15s`, the watchdog checks `systemd` status and HTTP healthchecks; crashed services are automatically restarted and recorded in `Incidents`.
- **Real-Time SSE Logs (`main.go`)**:
  - `GET /api/deployments/stream` & `GET /api/projects/logs/stream`: Stream live build logs and `journalctl -f` runtime logs via Server-Sent Events (SSE).
- **Cloudflare Tunnel (`tunnel.go`)**:
  - `GET/POST /api/tunnel`: Manage quick HTTPS Cloudflare Tunnel URLs without requiring a custom domain.
- **Web Terminal (`terminal.go`)**:
  - `POST /api/terminal/exec`: Execute authenticated shell commands from the dashboard.
- **GitHub Integration (`github_auto.go`)**:
  - `GET/POST /api/github/config`: Report GitHub App installation status and manage repository automation settings.
  - `GET /api/auth/github` and `GET /api/auth/github/callback`: Start GitHub App installation, validate the callback and installation, and persist the installation ID.
  - Installation credentials are generated as short-lived tokens from `GITHUB_APP_ID`, `GITHUB_APP_SLUG`, and the app private key; no personal access token is stored.
  - `POST /api/webhook/github-app`: Verify GitHub App webhook signatures and queue deployments for matching repository pushes.

---

## 6. AI SRE Assistant & Product RAG

- **Endpoints (`groq_ai.go`)**:
  - `GET/POST /api/ai/config`: Configure AI provider (`groq`, `openai`, `anthropic`), model, and API key.
  - `GET /api/ai/models`: List available models for the configured provider.
  - `POST /api/ai/chat`: Context-aware SRE chat combining live server telemetry, embedded Product Feature RAG (`rag.go`), multi-turn history, and validated 1-click actions.
  - `POST /api/ai/autofix`: Automated diagnosis and remediation for failed deployments.
- **Supported 1-Click AI Actions**:
  - `restart_project`, `deploy_project`, `create_and_deploy_project`, `set_env_and_deploy`, `fix_git_safe_dir`, `sync_caddy`, `cleanup_storage`, `sync_autodns`, `clear_lockouts`.
