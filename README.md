<p align="center"><img src="frontend/public/favicon.svg" width="72" alt=""></p>

<h1 align="center">NanoVercel</h1>

<p align="center"><strong>Deploy GitHub projects to your own Linux servers.</strong></p>
<p align="center">Manage builds, domains, machine health and traffic from one self-hosted dashboard.</p>

[Find source code and tests by feature](docs/CODE_MAP.md)

### Compose application origin

When a selected Compose file uses `${APP_ORIGIN:?required}`,
New Project fills it from the final project domain at creation. A supplied value
takes precedence. Without a domain, enter the origin manually. If you later change
the domain, update the environment variable and redeploy.

### Project encryption key

On first startup NanoVercel creates a private 32-byte key beside the state file
(`/var/lib/nanovercel/state.json.vault-key` by default, on the Compose state volume).
Leave `NANOVERCEL_SECRET_KEY` blank for this behavior. Existing installations using
an explicit key must keep that same value (at least 32 characters).
This key is separate from the session signing secret.

Before upgrading, back up state and securely store the matching key separately.
Legacy project environment values are encrypted on startup. To restore or roll back,
use the matching state and key together. State snapshots alone omit the generated key.
If encrypted data cannot be opened, startup stops. Restore the original key before retrying.
<p align="center"><a href="docs/default-installation.md">Default installation</a> | <a href="docs/docker.md">Docker setup</a> | <a href="docs/quickstart.md">Quickstart</a> · <a href="docs/README.md">Documentation</a> · <a href="docs/deploy.md">First deployment</a> · <a href="docs/assistant.md">AI assistant</a></p>

## From repository to running service

Connect a GitHub repository, pick a branch and choose a machine. NanoVercel builds your project and configures Caddy to route requests. Static sites run directly from the build output. Applications with a server process use systemd on the Linux host.

| If you want to… | Start here |
| --- | --- |
| Try the dashboard on your laptop | [Build and sign in locally](docs/quickstart.md) |
| Run NanoVercel on an Ubuntu VPS | [Install the control plane](docs/server.md) |
| Test changes and prepare a release | [CI/CD and staging](docs/ci-cd.md) |
| Publish a Vite site or pair it with an API | [Deploy a project](docs/deploy.md) |
| Connect another server or inspect its services | [Manage machines](docs/operations.md#machine-resources) |
| Ask “check health” and choose a machine in chat | [Use the assistant](docs/assistant.md) |
| Measure visits and custom events | [Set up web analytics](docs/operations.md#live-web-analytics) |
| Configure GitHub, Google login or demo access | [Manage access](docs/access.md) |

Only the [primary administrator](docs/access.md#control-plane-access) can see and manage the control plane. New users can connect their own machines and deploy projects in their workspace.

## Try it locally

Use Git, Go 1.26+ and Node.js 24 with npm. From a Bash terminal on Linux or macOS, run the following commands. [Windows instructions](docs/quickstart.md#windows) are also available.

```bash
git clone https://github.com/SUNNYKUMAR1232/nanovercel-devops.git
cd nanovercel-devops
bash setup.sh
export NANOVERCEL_STATE="$HOME/.nanovercel/state.json"
mkdir -p "$HOME/.nanovercel"
export NANOVERCEL_PUBLIC_IP=127.0.0.1
read -rsp "Choose a local admin password: " NANOVERCEL_PASSWORD && echo
export NANOVERCEL_PASSWORD
./nanovercel
```

Open [localhost:9090](http://localhost:9090) and sign in as **admin** with the password you just chose. The local build lets you explore the dashboard. For real deployments, prepare a [Linux server](docs/server.md).

> [!IMPORTANT]
> Give dashboard access only to people you trust with the host. Builds and terminal commands can run with host privileges. Keep public registration disabled and use HTTPS for remote access.

## How it fits together

```mermaid
flowchart LR
    User[Operator] --> UI[React dashboard]
    UI --> Go[Go control plane]
    Go --> Git[GitHub]
    Go --> Host[Linux deployment host]
    Agent[Machine agent] -->|Heartbeat| Go
    Go -. Optional .-> Gemini[Local Gemini service]
    Visitors[Site visitors] --> Caddy[Caddy]
    Caddy --> Files[Static files]
    Caddy --> App[Application service]
```

The [Go server](backend/main.go) serves the [dashboard](frontend/src/App.tsx) and coordinates deployments. The [Gemini service](backend/gemini/README.md) is optional. Built-in machine health checks work without an AI provider.

[Developer setup](docs/development.md) · [Configuration](docs/server.md#configuration) · [Troubleshooting](docs/troubleshooting.md)
 
 
