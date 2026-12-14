[NanoVercel](../README.md) / [Documentation](README.md)

# CI/CD and staging

NanoVercel has two delivery paths. The [GitHub Actions workflow](../.github/workflows/ci.yml) tests and packages NanoVercel itself. Projects hosted on NanoVercel follow the branch configured for each project.

## Release NanoVercel

| Event | Checks | Delivery |
| --- | --- | --- |
| Pull request targeting `main` or `version/**` | Frontend and Go | Review results on the pull request |
| Push to another branch | Same checks | No archive |
| Push or manual run on `main` or `version/**` | Same checks | Build and smoke-test a Linux amd64 archive after all checks pass |

Newer runs supersede older runs for the same event and ref. The frontend job runs lint, tests, a production build and the existing dependency audit. The Go job runs tests, vet, compilation and the existing module check.

### Verify a release candidate

1. Open **GitHub → Actions → CI** and pick the run for the exact commit you want to test.
2. Confirm **Package Linux candidate** passed. It starts the packaged server on loopback and compares the returned HTML with the bundled dashboard.
3. Download the artifact named for the commit and run attempt. Extract the GitHub download into an empty directory. Artifacts expire after 14 days.
4. On Linux, run the following inside that directory.

```bash
sha256sum -c SHA256SUMS
mkdir candidate
tar -xzf nanovercel-linux-amd64.tar.gz -C candidate
cat candidate/REVISION
```

Compare the revision with the GitHub commit. The archive contains the Go binary and compact dashboard. It excludes runtime state, secrets, system services and the optional [Gemini service](assistant.md#connect-gemini).

### Promote a tested build

**Match the updater to the installation.** The Linux candidate is a binary and dashboard bundle, not a Git checkout. Do not configure the control-plane self-update webhook or the checkout-based production workflow for a bundle-only host. Promote the verified archive instead; project webhooks are independent. For a source installation, `NANOVERCEL_REPO_DIR` must point to the checkout containing `self-update.sh`, which needs the documented build toolchain and service permissions. A missing updater is reported as a failed update, not a successful release.

Use a separate staging host with its own state file, credentials and domains. Run the candidate binary alongside its bundled `frontend/dist` directory. If the service sets `NANOVERCEL_WEB_DIR`, point it at that directory. Verify sign-in, a sample deployment and the public health path.

Keep the previous working archive and a state backup. After review, deploy the same archive to production and repeat the checks. If the new version fails, restore the previous binary and dashboard together. Review state compatibility before restoring any data.

The CI workflow stops at artifact delivery. The separate [production SSH workflow](../.github/workflows/deploy-production.yml) runs only when the repository Actions variable `NANOVERCEL_DEPLOY_MODE` is set to `source`; leave it unset for bundles. Existing source installations that rely on automatic SSH updates must opt in and verify the checkout path before their next release. This non-secret setting does not grant SSH access; retain the existing protected deployment credentials.

## Manage CI/CD for a hosted project

For example, configure two [projects](deploy.md) from one application repository.

| Project | Branch | Domain | Data |
| --- | --- | --- | --- |
| Store staging | `staging` | `staging.example.com` | Test database and sandbox credentials |
| Store production | `main` | `store.example.com` | Production database and credentials |

1. Run the application's own tests on pull requests. Configure required status checks and review rules on its production branch in GitHub.
2. Enable **Automatic deployment** on staging. Merge a change into `staging`, then check its deployment log, revision and health endpoint.
3. Open a pull request into `main`. Review the tested change and any database migration before merging.
4. For manual production approval, keep **Automatic deployment** off and deploy the reviewed revision after confirming the branch head. For automatic production releases, enable it only when the branch rules enforce the checks you require.
5. Verify the live revision and health path. If necessary, [roll back code](deploy.md#updates-and-rollback) and correct the branch.

> [!IMPORTANT]
> NanoVercel's webhook and polling paths can react to a branch update before post-push CI finishes. They do not wait for GitHub checks. Branch protections, separate staging projects and manual approval must be configured by the operator. Hosted projects rebuild from source, so verify the deployed commit in each environment.

## Design references

[Vercel environments](https://vercel.com/docs/deployments/environments) illustrate how to separate preview and production settings. [Railway’s Wait for CI](https://docs.railway.com/deployments/github-autodeploys) explains why deployment timing matters. [GitHub workflow artifacts](https://docs.github.com/en/actions/how-tos/store-and-share-data-from-a-workflow) describe how builds are stored and downloaded.
