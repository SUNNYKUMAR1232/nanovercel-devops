[NanoVercel](../README.md) / [Documentation](README.md)

# Accounts and access

## Control plane access

Only the primary administrator can view the control-plane project, local machine, host telemetry, system activity, dashboard analytics and host journal. This requires the built-in admin identity with the owner role in the default workspace. Owning another workspace does not grant server administration.

New accounts start with their workspace projects and registered machines. Add a machine before deploying. Project analytics, deployment logs, repository connections and owner-scoped project backups remain available. Host monitoring, system cleanup, local database snapshots, security settings, automatic DNS credentials and AI provider settings require the primary administrator.

Keep registration closed while you configure the administrator account. Use a separate workspace for each team that needs its own projects.

## Dashboard sign-in

For the built-in administrator, see [Find the administrator password](server.md#find-the-administrator-password).

### Connect repositories to your primary workspace

1. Sign in to NanoVercel and check the workspace in the profile menu.
2. Open **Deploy project → Connect GitHub** or **Settings → GitHub**.
3. Authorize the GitHub account that owns the repositories. Return to the same browser tab.

The repository connection belongs to the current NanoVercel user in this workspace.
It can use a different GitHub account from the one used for dashboard sign-in.
Connecting a repository account does not grant administrator access, move
projects, or change who can sign in. Reconnecting replaces this user's
repository connection for the workspace, including for existing projects.

### Configure sign-in

Set the environment variables on the Go server and restart it. Existing tenant users can enter their email and password. Sign out from the dashboard toolbar. Sessions expire after seven days. Use HTTPS outside localhost.

For GitHub sign-in, create a dedicated GitHub OAuth app. Set the homepage to the dashboard origin and the callback to that origin followed by `/api/auth/github/callback`. For local development use `http://localhost:9090/api/auth/github/callback` and open the dashboard using the same hostname.

- Set `NANOVERCEL_PUBLIC_URL` to the dashboard origin, defaulting to `http://localhost:9090`.
- Set `GITHUB_CLIENT_ID` and `GITHUB_CLIENT_SECRET` on the server.
- Optionally set `NANOVERCEL_GITHUB_USER_ID` to a single trusted numeric GitHub ID for administrator sign-in. Without it the administrator can link repositories after password login, but GitHub login cannot grant administrator privileges.

GitHub sign-in uses state and PKCE and requests the [GitHub OAuth repo scope](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps). This permission includes write access to public and private repositories and webhooks. Deploy project loads authorized repositories and fills the clone URL and default branch. First-time GitHub users get a separate workspace only when registration is enabled. Existing password users should sign in first and connect from Settings > GitHub or Deploy project. Accounts are linked by numeric GitHub ID, never by matching email.

Settings > GitHub also accepts a personal access token when OAuth is unavailable. Connections are per user and workspace. The legacy server token is not shared with users. Credentials are encrypted in the state file with a generated key beside it, named after the state file with a `.github.key` suffix. Protect both files and back up the key separately. Only run trusted code and grant access to trusted users on this host. The built-in terminal and build processes share host privileges.

Control-plane Git operations use the project owner's connection for HTTPS github.com repository URLs. Remote machine agents need their own private-repository credentials. Automatic webhook creation is opt-in for new projects. Disconnect removes the saved token locally. It preserves the sign-in identifier for GitHub-only accounts. Existing webhooks remain. To revoke the OAuth grant, visit [Authorized OAuth Apps](https://github.com/settings/applications).

## Google Sign-Up and Sign-In

Public registration and Google workspace creation are disabled by default. Enable the Sign up form with `NANOVERCEL_ALLOW_REGISTRATION=true` on trusted networks only. New accounts receive workspace access immediately, including deployment tools. Google registration is separately controlled by `NANOVERCEL_ALLOW_GOOGLE=true`.

Create a Google OAuth 2.0 web client and add `https://<your-domain>/api/auth/google/callback` as an authorized redirect URI. Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` in the NanoVercel systemd service environment, then restart the service. Google sign-in creates a workspace for a new verified email and links to an existing account with the same verified email.

## Users and marketing preferences

Super-admins can open **Settings → Users** to search accounts by email, GitHub username or workspace. The directory excludes the built-in administrator and shared demo account. Sign-in counts start with this release and include registration. Earlier activity is not reconstructed.

Marketing email is optional and off by default. People with an account email can change their choice in **Settings → Email preferences**. GitHub-only accounts without an email address cannot subscribe. **Export subscribers** checks subscriptions again and downloads only matching email addresses. Export a fresh list before each campaign because existing CSV files do not reflect later opt-outs. NanoVercel does not send campaigns or verify ownership of password-registration email addresses.

## Admin Secret Manager

The global super-admin can manage file-backed GitHub/Groq/Cloudflare/DNS credentials and machine-agent tokens from **Secret Manager**. Project environment secrets are excluded and remain managed through project settings. Existing integration values are never returned and can be replaced or deleted, while machine tokens can be rotated and are shown only once. Secrets managed through host or systemd environment variables remain read-only and must be changed on the server. Rotating a machine token invalidates its previous token.

## Shared Demo Account

The global super-admin can create or rotate a shared demo login from **Admin Matrix**. Demo users share a 10-message chatbot quota per UTC day and can create up to two sample project records. The single demo machine is simulated; demo projects are never built or deployed, and demo sessions cannot access real machine controls, terminal, secrets, or admin APIs. Chat prompts go to the configured AI provider, so demo users should not enter confidential data. The generated password is shown only once.
