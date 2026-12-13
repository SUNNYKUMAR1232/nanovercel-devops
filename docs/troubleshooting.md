[NanoVercel](../README.md) / [Documentation](README.md)

# Troubleshooting

| Symptom | First check | Next step |
| --- | --- | --- |
| Server exits with “frontend index missing” | Confirm that `frontend/dist/index.html` exists. | Rebuild the dashboard and set [the web directory](development.md#run-with-hot-reload) for temporary binaries. |
| Dashboard opens but local sign-in fails | Check the administrator name and password in the running process. | Restart from the shell where you set the variables. Direct builds have no fallback password. |
| API calls fail in Vite | The development proxy targets port 8080. | [Start Go on the matching port](development.md#run-with-hot-reload). |
| Installed dashboard returns 502 | Check `systemctl is-active nanovercel caddy`. | Inspect `journalctl -u nanovercel -n 50 --no-pager` locally. Remove secrets before sharing logs. |
| Static deployment succeeds but the page is empty | Check the build output for `index.html`. | Set the publish directory relative to the project root and verify asset URLs. |
| API request returns website HTML | Check the frontend’s API backend project ID. | Verify the backend route directly and [review the project link](deploy.md#connect-a-frontend-and-api-from-one-repository). |
| Machine is pending or offline | Check the agent’s outbound HTTPS connection. | [Verify the heartbeat](operations.md#machine-resources) and the control plane’s public domain. |
| Machine is visible but health checks are disabled | Check the machine status and SSH configuration. | [Configure the terminal mapping](operations.md#machine-terminals) and restart the Go service. |
| Gemini is unavailable | Check the local service on port 8796 and the shared token configuration. | [Review the Gemini setup](../backend/gemini/README.md). For HTTP 429, [check request limits](assistant.md#understand-request-limits). |
| Analytics stays empty | Check the tracking script on the deployed site. | Verify the [dedicated domain and event route](operations.md#live-web-analytics). |

When reporting an issue, include the commit, operating system, affected page, expected result and a short redacted log excerpt. Keep passwords, tokens, session cookies and private installation commands out of reports.

### Project purge appears stuck

Check the assigned machine heartbeat and reopen the purge log after the worker claims the job. Queued jobs can use snapshot polling. A successful purge removes its own history, so a missing record alone cannot confirm completion. Refresh Projects and Trash and check the machine inventory.

The control plane can use the installed Compose-capable worker?s Docker polling loop to stop and remove containers before releasing the file and proxy cleanup job. No GitHub credentials are needed for these actions. The worker checks both NanoVercel and Compose project labels, allows 90 seconds for container removal, and skips missing systemd units. It retains volumes and networks. If cleanup fails, check Docker, systemd and Caddy on the assigned machine before retrying from Trash. A retry can resume after partial removal. Deleted files have no automatic rollback and require a separate backup to restore.


### Containers remain after deleting a Compose project

Moving a project to Trash is reversible. Permanent deletion starts cleanup. On a registered remote machine, the control plane waits for Docker inventory, sends one stop or remove command at a time, and checks the exact Compose project label again before releasing the remaining cleanup job. Protected containers block the entire stack. A missing inventory does not prove deletion.

If the project record is already gone, open the machine's Docker panel as workspace owner. Compare the full stack ID with the deleted project before confirming **Remove orphan stack**. Only stacks matching NanoVercel's generated project ID format without any project record are eligible. This removes writable container layers. Volumes, networks and images remain. Recover lost writable data from a separate backup.

Check Docker audit history for progress. A command can be attempted three consecutive times. Cleanup stops after 256 commands or 15 minutes, and actions without progress expire after two minutes. Check the worker heartbeat and Docker availability before retrying. Retry a failed project purge from Trash. Retry a remaining orphan from Docker. Avoid downgrading the control plane while cleanup is pending because older versions do not understand the parent action.

### Finding a deployment

Open **History**. Running and queued jobs stay in **Deployment activity** while you search finished runs by project, machine, trigger, commit or summary. The progress segments show the reported stage. They do not predict the time remaining. Choose **Logs** to inspect output or the ellipsis beside it for available service, retry, rollback and record actions. A dash in Duration means the timestamps are missing or inconsistent.
