# Multi-Machine Deployment Plan

## User requirements and decisions

- A signed-in workspace can register as many machines as it needs. Projects and machines must remain isolated by tenant.
- Each project has a default deployment machine. Automatic branch/configuration/environment deployments use that default.
- A manual deploy or rollback can optionally target a different machine without changing the project's default.
- Jobs targeting an offline machine remain queued and run when that machine reconnects.
- Hosting is direct from the selected machine: that machine runs the project and its own Caddy instance obtains TLS certificates for the assigned project domains. DNS records should resolve to that machine's public IP when the configured DNS provider can manage the zone.
- Machine setup should configure required runtime packages, app services, Caddy routes, and host-firewall HTTP/HTTPS rules. Cloud-provider security groups still need explicit setup unless a provider-specific integration is added.
- Each machine needs settings for manual configuration (initially, a public-IP override). Project deployment settings continue to own the project domain, runtime, port, and environment variables.
- Machine access should be a restricted, audited managed console (machine/agent/Caddy health, project service status/logs, and allowlisted lifecycle actions). Do not implement arbitrary remote shell execution.

## Current state

This feature is in progress and has not been validated or deployed. The worktree already contained unrelated uncommitted deployment-log UI changes before this task; preserve them.

Changes made so far, not yet validated:

- Added project/deployment machine IDs and a deployment claim timestamp.
- Added queue selection for a project's configured machine, plus token-authenticated claim/report/config handlers and heartbeat lease renewal.
- Added machine public-IP validation and a per-machine IP-override settings endpoint.
- Began changing automatic DNS records to use a project's selected machine IP.
- Added an initial Python machine worker and changed the installer to fetch and run it.
- Added first-pass machine assignment fields in project create/update handling.

Important incomplete items and risks:

- The Python worker currently overwrites `/etc/caddy/Caddyfile`; change it to manage a separate NanoVercel include and preserve existing machine configuration before using it.
- The worker and installer currently need Python/shell syntax checks, Go tests, and an end-to-end job test. Do not treat the agent runner as production-ready.
- Complete the worker's Caddy/TLS setup, runtime package handling, static-site behavior, deployment error reporting, and retry/lease recovery.
- Verify that application commands execute as the unprivileged `nanovercel-agent` user; only the trusted worker should perform narrowly scoped root operations.
- Complete machine settings and project/manual target selection UI.
- Add the restricted managed console. Never pass user-entered shell text through a machine job.
- Update project status/health checks and public URL presentation for machine-direct hosting.
- Handle DNS updates when machine IP, project domain, or target machine changes, and surface unsupported/manual DNS steps instead of silently reporting success.

## Implementation sequence

1. **Finish backend ownership and placement**
   - Validate that selected machines belong to the project's tenant on create, update, manual deploy, and claim.
   - Preserve local-host deployment behavior for projects without a selected machine.
   - Queue remote deployments while offline; recover stale claims without duplicating live work.
   - Validate user-supplied public IPs and domains before storing or generating DNS/Caddy configuration.
2. **Finish machine-direct domain and DNS flow**
   - Use existing tenant DNS-provider credentials/configuration to point each managed project hostname to its target machine.
   - Use a fresh machine heartbeat address unless a workspace owner configured an IP override.
   - Agent configuration polling should update a NanoVercel-owned Caddy include only, validate it, and reload Caddy without destroying unrelated routes.
   - Caddy on the worker should serve static projects and proxy runtime projects locally; only ports 80/443 need inbound web traffic. Explain cloud firewall/security-group requirements in the UI.
3. **Finish the restricted deployment agent**
   - Authenticate every poll/report with the machine token; return jobs/config only for that machine's tenant.
   - Execute project build/start commands as the dedicated unprivileged account, never as root.
   - Install only allowlisted system packages required by the selected runtime.
   - Report bounded logs, stage, commit, and terminal status; keep active leases alive and requeue abandoned work.
4. **Finish UI and managed machine console**
   - Add a project default-machine selector and a manual deployment-target override.
   - Add per-machine settings, including the manual public-IP override and clear/reset behavior.
   - Add an authenticated, tenant-scoped managed console for machine/agent/Caddy state, project service status/logs, and allowlisted service actions. No arbitrary command field or raw shell endpoint.
5. **Test and document**
   - Add focused tests for tenant ownership, online/offline queueing, claim/report/lease recovery, IP override, DNS target selection, and Caddy config preservation.
   - Run Go tests from `backend`, frontend build/lint, Linux shell syntax validation, and Python compile/tests.
   - Update user-facing setup instructions for DNS provider configuration and inbound TCP 80/443.

## Acceptance criteria

- A workspace can connect multiple machines and only sees/targets its own.
- A project deploys to its selected machine; an explicit manual override affects only that deployment.
- Auto-deploy triggers always use the project default machine.
- Offline-target deployments remain queued; reconnecting the target runs them exactly once and streams logs/status.
- Project domains resolve to the selected machine and are served there by Caddy with TLS when DNS/provider prerequisites are met.
- A machine IP change or manual override updates managed DNS records and worker Caddy config; missing credentials/DNS prerequisites are visible to the user.
- Existing local deployments and existing machine Caddy configuration remain intact.
- Managed console exposes only allowlisted operational data/actions and cannot run arbitrary commands.
- No production deployment occurs without explicit user approval.

## Relevant files

- Backend: `backend/types.go`, `backend/main.go`, `backend/deployer.go`, `backend/tenants.go`, `backend/dns_auto.go`, `backend/domains.go`, `backend/metrics.go`
- Agent: `backend/machine-agent-install.sh`, `backend/machine-agent-worker.py`
- Frontend: `frontend/src/types.ts`, `frontend/src/App.tsx`, `frontend/src/components/ProjectsPage.tsx`, `frontend/src/components/ConnectMachineModal.tsx`
- Existing targeted tests: `backend/machines_test.go`, `backend/deployment_workflow_test.go`

## Validation commands

```powershell
Set-Location backend
go test ./...
```

Also run the frontend project's existing build/lint scripts, `bash -n backend/machine-agent-install.sh` on a Linux-capable environment, and `python3 -m py_compile backend/machine-agent-worker.py`.
