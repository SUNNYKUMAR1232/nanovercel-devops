[NanoVercel](../README.md) / [Documentation](README.md)

# Default NanoVercel installation

This guide installs the NanoVercel control plane with Docker Compose, enrolls an Ubuntu deployment machine, and deploys applications from prebuilt images published to GitHub Container Registry (GHCR).

## Requirements

- Ubuntu 22.04 or newer for the control plane and deployment machine.
- A public DNS name for the dashboard, with TCP ports 80 and 443 available.
- A GitHub repository with Actions and Packages access.
- At least 2 GB RAM for machines that build Dockerfiles. Small machines should pull prebuilt images.

Do not expose the control plane without HTTPS. Builds and terminal operations can have host-level privileges.

## Install the control plane

SSH into the control-plane host, install Docker Engine and Compose v2, then clone NanoVercel.

```bash
git clone https://github.com/SUNNYKUMAR1232/nanovercel-devops.git
cd nanovercel-devops
python3 -c 'import secrets; open(".env","x").writelines(k+"="+secrets.token_hex(32)+"\n" for k in ["NANOVERCEL_PASSWORD","NANOVERCEL_SECRET","NV_LOCAL_AGENT_TOKEN"])'
chmod 600 .env
```

Set the dashboard name in `.env` and point its DNS A record to this host.

```dotenv
NV_DOMAIN=panel.example.com
NV_PORT=9090
```

Start the dashboard and HTTPS proxy.

```bash
docker compose --profile https --profile local-agent up -d --build --wait
```

Open `https://panel.example.com` and sign in as `admin` with `NANOVERCEL_PASSWORD`. Change that password after the first login.

## Enroll a deployment machine

Use a dedicated Ubuntu host for project workloads. Install Docker when using container projects. NanoVercel can install Docker when the machine installer is run with `--install-docker`.

In the dashboard, open **Resources**, select **Add machine**, and copy the generated installer command. Run it on the target host as root. Treat the command as a password because it contains a machine token.

The agent manages its systemd service, Caddy routes, native project services and Docker containers. Keep ports 80 and 443 available to its Caddy instance. Do not run a second reverse proxy on those ports. Wait until the machine is **Online** before creating a project.

## Publish an application image with GitHub Actions

Run tests and publish a production image only from `main`. The publish job needs `contents: read` and `packages: write`.

```yaml
permissions:
  contents: read

jobs:
  publish:
    if: github.event_name == 'push' && github.ref == 'refs/heads/main'
    runs-on: ubuntu-latest
    permissions:
      contents: read
      packages: write
    steps:
      - uses: actions/checkout@v4
      - uses: docker/login-action@v3
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - uses: docker/build-push-action@v6
        with:
          context: .
          target: runtime
          push: true
          tags: |
            ghcr.io/sunnykumar1232/stagepass:latest
            ghcr.io/sunnykumar1232/stagepass:${{ github.sha }}
```

In repository settings, choose **Read repository contents and packages permissions** as the default workflow permission. If GHCR returns `denied`, open the package settings and grant the repository access under **Manage Actions access**.

Publish both `latest` and the full commit SHA so a release can be rolled back without rebuilding.

## Configure a GHCR image project

Open **Projects → New project**, select the repository, branch and online machine, then choose these values.

| Field | Value |
| --- | --- |
| Run application | Docker container |
| Container source | Pull a registry image |
| Registry image | `ghcr.io/sunnykumar1232/stagepass:latest` |
| Dockerfile folder | Leave empty |
| Container port | `3000` or the image's internal port |
| Health check path | `/health/ready` |

The repository URL remains required so NanoVercel can associate commits and history with the project. The worker pulls the image instead of compiling a Dockerfile.

For a pinned release, use a full commit tag.

```text
ghcr.io/sunnykumar1232/stagepass:277f9bc5a487a3409ca118804f5868d9469fb3e6
```

## Environment variables

Add production values in project settings. A typical Node and Prisma service needs:

