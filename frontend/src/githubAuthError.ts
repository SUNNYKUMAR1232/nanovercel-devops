export function githubAuthError(params: URLSearchParams): string {
  if (params.get('login') !== 'failed') return ''
  switch (params.get('reason')) {
    case 'cookie': return 'The GitHub request was lost. Open the dashboard at its configured address, allow cookies and retry in the same browser.'
    case 'expired': return 'This GitHub request expired or was replaced. Start again in one tab and finish within 10 minutes.'
    case 'configuration': return 'GitHub authorization is unavailable. Ask the administrator to check the OAuth app settings and callback URL.'
    case 'cancelled': return 'GitHub authorization was cancelled.'
    case 'exchange': return 'NanoVercel could not complete authorization with GitHub. Retry shortly.'
    case 'profile': return 'NanoVercel could not load your GitHub profile. Retry shortly.'
    case 'scope': return 'GitHub did not grant repository access. Review the requested permissions before reconnecting.'
    case 'account': return 'This GitHub account cannot be linked here. Check your workspace and the account selected on GitHub.'
    case 'storage': return 'NanoVercel could not save the GitHub connection. Ask the administrator to check server storage.'
    default: return 'GitHub authorization failed. Start a new connection and try again.'
  }
}
