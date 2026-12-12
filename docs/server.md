[NanoVercel](../README.md) / [Documentation](README.md)

# Install on a dedicated Ubuntu server

Use a fresh Ubuntu host with systemd, Git, sudo access and outbound internet access. The build requires Go 1.26+ and a compatible Node.js toolchain. Check the Go version available on your distribution before installing.

> [!WARNING]
> Review [install.sh](../install.sh) before running it. It runs as root, replaces the Caddy configuration, installs PostgreSQL and other packages, may create swap, clears root’s Go build directories and starts a public Cloudflare tunnel. The generated service runs with elevated privileges. Use a dedicated host and trusted repositories. Choose the [local quickstart](quickstart.md) for a private preview.

## Install from main

A standard clone checks out the default branch, `main`. To build the same commit you reviewed, give it the path to a fresh local clone. Use a regular user account with sudo privileges.

```bash
git clone https://github.com/SUNNYKUMAR1232/nanovercel-devops.git
cd nanovercel-devops
git log -1 --oneline
less install.sh
```

Once you have reviewed the changes to the host, run the installer from that checkout.

```bash
sudo env NANOVERCEL_REPO="$PWD" bash ./install.sh
```

The internal clone uses committed files only. The installer prints an administrator password and, if available, an HTTPS tunnel URL ending in `/_deploy/`. Store the password privately. Avoid sharing installer output or the systemd unit, which contains the password.

## Find the administrator password

On the control plane, open a private SSH terminal as the server administrator.
For a standard installation, run this command to display only the password
written by the installer. The default username is `admin`.

```bash
sudo sed -n 's/^Environment=NANOVERCEL_PASSWORD=//p' /etc/systemd/system/nanovercel.service
```

Keep the output private. Avoid screen sharing, screenshots and chat while it
is visible. A systemd override can replace the installer's password. If the
command shows nothing or the password no longer works, check the deployment's
password manager or have the server administrator reset it. This command does
not recover workspace user passwords or GitHub credentials.

## Verify the installation

```bash
systemctl is-active nanovercel caddy
curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:9090/
```

Expect both services to report `active` and a successful HTTP response. Use HTTPS for remote sign-in as **admin**. Set up a stable HTTPS origin before configuring OAuth or connecting remote agents. A temporary tunnel address can change.

## Configuration

Set these variables in the Go process environment. For the installer service, use a systemd override or protected environment file and restart the service after changes.

| Variable | Purpose |
| --- | --- |
| `NANOVERCEL_ADDR` | Listen address, normally `127.0.0.1:9090` behind the proxy |
| `NANOVERCEL_PUBLIC_IP` | Set your host address explicitly for manual builds. The compiled fallback is a fixed IP. |
| `NANOVERCEL_PUBLIC_URL` | Dashboard origin for GitHub OAuth, including the scheme |
| `NANOVERCEL_USERNAME` | Administrator name, initially `admin` |
| `NANOVERCEL_PASSWORD` | Administrator password. Required for password sign-in. |
| `NANOVERCEL_STATE` | State file, normally `/var/lib/nanovercel/state.json` |
| `NANOVERCEL_WEB_DIR` | Dashboard build directory. The installer uses `/var/lib/nanovercel/web`. |
| `NANOVERCEL_CADDYFILE` | Proxy configuration, normally `/etc/caddy/Caddyfile` |
| `NANOVERCEL_TERMINAL_SSH` | [Machine ID to SSH alias mapping](operations.md#machine-terminals) |

Before an upgrade, back up the state, its adjacent key files, service configuration and application databases. Keep sensitive backups access-controlled. Restore the frontend and Go binary as a matching pair.

**Next step** · [Deploy your first project](deploy.md).
