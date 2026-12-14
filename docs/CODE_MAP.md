# Find code by feature

Start with a URL in [routes.go](../backend/routes.go). Follow its handler name to the implementation and check the wrapper and tenant checks before changing access. [analytics.go](../backend/analytics.go) registers traffic endpoints separately. [web_routes.go](../backend/web_routes.go) serves the dashboard, installer and Python worker.

For example, follow `/api/projects/env` to `handleProjectEnv` in `handlers_project_settings.go`. Follow `saveStateLocked` to `state.go` and `State.MarshalJSON` to `state_secrets.go` to see how that change reaches disk.

## Feature owners

Dashboard paths start at [frontend/src](../frontend/src/). A trailing slash means a folder under [components](../frontend/src/components/). Go files are in [backend](../backend/) in one package. Test names are starting points for related behavior.

| Task | Dashboard | Backend | Related test |
| --- | --- | --- | --- |
| Login, sessions, membership | Auth.tsx, App.tsx | session.go, tenants.go, github_login.go, google_oauth.go | github_login_test.go |
| Admin, demo, security | admin/ | admin_users.go, admin_secrets.go, demo.go, security.go | admin_users_test.go, security_test.go |
| Create or update a project | App.tsx, projects/ | handlers_projects.go, handlers_project_settings.go, stack_defaults.go | project_automation_test.go |
| Inspect a repo or Compose stack | projects/RepositoryPreview.tsx | repository.go, repository_preview.go, compose.go, preflight.go | repository_test.go, compose_test.go |
| Deploy, restart, remove | projects/, deploymentMode.ts | handlers_project_actions.go, deployer.go, job_controls.go, stack_cleanup.go | deployment_workflow_test.go, removal_test.go |
| Deployment and project logs | projects/DeploymentHistory.tsx, runHistory.ts | handlers_logs.go, deployment_logs.go, deployer.go | deployment_logs_test.go |
| Environment and secrets | secrets/, projects/EnvFileUpload.tsx, envFile.ts | secrets.go, secret_vault.go, vault_startup.go, generated_secrets.go, project_secret_rotation.go, state_secrets.go | secrets_test.go, state_secrets_test.go |
| GitHub automation | App.tsx | handlers_webhooks.go, github_auto.go, github_accounts.go | github_auto_test.go |
| Fleet, services, containers | machines/, useFleet.ts, machineTasks.ts | tenants.go, services.go, docker.go | machines_test.go, docker_test.go |
| Metrics and alerts | overview/, projects/ProjectAlerts.tsx | handlers_metrics.go, metrics.go, beszel.go, alerts.go | beszel_test.go |
| Domains, Caddy, DNS | domains/ | domains.go, dns_auto.go, routing_repair.go, deployer.go | routing_repair_test.go |
| Backup and retention | backups/ | handlers_backups.go, project_backups.go, postgres_ops.go | project_backups_test.go |
| Terminal and agent transport | terminal/ | terminal.go, terminal_agent.go, terminal_pty_linux.go | terminal_agent_test.go |
| Traffic analytics | pages/AnalyticsView.tsx | analytics.go, analytics.js | analytics_test.go |
| AI chat and retrieval | assistant/, assistantStream.ts | groq_ai.go, openrouter.go, rag.go, gemini/server.ts | rag_test.go, gemini/quota.test.ts |

## Cross-cutting changes

- **Startup and storage**. [main.go](../backend/main.go) starts the server and background work. Check [state.go](../backend/state.go), [Go structs](../backend/types.go) and [TypeScript types](../frontend/src/types.ts) together for schema changes.
- **Dashboard**. Start at [main.tsx](../frontend/src/main.tsx) and [App.tsx](../frontend/src/App.tsx) for navigation and callbacks. Keep feature styles beside components and reusable controls in `components/shared/`. Pure logic tests live in [frontend/tests](../frontend/tests/).
- **Remote jobs**. Trace claim and report routes into Go handlers and [machine-agent-worker.py](../backend/machine-agent-worker.py). Run the matching `backend/test_worker_*.py` tests. The separate [Go agent](../agent/cmd/agent/main.go) is experimental. See [protocol gaps](GAP_ANALYSIS.md).
- **Packaging**. Check [Dockerfile](../Dockerfile), [compose.yaml](../compose.yaml), [CI](../.github/workflows/ci.yml) and [installation](default-installation.md). Edit dashboard source under `frontend/src`. Exclude bundled output under `backend/web/dist` from code searches.

## Search from the repository root

```sh
git grep -n -F '/api/projects/env' -- backend/*.go frontend/src
git grep -n -E 'func .*handleProjectEnv|func .*saveStateLocked' -- backend/*.go
git grep -n -F '/api/machines/jobs/' -- backend/*.go backend/machine-agent-worker.py agent
git ls-files '*_test.go' 'backend/test_*.py' 'frontend/tests/*' 'backend/gemini/*.test.ts'
```

See [AGENTS.md](../AGENTS.md) for checks and constraints. Update this map when moving a feature or changing its entry point.
