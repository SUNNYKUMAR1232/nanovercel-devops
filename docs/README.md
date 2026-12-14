[NanoVercel](../README.md) / Documentation

# NanoVercel documentation

[Find source code and tests by feature](CODE_MAP.md)

Start with the dashboard on your computer or install the control plane on a dedicated server. The control plane is the NanoVercel instance that stores project settings and coordinates your machines.

### Get started

1. [Open the dashboard locally](quickstart.md) or [install on Ubuntu](server.md).
2. [Connect GitHub](access.md#dashboard-sign-in) for a private repository, or use a public repository URL.
3. [Deploy a static site](deploy.md#deploy-a-vite-site) and verify the published page.

For the recommended production path, follow the [default installation guide](default-installation.md). It covers the control plane, machine enrollment and GHCR image deployments.

For the complete operator and developer reference, see the [NanoVercel user and technical guide](guide.md).

### Run your projects

| Guide | What you can do |
| --- | --- |
| [Deployments](deploy.md) | Choose a runtime, split a monorepo, connect a domain and roll back code |
| [Machines](operations.md#machine-resources) | Register a host, inspect services and configure remote terminals |
| [Assistant](assistant.md) | Run a health check in chat or connect Gemini |
| [Analytics](operations.md#live-web-analytics) | Track visits, interpret sessions and record events |

### Administer NanoVercel

- [CI/CD and staging](ci-cd.md) explains automated checks, release artifacts and promotion to production.

- [Accounts and access](access.md) covers registration, OAuth, secrets and the shared demo.
- [Server configuration](server.md#configuration) lists the settings to check before sharing a dashboard.
- [Troubleshooting](troubleshooting.md) groups common problems by symptom.
- [Development](development.md) covers the build, local ports and tests.
