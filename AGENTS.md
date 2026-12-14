# NanoVercel project engineering contract

This file is the mandatory instruction set for agents and contributors working in this repository. It is based on the repository audit and the universal engineering prompt. Rules marked as verified describe current behavior; gaps and proposals MUST NOT be treated as implemented.

## Project purpose and verified architecture

NanoVercel is a self-hosted deployment and operations dashboard. Operators connect GitHub repositories, select machines, deploy native applications, Docker images, or reviewed Compose stacks, manage domains and Caddy routing, monitor machines, and perform operational actions.

Verified components:

- `backend/`: Go 1.26 single-binary control plane (`package main`) for HTTP routes, HMAC-cookie authentication, tenant authorization, JSON state, deployments, Caddy/systemd integration, machine protocol, metrics, backups, Docker operations, and frontend assets.
- `frontend/`: React 19 + TypeScript + Vite + Ant Design 6 dashboard.
- `backend/machine-agent-worker.py`: current legacy Python 3 worker for heartbeats, repository checkout, Docker/systemd work, job reporting, and resource-aware execution.
- `agent/`: separate Go 1.24 `nanovercel-agent` module under incremental development. It is not yet a complete replacement for the Python worker; see `docs/GAP_ANALYSIS.md`.
- `backend/gemini/`: optional TypeScript service with its own lockfile; it is not required for core operation.
- `compose.yaml` and `Dockerfile`: local/control-plane Docker deployment. The local-agent profile has Docker socket access and must be treated as trusted-host functionality.
- State is JSON-file based and designed for a single control-plane replica sharing one volume.

The deployment model includes native VM/systemd projects, Dockerfile or registry-image projects, and reviewed Compose stacks on full Linux agents. Caddy is the reverse proxy/TLS boundary. PostgreSQL snapshot tooling exists, but generalized backup/restore and zero-downtime deployment are not universal guarantees.

## Repository map and module boundaries

Start with [the feature and test map](docs/CODE_MAP.md).

- `backend/main.go` starts the server. `backend/routes.go` wires API handlers, `session.go` handles sessions, and `state.go` loads and saves state.
- `backend/types.go`: persisted and transport structs; JSON tags are compatibility-sensitive.
- `backend/tenants.go`, `security.go`, `admin_users.go`, `admin_secrets.go`: sessions, tenant ownership, access control, administration, and integration secrets.
- `backend/repository.go`, `repository_preview.go`: untrusted GitHub/repository inspection.
- `backend/deployer.go`: deployment lifecycle, environment synchronization, systemd, Caddy, health checks, rollback paths, and cleanup.
- `backend/compose.go`, `preflight.go`, `project_secret_rotation.go`, `state_secrets.go`, `secret_vault.go`: Compose analysis/readiness and project-secret handling.
- `backend/docker.go`: authenticated Docker inventory/action API and history.
- `backend/project_backups.go`, `postgres_ops.go`: backup operations.
- `backend/machine-agent-worker.py`: current remote worker; subprocesses, paths, Docker commands, and reports are security-sensitive.
- `agent/internal/`: experimental Go-agent heartbeat, jobs, deployment, Docker, health, and systemd packages.
- `frontend/src/App.tsx`: dashboard composition, auth/session flow, project creation, and top-level refresh.
- `frontend/src/components/`: focused pages and deployment controls.
- `frontend/tests/`: Node test-runner tests for pure frontend logic.
- `docs/`: architecture, operations, deployment, Docker, access, CI/CD, and troubleshooting documentation.
- `.github/workflows/ci.yml`: frontend checks, backend checks/vulnerability scan, and conditional Linux packaging.

## Universal engineering principles

MUST apply KISS, DRY, YAGNI, separation of concerns, high cohesion/low coupling, SRP, and pragmatic SOLID. Prefer small functions and existing modules over speculative abstractions, new frameworks, microservices, databases, or interfaces without a concrete consumer.

MUST use meaningful names, explicit errors, bounded work, predictable behavior, language-native formatting, and comments that explain intent or security trade-offs. MUST NOT add dead code, magic values without explanation, silent fallbacks, or duplicate sources of truth.

