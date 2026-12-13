import type { DeploymentRecord, Project } from './types'

export const controlPlane: Project = {
  id: '__control_plane__',
  name: 'NanoVercel Control Plane',
  stack: 'go + react',
  branch: 'main',
  host: typeof window !== 'undefined' ? window.location.hostname : '',
  publicUrl: typeof window !== 'undefined' ? window.location.origin : '',
  serviceState: 'active',
  httpCode: 200,
  port: 9090,
};

export function projectList(projects: Project[], search = '') {
  const rows = [controlPlane, ...projects.filter(p => !p.deletedAt && p.id !== controlPlane.id)]
  const query = search.trim().toLowerCase()
  if (!query) return rows
  return rows.filter(p =>
    p.name.toLowerCase().includes(query) ||
    (p.publicUrl || p.host || '').toLowerCase().includes(query)
  )
}

export function serviceHealth(project: Project) {
  const state = project.serviceState || 'unknown'
  const code = project.httpCode || 0
  if (['active', 'static'].includes(state) && code >= 200 && code < 400) return 'live'
  if (['inactive', 'failed', 'degraded'].includes(state)) return 'error'
  return 'other'
}

export function latestDeployments(deployments: DeploymentRecord[]) {
  const latest = new Map<string, DeploymentRecord>()
  const started = (record: DeploymentRecord) => Date.parse(record.startedAt || '') || 0
  for (const record of deployments) {
    const previous = latest.get(record.projectId)
    if (!previous || started(record) > started(previous)) latest.set(record.projectId, record)
  }
  return latest
}

export function historyServiceActions(project: Project | undefined, job: DeploymentRecord, jobs: DeploymentRecord[]) {
  if (!project || project.id !== job.projectId || project.deletedAt || project.id === controlPlane.id ||
      ['static', 'frontend-static'].includes(project.stack || '') || job.machineAction === 'remove' ||
      (job.machineId || '') !== (project.activeMachineId || project.machineId || '') ||
      jobs.some(d => d.projectId === project.id && ['running', 'building', 'queued'].includes(d.status))) return []
  return ['start', 'restart', 'stop']
}

export function projectIconUrls(project: Project) {
  if (project.id === controlPlane.id) return ['/favicon.svg']
  if (!project.publicUrl) return []
  try {
    const url = new URL(project.publicUrl)
    if (!['http:', 'https:'].includes(url.protocol)) return []
    return ['/favicon.ico', '/favicon.svg', '/favicon.png', '/apple-touch-icon.png']
      .map(path => url.origin + path)
  } catch {
    return []
  }
}
