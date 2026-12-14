# One-click machine deployment backlog

Goal: after a machine and repository are connected and required external credentials are bound once, one Deploy click takes the selected commit to a verified HTTPS URL. Do not count an accepted queue request or an internal HTTP 200 as public success.

## Live evidence — 2026-12-14, Stagepass

| ID | Priority and status | Evidence and next step |
| --- | --- | --- |
| DEP-01 | P1 · Fixed in source; worker rollout pending | Permanent deletion previously left the Stagepass PostgreSQL volume behind. The project removal job now removes the exact stack's Compose-owned networks and volumes without force; external resources and host bind mounts stay untouched. Upgrade the machine worker before enabling the new dialog in production. A removal failure prevents finalization and can be retried. Already-orphaned volumes are not retroactively removed. |
| DEP-02 | P1 · Open | After the deletion request was accepted, Trash continued to show `TRASHED` without cleanup progress. Show queued, running, and failed cleanup states, refresh automatically, and offer retry only after a confirmed failure. Verify final removal from Trash after machine acknowledgement. |
| DEP-03 | P1 · Open | Compose deployment `277f9bc` finished ready and the public homepage returned 200. The dashboard showed `LOCAL ONLY · 200` during rollout. Verify public HTTPS separately and persist the last probe time, status, and failure reason. |
| DEP-04 | P2 · Needs classification | Stagepass `/health/live` and `/health/ready` returned public 404 during live testing. Confirm whether the app intentionally keeps these internal; if so, document the distinction and use a public smoke path. |
| DEP-05 | P1 · Blocked | Dockerfile and Native VM runs were not submitted: no isolated PostgreSQL endpoint was available. Existing volumes and networks do not by themselves provide a running database. Use a separate database and URL per test mode; do not reuse the retained production data. |
| DEP-06 | P2 · Unverified | Whether a Stagepass-owned Docker network remained after cleanup was not confirmed. Inspect ownership labels and attached endpoints before classifying any network as orphaned. |

## Implementation order and acceptance criteria

1. **Preflight before queueing.** Detect supported modes at the selected revision. Verify the target agent supports the selected mode, has the required runtime and available capacity, and can reach required dependencies from the actual runtime network. Pin the revision and show missing configuration by name without returning values. Do not guess production build or start commands when detection is ambiguous.
2. **Bind configuration once.** Separate generated secrets, non-secret defaults, and operator-supplied credentials. Generate supported values once and reuse them on redeploy; never regenerate a database password or JWT signing secret implicitly. Stagepass Compose needs `DB_PASSWORD`, `JWT_SECRET`, `METRICS_TOKEN`, and exact `APP_ORIGIN`; Stagepass Docker and Native need an isolated `DATABASE_URL`, `JWT_SECRET`, and exact `APP_ORIGIN`. Keep metrics and bootstrap credentials separate from the public smoke test.
3. **Run a durable deployment.** Show queued, fetch, build, migration, startup, internal health, routing, and public verification separately. Repeated clicks must not queue duplicate work. Bound retries and timeouts, serialize migrations per database, and report the failed step with a redacted recovery hint. Preserve the previous live target where supported; do not promise zero downtime or automatic schema rollback.
4. **Verify the outcome.** Probe the configured public HTTPS path from outside the machine. A failed certificate, DNS lookup, route, or status check must not appear as public success. For each supported mode, verify initial deployment, redeploy without re-entering secrets, a missing-config failure before build, and recovery after a failed health check. Use disposable test databases and distinct public URLs.

Update this file after each verified run: record date, commit, mode, observed result, and issue status. Mark a source fix separately from a verified live fix. Keep credentials and raw deployment logs out of this file.
