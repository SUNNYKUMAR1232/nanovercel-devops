[NanoVercel](../README.md) / [Documentation](README.md)

# Machines and analytics

## Machine resources

Resources lists the machines available to your workspace. Only the primary administrator sees NanoVercel Control Plane as a local machine. Use Add machine to register a Linux host. Open NanoVercel on a stable HTTPS domain reachable from the target host. The installer download and agent connection use the dashboard hostname and port you opened. Open the machine details and choose Agent setup to copy its private installation command. Run the command on the target Linux host with systemd. A machine stays pending until its first heartbeat and goes offline after two minutes without a heartbeat.

The page polls every ten seconds. CPU percentage requires two samples. Older agents can report one-minute load instead of CPU percentage. Reinstall the current agent to report CPU usage and uptime. Windows control plane disk usage refers to the drive containing the working directory.

Select a machine to open Services. Administrators can inspect the control plane's Windows services or systemd units. Other machines report systemd services through the Linux agent heartbeat. Reinstall older agents to enable this feature. The list refreshes every 15 seconds, and older reports are marked stale. The Resources tab retains CPU, memory, disk and agent setup details.

### Machine terminals

Terminal uses the Machines list. The control plane is available to the administrator and uses PowerShell on Windows or Bash on Linux. Commands run separately. Use a standalone `cd` to change directory.

For remote Linux machines, configure an OpenSSH host alias under the control plane service account with a least-privilege login, key authentication and a verified known-host entry. Set `NANOVERCEL_TERMINAL_SSH` to a JSON object such as `{"machine-id":"production"}` and restart NanoVercel. Each mapping grants the machine workspace owner and server administrator command access as that SSH user. The agent must be online. The UI shows the machine ID when configuration is missing.

## Live web analytics

Open Web Analytics and select a project, or choose More > Web Analytics from its Projects row. Only the primary administrator can record and view dashboard visits under NanoVercel Control Plane. For other projects, expand Set up tracking and copy the script tag shown in the report into the site's HTML and redeploy. The site's dedicated NanoVercel domain must serve `/_deploy/analytics.js` and forward `/_deploy/api/analytics/event` to this server through Caddy. Shared path-only deployments are unsupported. To record a named event, call `window.nanoTrack?.('checkout')` after the script loads.

Reports refresh every ten seconds. The seven UTC calendar days include today. A visitor is a random browser identifier stored locally, scoped to the source. Browsers that block storage can count again after reload. A 30-minute gap starts a new session. Duration spans the first and last pageview, and a single-page session counts as a bounce. Custom events are counted separately. The collector stores paths without query strings or fragments, referrer hostnames, browser family, timestamps and hashed visitor IDs. Avoid sensitive data in paths or event names. The tracker skips browsers signaling Global Privacy Control.

Daily event files live in the state file's adjacent `.analytics` directory. Each source has a 4 MiB daily limit and expired files are pruned on the next write. No historical visits are imported. Client-side counts can be affected by blockers or automated traffic.
