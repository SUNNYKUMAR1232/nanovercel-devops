# NanoVercel — Gemini Knowledge Base

This knowledge base provides a verified, concise reference for Gemini agents working in `NanoVercel-v1`. For mandatory engineering rules, security constraints, and workflow requirements, always defer to `AGENTS.md`.

## 1. Project Overview & Verified Stack

NanoVercel is a self-hosted deployment and operations dashboard for connecting GitHub repositories, managing target machines, deploying native/Docker/Compose workloads, configuring Caddy reverse-proxy routing, and monitoring host health.

- **Control Plane (`backend/`)**: Go 1.26 (`package main`, `module nanovercel`) single-binary HTTP server. Handles routing, HMAC-cookie auth, tenant ownership, JSON-file state, deployments, Caddy/systemd integration, machine protocol, metrics, backups, Docker operations, and embedded frontend assets.
- **Frontend (`frontend/`)**: React 19 + TypeScript + Vite + Ant Design 6 (`antd`), `recharts`, `@xterm/xterm`, `oxlint`.
- **Production Machine Worker (`backend/machine-agent-worker.py`)**: Legacy Python 3 worker handling heartbeats, repository checkout, Docker/systemd execution, and job claim/report.
- **Experimental Go Agent (`agent/`)**: Separate Go `nanovercel-agent` module under incremental development; not yet a full replacement for `backend/machine-agent-worker.py` (see `docs/GAP_ANALYSIS.md`).
- **Optional Gemini Service (`backend/gemini/`)**: Optional TypeScript service with its own lockfile; not required for core control-plane operation.
- **Containerization (`compose.yaml`, `Dockerfile`)**: Local/control-plane Docker setup. The local-agent profile mounts the Docker socket and must be treated as trusted-host functionality.

## 2. Repository Map

- **Control Plane (`backend/`)**:
  - `main.go` starts the server. See `routes.go`, `session.go`, `state.go` and [the feature map](docs/CODE_MAP.md).
  - `types.go`: Persisted and transport structs (JSON tags are compatibility-sensitive).
  - `tenants.go`, `security.go`, `admin_users.go`, `admin_secrets.go`: Sessions, tenant ownership, RBAC, and integration secrets.
  - `repository.go`, `repository_preview.go`: Untrusted GitHub/repository inspection.
  - `deployer.go`: Deployment lifecycle, env sync, systemd, Caddy, health checks, rollback, cleanup.
  - `compose.go`, `preflight.go`, `project_secret_rotation.go`, `state_secrets.go`, `secret_vault.go`: Compose analysis/readiness and encrypted project secrets.
  - `docker.go`, `project_backups.go`, `postgres_ops.go`: Docker inventory/actions and backup tooling.
- **Frontend (`frontend/src/`)**:
  - `App.tsx`, `Auth.tsx`, `useFleet.ts`, `types.ts`: Top-level dashboard, auth/session flow, fleet state.
  - `components/`: Focused pages (`OverviewPage.tsx`, `MachinesPage.tsx`, `ProjectsPage.tsx`, `DomainsPage.tsx`, `SecurityPage.tsx`, `SecretManagerPage.tsx`, `TerminalPage.tsx`, `AdminMatrixPage.tsx`, `AiAssistantPage.tsx`, `BeszelMonitoringPanel.tsx`).
  - `tests/`: Node test-runner (`node --test tests/*.test.mjs`) unit tests for pure frontend logic.
- **CI/CD & Scripts**:
  - `.github/workflows/ci.yml`: Frontend lint/test/build/audit, backend test/vet/build/vuln scan, conditional Linux packaging.
  - `.github/workflows/deploy-production.yml`: Triggers on successful `CI` on `main`; runs `./self-update.sh <head_sha>` over SSH.
  - `scripts/install-agent.sh`, `install.sh`, `self-update.sh`, `setup.ps1`, `setup.sh`: Host setup and update scripts.
- **Documentation (`docs/`)**:
  - `CURRENT_ARCHITECTURE.md`, `GAP_ANALYSIS.md`, `docker-audit.md`, `operations.md`, `deploy.md`, `access.md`, `ci-cd.md`, `troubleshooting.md`.

## 3. Verified Commands & Quality Gates

Run from the appropriate directory:

```bash
# Backend (Go)
cd backend && go test ./...
cd backend && go vet ./...
cd backend && go build -trimpath -o ../nanovercel-linux .

# Python Worker
cd backend && python -m unittest discover -p 'test_worker_*.py'

# Frontend (Node / Vite)
cd frontend && npm ci
cd frontend && npm run lint
cd frontend && npm test
cd frontend && npm run build

# Optional Gemini service
cd backend/gemini && npm ci && npm test

# Compose validation
docker compose -f compose.yaml config --quiet
```

## 4. Key Constraints & Security Boundaries

- **Single-Host JSON State**: State is stored in a JSON file using atomic temp-file/rename and restrictive permissions. Protect shared state with repository mutexes.
- **Secrets**: Encrypted at rest when `NANOVERCEL_SECRET_KEY` is configured; never log, return to clients, or commit `.env` files/keys. Temporary runtime secret files in `machine-agent-worker.py` must be mode `0600` and cleaned up in `finally` blocks.
- **Untrusted Inputs**: Treat GitHub data, manifests, Dockerfiles, Compose files, webhooks, logs, and machine reports as untrusted. Never interpolate untrusted values into shell commands.
- **Git Workflow**: Never edit directly on `main`. Use `feat/`, `fix/`, `chore/`, or `docs/` branches, preserve unrelated user changes, and verify `git diff --check` before committing.
