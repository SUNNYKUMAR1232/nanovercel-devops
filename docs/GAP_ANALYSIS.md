# NanoVercel — Gap Analysis (Phase 0 Audit)

## 1. Python Worker → Go Agent Migration
- **Current**: `backend/machine-agent-worker.py` posts `{"token": TOKEN, ...}` to `/api/machines/heartbeat`, `/api/machines/jobs/claim`, and `/api/machines/jobs/report`.
- **Gap**: `agent/internal/agent/heartbeat.go` currently sends `X-Agent-Secret` instead of the `token` body field expected by the existing `/api/machines/heartbeat` handler, and does not yet implement `/api/machines/jobs/claim` or `/api/machines/jobs/report`.
- **Action (Phase 1)**: Align `agent/` with the exact `/api/machines/*` JSON contract (`token` in body) and add job claim/report loop.

## 2. Unified Infrastructure Dashboard (Phase 2)
- **Current**: `BeszelMonitoringPanel.tsx` is wired on `OverviewPage.tsx` and `/proc` metrics work as fallback.
- **Gap**: `MachinesPage.tsx` and `ProjectsPage.tsx` do not yet surface Beszel per-container stats or systemd unit status from the Go agent.
- **Action (Phase 2)**: Surface container and systemd status per server in `MachinesPage.tsx`.

## 3. Remote Operations & Deployment Reliability (Phases 3–4)
- **Current**: `/api/projects/action` and `/api/machines/jobs/*` exist on the control plane.
- **Gap**: `agent/` has `docker.Manager` and `systemd.Manager` stubs, but no typed job dispatcher, bounded log capture, or health-check rollback wired to `/api/machines/jobs/report`.
- **Action (Phases 3–4)**: Implement typed job execution (`docker.restart`, `systemd.restart`, `deploy`) with bounded output and timeouts in `agent/`.

## 4. Operations, Alerts & Hardening (Phases 5–7)
- **Current**: Caddy domain checks and Postgres backups exist.
- **Gap**: Telegram notifications, configurable resource thresholds (75% / 85% / 95%), and WireGuard private networking are not yet implemented.
- **Action (Phases 5–7)**: Add alert rules, Telegram webhook, and agent installation/upgrade scripts.
