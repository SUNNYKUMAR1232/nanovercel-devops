[NanoVercel](../README.md) / [Documentation](README.md)

# Deploy a project

Start with a configured [Linux host](server.md) and a trusted GitHub repository. For a private repository, [connect GitHub](access.md#dashboard-sign-in) first. Check that the target machine has the tools needed by your build.

## Deploy a Vite site

This example assumes the repository contains a package lockfile and an npm build script that produces `dist/index.html`.

1. Open **Projects → Deploy project**. Select a repository or paste its HTTPS URL. Confirm the branch and target machine.
2. Choose the static frontend runtime and review the settings below. If a field is only available in project settings, save it there and redeploy.
3. Start the deployment. In the deployment history, check that dependency installation and the build both finished.
4. Open the site. Refresh a nested route and confirm the page and its JavaScript assets load. Caddy serves the files directly, so there is no Node.js start command.

| Field | Example |
| --- | --- |
| Runtime | `frontend-static` |
| Repository root directory | Leave blank for the repository root |
| Build command | `npm ci && npm run build` |
| Static publish directory | `dist` |
| Health check path | `/` |

## Choose a server runtime

Native VM uses the selected runtime, repository folder and build commands. Docker keeps the selected Dockerfile folder or registry image. Compose runs a reviewed repository file on a full Linux worker. Update the worker from Resources → Agent setup before deploying Compose. A worker without the `composeJobs` claim capability receives no Compose job. Update it and retry the failed deployment. Existing Compose workers also need this upgrade.

Review the selected file, services, migration order, privileges, host mounts and port bindings before saving. Use a fixed loopback host port from 1024 to 65535 for the public HTTP service. The worker validates the configuration (60 seconds), runs each migration (15 minutes each), starts the stack with `up --wait` (15 minutes), then checks running services and the public HTTP endpoint before reporting ready. A failed check can leave services running. Inspect containers and migration state before retrying. Reverting code does not restore data or remove volumes. Stop the previous workload before switching into or out of Compose on the same host.

| Runtime | Check before deploying |
| --- | --- |
| `node` | The default commands expect npm build and start scripts. Match the app’s listening port to the configured port. |
| `python` | The preset installs `requirements.txt` and starts Uvicorn with `main:app`. Override the start command for another module. |
| `go` | The preset builds the current package into an executable named `app`. |
| `nextjs-standalone` | Enable standalone output. Review the default build command before use. It includes Prisma generation and **db push**, which can change a database schema. Supply a custom build command if needed. |

For a service, choose a health path that responds successfully without a login. Verify it on the deployed domain after the service starts.

## Connect a frontend and API from one repository

Create two projects pointing at the same branch. Each project builds in its own root directory.

| Project | Repository root directory | Runtime | Additional setting |
| --- | --- | --- | --- |
| API | `apps/api` | `node` | Health check path `/api/health` if implemented |
| Website | `apps/web` | `frontend-static` | Static publish directory `dist` |

Deploy the API first. On the same host, enter its project ID in the website’s **API backend project ID** field. Save and redeploy. Request `/api/health` on the website domain. Expect the API response rather than the SPA’s HTML. Use relative `/api/` URLs in the frontend.

## Environment variables and domains

In project settings, add the variables required at build time or startup. Leave a saved secret value blank to keep it. Remove the row to delete it. Values embedded in a browser bundle are public, even when the settings screen masks them.

Point the domain’s DNS record at the serving host, assign the hostname to the project in **Domains** and verify HTTPS. Check both the site and API routes after a domain change.

## Updates and rollback

Enable **Automatic deployment** when the chosen branch is ready for continuous delivery. Branch polling and GitHub push webhooks can trigger updates. Automatic webhook creation is a separate opt-in setting.

If a release fails, inspect the build log and runtime logs first. For a code regression, select a known working commit in deployment history and use rollback. Verify the health path and fix the branch before the next automatic deployment. A code rollback does not restore database contents or previous environment values.

## First Compose deployment

Review the selected Compose file in the project creation preview. NanoVercel generates missing required PASSWORD, SECRET, *_PASSWORD, *_SECRET and METRICS_TOKEN values once, using 32 random bytes per value. The preview lists names only. Required APP_ORIGIN uses the assigned project URL when omitted. Explicit values take precedence. Compose defaults such as CADDY_IMAGE and EDGE_PROXY_IP stay in the manifest. Supply required infrastructure settings and external credentials yourself.

Redeployments reuse saved values. For existing databases, recover the original credentials before retrying. Creating a new project cannot recover a database password. Inspect validation, migration, startup and verification logs before retrying a partial deployment. A failed report does not roll back containers or migrations.

## Live deployment logs

Open an active deployment to follow Git, build and Compose output. Update the full Linux worker through Resources ? Agent setup between deployments to enable Git progress and timed batching. Older workers retain their previous reporting cadence. The worker sends complete lines in batches after about half a second or 8 KiB of encoded output. A slow network or buffered application can delay updates. Oversized lines are omitted. Avoid printing secrets in commands or application output.

The dashboard replays up to 4,096 recent lines within 256 KiB. If streaming is interrupted, it requests saved snapshots every five seconds. After three consecutive snapshot failures, reopen the log to reconnect. A failed agent upload can leave a gap in both views. Check the agent journal locally when diagnosing connectivity.

Git commands have a ten-minute limit and native build commands a one-hour limit. Docker uses the existing per-command timeouts. A timeout stops the local command group and fails the job. Containers and completed migrations may remain. Inspect the target before retrying. Reverting the worker restores the previous reporting behavior without a state migration.

### Remote health and verification

A MACHINE response is a check against the assigned machine. It cannot confirm public DNS or end-user connectivity. LOCAL ONLY means the agent reported a successful local response but the configured domain probe returned no HTTP result or could not run. Check DNS, HTTPS reachability and Caddy separately.

Compose verification checks running services, the local port and Caddy synchronization for the selected public service. For a configured domain the worker also checks the local Caddy certificate using the assigned hostname. A pending or invalid certificate produces a warning because issuance is asynchronous. Ready means the services started and does not guarantee public HTTPS. A successful check can precede the final job report. The updated worker retries transient failures of route configuration reads and final reports twice after one and two seconds. It does not rerun migrations as part of a report retry. If delivery still fails, inspect the agent journal and the running services before retrying. Existing lease recovery can requeue an unreported deployment.

### Repair routing after a failed Compose deployment

In Projects, compare the selected machine with **Routing via**. If the latest deployment failed and restored the previous machine, a workspace owner can select **Repair routing** and confirm the domain, machines and port. Confirm that the selected machine serves the intended app and data. An HTTP check cannot verify the revision or database contents.

The existing agent checks the selected port on its normal heartbeat. Wait for a fresh 2xx or 3xx response after the failure. A disconnected target, stale check or active job prevents switching. The server rechecks the confirmed details and saves the new active machine and a log entry together. A failed save leaves routing unchanged. The deployment remains failed in history.

The two agents refresh their routes independently. DNS automation runs when configured. Allow time for propagation and certificate issuance, then check the public URL. No containers are restarted or data copied. A temporary interruption is possible. To return to the previous machine after a saved switch, select it and use the normal reviewed deployment workflow. Check migrations and data placement first.
Saving only project environment variables does not trigger a deployment. Use Deploy when ready to apply them; an independently triggered deployment also uses the saved values.
