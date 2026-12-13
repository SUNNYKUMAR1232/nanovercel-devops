# Docker installation and operations

NanoVercel runs the dashboard and API together. The existing JSON state and deployment logs live in the Compose volume mounted at /var/lib/nanovercel. Use one server replica per volume. PostgreSQL is not required by the current control plane.

[Implementation audit and verification results](docker-audit.md)

## Start a new installation

From the repository root, create .env once. This command refuses to overwrite an existing configuration.

```sh
python3 -c 'import secrets; open(".env","x").writelines(k+"="+secrets.token_hex(32)+"\n" for k in ["NANOVERCEL_PASSWORD","NANOVERCEL_SECRET","NV_LOCAL_AGENT_TOKEN"])'
chmod 600 .env
docker compose up -d --build --wait
```

Open http://127.0.0.1:9090 and sign in as admin with NANOVERCEL_PASSWORD. Override NV_PORT for another loopback port. Keep .env private and preserve NANOVERCEL_SECRET across upgrades.

## Local Docker management

The optional local agent has host-equivalent Docker access. Enable this only on a trusted machine. The API receives no Docker socket. Set a separate random NV_LOCAL_AGENT_TOKEN of at least 32 characters before enabling it.

```sh
docker compose --profile local-agent up -d --build --wait
```

In Resources, expand Docker containers beneath the control plane. Click the machine name for host resources and system services. This sidecar only manages Docker. Project builds, host metrics and routing require a full Linux deployment agent.

## Remote Linux machines

Use a reachable HTTPS dashboard domain for enrollment. Set NV_DOMAIN in .env, point its DNS at the server and make ports 80 and 443 available to Caddy. Omit the https profile if another reverse proxy already provides TLS. Keep the original Host and X-Forwarded-Proto headers.

```sh
docker compose --profile https --profile local-agent up -d --build --wait
```

On each dedicated machine, install Docker Engine and check that the root service can run docker ps. Use Resources → Add machine from the HTTPS dashboard and run that machine's installer on its host. Re-run the installer for existing agents to get the new worker. The installer manages host Caddy and systemd. Avoid conflicting listeners on 80 and 443. Protect the generated command like a password.

Workspace owners can manage their machines. The default workspace owner can also manage other tenants' machines. All containers on each enrolled engine are visible to these owners. Only enroll machines dedicated to the workspace. Set the container label nanovercel.protected=true to block all dashboard actions including log reads. Compose applies it to NanoVercel services.

The Linux installer accepts an optional `--install-docker` flag alongside its other arguments. It installs docker.io using apt when Docker is missing and enables the daemon. Existing Docker installations are left in place. Install the Compose v2 plugin separately to manage stacks.

## Manage Docker resources

The Images tab pulls named references and removes images without force. The Volumes and Networks tabs create resources with the label `nanovercel.managed=true`. Removal requires this label and Docker must consider the resource unused. Volume removal destroys the data. Back it up independently first.

For a Compose stack on a full Linux agent, put an operator-reviewed configuration at `/etc/nanovercel/stacks/<name>/compose.yaml`. Use lowercase letters, digits, hyphens and underscores, starting with a letter or digit. The file and directories from /etc/nanovercel down must be root-owned without group or other write permission. Keep every referenced file under trusted administration. Compose can access the host, so review bind mounts, build contexts and privileges before approval. The local management sidecar does not mount this directory.

The Compose tab deploys or updates the approved definition with project name `nv-stack-<name>` and supports stop and restart. It does not import existing unrelated projects. Use the container list to inspect individual services and recent CPU, RAM and network readings.

## Deploy a project

Choose a connected Linux machine under Machine / VM in the new project form or project settings. Under Run application choose one of the two options.

- **Directly on VM** uses the native runtime. The agent installs a systemd service for the project.
- **Docker container** lets you build from committed files in a Dockerfile folder or pull a registry image. Enter the image reference in Registry image. The form still requires a repository URL. Use images the worker can pull without credentials.

Listen on 0.0.0.0 and the supplied PORT, or set NV_CONTAINER_PORT to the image's internal port. Only the loopback host port is published. Configure an explicit health path. Docker deployments accept single-line environment values. Only deploy trusted repositories and images.

The worker builds or pulls first, creates the candidate, stops the previous container and starts the replacement on the same port. A failed health check or proxy update triggers an attempt to remove the candidate and restart the previous container. This involves downtime. When changing deployment mode on the same VM, update the agent first. The worker stops the previous service or project container before starting the replacement. Recovery is best effort. It restarts the old runtime but does not restore changed files or database contents.

## Audit and recovery

The Docker tab polls every four seconds. Agents report approximately every ten seconds while Docker is available. Each machine accepts one pending operation. Queued or running requests expire after two minutes without automatic replay. Running image pulls and Compose deployments have a 17-minute window. Check actual state before retrying an expired operation. Removal uses docker rm without force or volume deletion.

The dashboard retains the latest 100 requests per machine with actor, action, target ID, timestamps and latest status. This is mutable operational history. Log output is limited to 100 lines and 8,000 characters, available for up to five minutes and excluded from persisted history. Treat log content as sensitive.

For upgrades, back up .env and the state volume while the API is stopped, then rerun the same Compose command with --build. Keep the project name and volumes unchanged. Never use down -v unless intentionally deleting stored state. Restore the volume and matching .env together. Existing native installations need a deliberate migration of their state directory and file ownership to UID 10001.