MUST preserve API and state compatibility unless an explicit migration and rollback strategy is included.

## Backend, API, and state rules

- Every authenticated route MUST use established claims helpers and enforce tenant/owner boundaries server-side. UI filtering is never authorization.
- Validate request size, method, fields, identifiers, paths, domains, branches, commits, environment keys, and action targets at trust boundaries.
- Use established `writeJSON` response conventions and non-sensitive errors. Never expose tokens, passwords, encrypted secret payloads, stack traces, or raw third-party responses.
- Use context-aware timeouts for external HTTP/process work. Bound logs, output, retries, queues, and polling.
- Never interpolate untrusted values into shell commands; use argument arrays and validation helpers.
- Protect shared state with the repository mutex conventions. Make state mutations atomic and roll back on persistence failure where practical.
- Secret values MUST be encrypted at rest when `NANOVERCEL_SECRET_KEY` is configured, never logged, and never returned to clients. Never invent or commit production keys.
- New deployment stages MUST report actionable status without revealing environment values.
- The JSON state file is single-host state. Use the existing atomic temporary-file/rename pattern and restrictive permissions. Test serialized-schema changes and legacy-state loading.

## Worker and agent rules

- `backend/machine-agent-worker.py` is the current production worker. Changes MUST include focused `backend/test_*.py` tests.
- Use bounded subprocess timeouts, argument-safe calls, validated project/service names, repository-relative paths, and restrictive permissions for temporary secret files.
- Temporary runtime secret files MUST be mode `0600`, excluded from logs, and removed in `finally` blocks.
- Do not assume Docker or Compose exists; report actionable errors. Do not allow repository Compose files unrestricted host access without operator review.
- Preserve the machine heartbeat/job claim/report contract. Do not silently change authentication fields, JSON names, polling, or action-expiration semantics.
- The Go `agent/` module is experimental; reconcile its behavior with the documented Python/control-plane contract before claiming migration completion.

## Frontend, accessibility, and visual design

- Use React declaratively with one-way data flow, Rules of Hooks, stable keys, focused props, and pure render logic. Effects are for external synchronization, not derived state or unconditional form churn.
- Normalize nullable API arrays and optional payloads before `.length`, `.map`, `.filter`, or `.find`. Loading, empty, error, success, disabled, and permission-restricted states MUST render safely.
- Keep API calls and business transformations separate from presentational components when complexity warrants a hook/helper. Avoid global state for local form concerns.
- Preserve Ant Design, existing CSS tokens, responsive layouts, and established motion. Do not introduce a UI framework for isolated work.
- Target WCAG 2.2 AA where applicable: semantic labels, keyboard access, visible focus, sufficient contrast, non-color status cues, responsive behavior, and reduced-motion support.
- Destructive operations require confirmation and actionable feedback. Never show secret values in UI, logs, errors, or browser storage.
- Preserve balance, contrast, hierarchy, emphasis, alignment, proximity, repetition/rhythm, whitespace, proportion, movement, unity, and restrained variety. Avoid decorative redesign unless requested.

## Security, privacy, and operations

- Preserve session-cookie HMAC validation, machine-token authentication, tenant ownership, rate limits, security headers, protected Docker resources, and audit/history behavior.
- Treat GitHub data, repository manifests, Dockerfiles, Compose files, webhooks, logs, and machine reports as untrusted.
- Use least privilege for files, Docker, systemd, Caddy, admin routes, and host mounts.
- Keep secrets out of logs, responses, fixtures, generated artifacts, `.env` files, commits, screenshots, and PR descriptions. Update `.env.example` with blank placeholders only.
- Compose review MUST cover privileged mode, host networking, Docker socket mounts, bind mounts, build contexts, public ports, persistent volumes, dependency cycles, and migration ordering.
- Keep resource-aware behavior for small machines. Avoid unbounded build concurrency, memory-heavy defaults, and unbounded logs.
- Document timeout, health, failure, recovery, rollback, retention, and restore behavior for deployment changes. Do not claim zero downtime without evidence.

## Verified commands and quality gates

Run commands from the correct directory and report the actual command and result.