```dotenv
NODE_ENV=production
HOST=0.0.0.0
PORT=3000
NV_CONTAINER_PORT=3000
SERVE_WEB=1
DATABASE_URL=postgresql://user:password@db.example.com:5432/stagepass
JWT_SECRET=use-a-random-value-at-least-32-characters-long
APP_ORIGIN=https://stagepass.example.com
```

`APP_ORIGIN` must be the exact HTTPS origin used by the browser. `HOST` must listen on `0.0.0.0`. `NV_CONTAINER_PORT` is the internal container port and can differ from the public project port. Keep database passwords and JWT secrets in NanoVercel settings, not in an image.

## Private GHCR images

Public images need no machine credential. For a private image, create a read-only GitHub token with `read:packages` and log in on the deployment machine.

```bash
echo "$GHCR_READ_TOKEN" | docker login ghcr.io -u SUNNYKUMAR1232 --password-stdin
```

Use a dedicated read-only token. Never place it in a repository file, image layer or deployment log.

## Database migrations

Publishing an image does not migrate a production database. Run the migration stage or an approved migration job before starting an image that expects a changed schema.

For Prisma projects, the production command is usually:

```bash
npx prisma migrate deploy
```

Run it against the production `DATABASE_URL`, back up the database first, and keep application and migration image versions aligned.

## Deploy and verify

Push to `main` and wait for tests, security scanning and image publishing to pass. Then click **Deploy** in NanoVercel. Enable automatic deployment after the first successful manual deployment.

Check deployment history in this order:

1. The machine is online.
2. The image pull completes.
3. The container starts with the expected environment.
4. The health path returns 2xx or 3xx without login.
5. Caddy publishes the project route.

Verify the public URL, login flow, database connection and API routes. Use relative `/api/` URLs when frontend and API share an origin.

## Roll back

Change the NanoVercel image from `latest` to a known-good commit tag and deploy again.

```text
ghcr.io/sunnykumar1232/stagepass:<known-good-commit-sha>
```

An application rollback does not restore database contents or environment values.

## Routine operations

```bash
docker compose ps
docker compose logs --tail=100 nanovercel
docker compose pull
docker compose --profile https --profile local-agent up -d --build --wait
```

Back up `.env` and the NanoVercel state volume before upgrades. Preserve `NANOVERCEL_SECRET`. Do not use `docker compose down -v` unless deleting stored control-plane state is intentional.

On a deployment host, inspect services without changing state.

```bash
systemctl is-active nanovercel-machine-agent caddy
caddy validate --config /etc/caddy/Caddyfile
docker ps
df -h /
```

## Troubleshooting

### GHCR says denied

Confirm the package is public or log in with a token that has `read:packages`. Confirm the image name is lower-case and includes `ghcr.io`. For Actions publishing, grant repository access under package **Manage Actions access**.

### The deployment stays at image pull

Check network access to `ghcr.io`, Docker status and disk space. A pull can take several minutes on a small host, but it should complete as a named pull step in History.

### The container exits immediately

Check logs and confirm `HOST`, `PORT`, `DATABASE_URL`, `APP_ORIGIN` and `JWT_SECRET`. Confirm the image `CMD` starts the production server.

### Health check fails

Use the internal container port and a public health path. Confirm the process listens on `0.0.0.0` and the endpoint does not require authentication.

### A Docker build runs on the server

The project is configured as **Build from Dockerfile**. Change it to **Pull a registry image** and enter the GHCR image. The repository remains attached for commit history and webhooks.

### Caddy validation fails after deletion

Check for duplicate site blocks or stale imports in `/etc/caddy/Caddyfile` and `/etc/caddy/nanovercel.caddy`. The managed import should contain no site block when a machine has no project routes.

## Security checklist

- Use HTTPS for the dashboard.
- Disable public registration unless it is deliberate.
- Keep `.env`, GitHub tokens and machine tokens private.
- Grant GHCR only the package permissions required by each job.
- Enroll only dedicated machines.
- Use immutable image tags for production releases.
- Back up the database before migrations.
- Review terminal and Docker operations as host-level actions.
