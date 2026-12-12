import type { MachineRecord, MetricsPayload } from './types'

const topics: [RegExp, string][] = [
  [/\b(webhooks?|auto ?deploy(?:ment)?s?)\b/, 'In Deploy project → Automation, enable Auto deploy to deploy immediately and follow branch changes. Set up GitHub webhook requests push notifications from GitHub and requires permission to manage hooks. You can leave Auto deploy off to deploy manually from Projects.'],
  [/\b(subdomains?|domains?|dns|https|ssl|caddy)\b/, 'Set a main domain in Settings. In Deploy project, enable Set up subdomain to preview the generated address, or turn it off to enter a custom domain. Verify that DNS points to the deployment machine before checking HTTPS in Caddy.'],
  [/\b(github|oauth|private repo(?:sitory)?)\b/, 'Sign in to the intended workspace. Choose Settings → GitHub → Connect GitHub and authorize the repository account. Open Deploy project and select a repository to fill in its URL and branch. Repository access is separate from administrator sign-in.'],
  [/\b(terminal|shell)\b/, 'Open Terminal, choose a connected machine, then select Set as default. This preference is saved in this browser for the current account and workspace. It does not change your deployment target.'],
  [/\b(analytics|tracking|pageviews?)\b/, 'In Web Analytics, select the project and expand Analytics tracking. Copy the script into the HTML before </head>, redeploy and visit the dedicated domain. The report refreshes every 10 seconds.'],
  [/\b(machine|server|agent|resources)\b/, 'Open Resources and add a machine. Run its setup command on the deployment server and wait for Connected. Choose that machine in Deploy project. Keep the setup command private because it contains the agent credential.'],
  [/\b(deploy(?:ment|ing)?|import|create a project)\b/, '### Deploy a project\n\n1. Open **Deploy project**.\n2. Select a GitHub repository or enter a public Git URL.\n3. Confirm the project name, branch and deployment machine.\n4. Review **Automation**, then choose **Create & deploy**.\n5. Follow the build in **History**.'],
]

const overview = '**NanoVercel** is a self-hosted dashboard for deploying Git projects to your own servers.\n\n- The **control plane** manages projects, settings and deployment history.\n- **Machine agents** build and run projects on the selected servers.\n- **Caddy** handles domains and HTTPS.\n\nStart with **Resources** to connect a machine, then use **Deploy project** to import a repository.'

export function nanoGuide(text: string, data: MetricsPayload, machines?: MachineRecord[], target?: string) {
  const q = text.toLowerCase().trim().replace(/nano[ -]vercel/g, 'nanovercel').replace(/[?!.]+$/, '')
  if (!q || q.length > 200 || /[\n\r]|:\/\//.test(q)) return
  if (/^(?:(?:what is|what's|explain|about|tell me about|what about|how does) )?nanovercel( work)?$/.test(q)) return overview
  if (/^(who are you|what can you do|help|what is nanovercel ai)$/.test(q)) {
    return 'I’m NanoVercel’s built-in assistant. I can explain features, summarize visible projects and point you to failed deployments without an API key. Try “Show my machines”, “What failed?” or “How do I connect GitHub?” Machine tasks have a separate review step.'
  }
  const projects = data.projects?.filter(p => !p.deletedAt && (!target || (p.activeMachineId || p.machineId || '__host__') === target))
  const fleet = machines?.filter(m => !target || m.id === target)
  if (/^(?:(?:list|show|show me|which|how many) )?(?:my |the )?(?:machines|servers|agents)(?: are (?:online|connected|offline))?$/.test(q)) {
    if (target === '__host__') return 'The control plane is selected. Clear the machine selection to list remote agents.'
    if (!fleet) return 'Machine data is unavailable. Check Resources and try again.'
    const rows = fleet.filter(m => q.endsWith('offline') ? m.status === 'offline' : / (online|connected)$/.test(q) ? m.status === 'connected' : true)
    return [`### ${rows.length} matching machines · Resources\n`, ...rows.slice(0, 10).map(m => `- ${m.name} — **${m.status}**`)].join('\n')
  }
  const failures = /^(?:what failed|which (?:deployments|projects) failed|(?:show |list )?(?:my )?failed (?:deployments|projects))$/.test(q)
  const summary = /^(?:summari[sz]e |list |show |how many )?(?:my |the )?(?:workspace|projects|deployments|workspace status)(?: do i have)?$/.test(q)
  const named = projects?.filter(p => [p.id, p.name].some(name => name && ['status of ', 'where is ', 'show project '].some(prefix => q === prefix + name.toLowerCase() || q === prefix + name.toLowerCase() + ' deployed')))
  if (summary || failures || named?.length) {
    if (!projects) return 'Project data is unavailable. Refresh the dashboard and try again.'
    const rows = (named?.length ? named : projects).map(p => {
      const id = p.activeMachineId || p.machineId
      const machine = id ? machines?.find(m => m.id === id)?.name || 'Remote machine' : 'Control plane'
      const latest = data.deployments?.find(d => d.projectId === p.id && (!d.machineId || !id || d.machineId === id))
      const state = latest?.status || p.lastStatus || 'No recorded deployment'
      return { failed: ['failed', 'error'].includes(state), line: `${p.name || p.id} · ${machine} — ${state}${latest?.stage && latest.stage !== state ? ' (' + latest.stage + ')' : ''}${p.httpCode ? ' · HTTP ' + p.httpCode : ''}` }
    }).filter(row => !failures || row.failed)
    if (!rows.length) return failures ? 'No visible projects have a failed latest deployment. Check History for earlier attempts.' : 'No active projects in this view. Use Deploy project to import a repository.'
    const failed = rows.filter(row => row.failed).length
    return [`### Latest deployment per project\n\n**${rows.length} total · ${failed} failed**\n`, ...rows.sort((a,b) => Number(b.failed)-Number(a.failed)).slice(0, 8).map(r => '- ' + r.line), '',
      ...(rows.length > 8 ? ['See Projects for the full list.'] : []),
      ...(failed ? ['Open History → Logs for the failed run. The status alone cannot establish the cause.'] : [])].join('\n')
  }
  if (/^(how (do i|can i|to|does)|where (can i|do i)|explain|what is|help with|how do we)\b/.test(q) && !/\b(fail\w*|broken|error|debug|fix|cannot|unable|not working|remove|delete|disconnect|restart|upgrade|install)\b/.test(q)) {
    return topics.find(([pattern]) => pattern.test(q))?.[1]
  }
}
