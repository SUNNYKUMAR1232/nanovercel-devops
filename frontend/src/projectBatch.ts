// Older fleet responses expose all workspaces only to the default workspace.
export function deploymentWorkspace(fleet?: { workspaceId?: string; includeHost: boolean }, projectTenant?: string) {
  return projectTenant || fleet?.workspaceId || (fleet?.includeHost ? 'default' : undefined)
}

export type Application = {
  rootDir: string
  framework: string
  stack: string
  buildCmd: string
  startCmd: string
  publishDir?: string
  dependencies?: string[]
  issue?: string
}

export function defaultRegistryImage(repoUrl: string) {
  const match = repoUrl.trim().match(/github\.com[/:]([^/]+)\/([^/]+?)(?:\.git)?\/?$/i)
  return match ? `ghcr.io/${match[1].toLowerCase()}/${match[2].toLowerCase()}:latest` : ''
}

export function applicationNames(name: string, apps: Application[]) {
  if (apps.length < 2) return [name.trim()]
  const slug = (value: string) => value.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '')
  const used = new Set<string>()
  return apps.map(app => {
    const suffix = slug(app.rootDir).slice(-36).replace(/^-+/, '') || 'root'
    let id = ''
    for (let i = 1; !id || used.has(id); i++) {
      const tail = '-' + suffix + (i > 1 ? '-' + i : '')
      id = slug(name).slice(0, 63 - tail.length).replace(/-+$/, '') + tail
    }
    used.add(id)
    return id
  })
}

export async function createApplications(payloads: Record<string, unknown>[]) {
  return Promise.allSettled(payloads.map(async payload => {
    const response = await fetch('/api/projects', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    })
    const data = await response.json().catch(() => null)
    if (!response.ok || !data) throw Error(data?.error || 'Project creation failed (HTTP ' + response.status + ')')
    return data
  }))
}