```bash
cd backend && go test ./...
cd backend && go vet ./...
cd backend && go build -trimpath -o ../nanovercel-linux .
cd frontend && npm ci
cd frontend && npm run lint
cd frontend && npm test
cd frontend && npm run build
cd backend/gemini && npm ci && npm test
cd backend && python -m unittest discover -p 'test_worker_*.py'
docker compose -f compose.yaml config --quiet
```

CI requires frontend lint/test/build/audit, backend test/vet/build/vulnerability scan, and conditional Linux packaging. Never claim a check passed unless it exited successfully. Existing lint warnings must not be silently suppressed.

## Git and documentation workflow

- MUST inspect status, branch, and relevant diff before editing.
- MUST NOT edit directly on `main`; create `feat/`, `fix/`, `chore/`, or `docs/` branches.
- Preserve unrelated user changes. Do not reset, discard, clean, or delete broad paths without explicit authorization.
- Keep branches focused. Commit only after verification with an imperative message. Push and open a PR into `main`; do not force-push or bypass checks.
- After merge, return to synchronized `main` while preserving unrelated user files and reporting remaining worktree changes.
- Update relevant docs and `.env.example`; never commit `.env`, credentials, generated binaries, logs, or machine state.

## Mandatory agent workflow

1. Read this file and applicable directory instructions.
2. Inspect status, architecture, requirements, and affected modules.
3. Separate verified behavior from proposed or missing behavior.
4. Define acceptance criteria and security, compatibility, resource, and UX risks.
5. Implement the smallest correct change in the correct module.
6. Add regression tests for normal, edge, failure, and authorization paths.
7. Run narrow checks, then relevant project/CI checks.
8. Review `git diff --check`, final diff, status, and generated artifacts.
9. Update documentation/configuration examples when needed.
10. Report files, branch/commit/PR, commands/results, limitations, and risks.

Obtain explicit approval before destructive actions, production/cloud/database changes, credential rotation, irreversible migrations, or merging when required checks/review are absent.

## Prohibited practices

Agents MUST NOT commit secrets, credentials, private keys, `.env` files, logs, generated binaries, or machine state; weaken authentication, authorization, TLS, validation, redaction, rate limits, or security headers; execute arbitrary repository commands or privileged containers without review; claim deployment/tests/CI/review/merge/backup/rollback success without evidence; add speculative infrastructure; or rewrite history/force-push/discard user changes without approval.

## Definition of done

A change is done only when acceptance criteria and existing contracts are satisfied; authorization, validation, secret handling, resource bounds, failure behavior, accessibility, and UX are reviewed; focused tests and relevant project/CI checks pass; docs/config examples are synchronized; `git diff --check` is clean; no secrets/generated artifacts are staged; and the final handoff names branch, commit/PR, tests, limitations, and risks.

## Verified findings, gaps, and enforcement recommendations

From `docs/CURRENT_ARCHITECTURE.md`, `docs/GAP_ANALYSIS.md`, and `docs/docker-audit.md`:

- The Go agent is not yet a complete Python-worker replacement: heartbeat/job protocol and typed dispatch remain gaps.
- Full Linux remote-agent, HTTPS/Caddy, rollback, backup/restore, and public Compose routing require target-host validation.
- JSON state is single-replica and host-admin editable, not a compliance archive.
- Compose/Docker actions can expose host capabilities; operator review is mandatory.
- Packaging is conditional in CI and does not prove production deployment.
- Existing docs explicitly identify live remote builds, HTTPS routing, automated volume backups, and zero-downtime switching as limited or outside the current implementation.

Recommended enforcement:

- Protect `main` with required CI and review.
- Run Go, Python worker, Node, lint, build, vulnerability, secret scanning, and Compose validation in CI.
- Add disposable-Docker integration tests for Compose validation, migration ordering, health failure, secret cleanup, routing, and rollback.
- Add state migration tests for encrypted and legacy project secrets.

Resolve conflicts in this order: security/privacy; correctness/data integrity; explicit product requirements; reliability/backward compatibility; maintainability/simplicity; accessibility/usability; measured performance; visual refinement. Document conflicts and obtain approval for exceptions. Never silently waive mandatory rules.
