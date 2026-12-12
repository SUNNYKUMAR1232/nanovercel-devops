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
