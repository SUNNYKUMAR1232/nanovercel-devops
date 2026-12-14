# NanoVercel — Current Architecture (Phase 0 Audit)

## 1. Repository & Stack Overview
- **Control Plane (`backend/`)**: Single-binary Go HTTP server (`package main`) with embedded/served React frontend.
- **Frontend (`frontend/`)**: React + TypeScript + Vite + Ant Design (`antd`).
- **Machine Worker (`backend/machine-agent-worker.py`)**: Legacy Python 3 worker using `urllib.request` and `subprocess` for heartbeats, config sync, and job claim/report.
- **Go Agent (`agent/`)**: New Go module (`nanovercel-agent`) scaffolded for Phase 1+ to replace the Python worker incrementally.
- **Monitoring (`beszel/` + `backend/beszel.go`)**: Cloned `henrygd/beszel` open-source source code + Go adapter (`/api/monitoring/beszel/overview`, `/api/monitoring/beszel/history`) with `/proc` fallback.

## 2. Existing Backend APIs (`backend/routes.go`)
- **Auth & Tenants**: `/api/auth/login`, `/api/auth/register`, `/api/auth/logout`, `/api/auth/me`, `/api/auth/github`, `/api/auth/google`, `/api/tenants/members`
- **Machines & Agent Protocol**:
  - `GET/POST/DELETE /api/machines` (tenant-scoped machine registry)
  - `POST /api/machines/settings`
  - `POST /api/machines/heartbeat` (accepts `token` + host metrics)
  - `POST /api/machines/config`
  - `POST /api/machines/jobs/claim`
  - `POST /api/machines/jobs/report`
- **Projects & Deployments**:
  - `/api/projects`, `/api/projects/primary`, `/api/projects/env`, `/api/projects/action`
  - `/api/deployments/log`, `/api/deployments/stream` (SSE)
  - `/api/projects/logs`, `/api/projects/logs/stream` (SSE)
- **Monitoring & Operations**:
  - `/api/metrics` (`/proc` + machine state)
  - `/api/monitoring/beszel/overview`, `/api/monitoring/beszel/history`
  - `/api/backups/create`, `/api/backups/download`
  - `/api/tunnel`, `/api/domains/check`
- **Admin & Secrets**: `/api/admin/matrix`, `/api/admin/secrets/*`, `/api/admin/demo-account`

## 3. Existing Frontend (`frontend/src/components/`)
- `OverviewPage.tsx` (includes `BeszelMonitoringPanel.tsx`), `MachinesPage.tsx`, `ProjectsPage.tsx`, `DomainsPage.tsx`, `SecurityPage.tsx`, `SecretManagerPage.tsx`, `TerminalPage.tsx`, `AdminMatrixPage.tsx`, `AiAssistantPage.tsx`.
