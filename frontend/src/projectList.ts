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

export function projectList(projects: Project[], search = '', includeHost = false) {
  const rows = projects.filter(p => !p.deletedAt && p.id !== controlPlane.id)
  if (includeHost) rows.unshift(controlPlane)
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

export function projectHealthLabel(project: Project) {
  const state = project.serviceState || 'unknown'
  const code = project.httpCode || 0
  const label = serviceHealth(project) === 'live'
    ? (project.activeMachineId || project.machineId ? 'MACHINE' : 'LIVE')
    : state.replaceAll('-', ' ').toUpperCase()
  return code ? label + ' \u00b7 ' + code : label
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

export function historyJobControls(project: Project | undefined, job: DeploymentRecord, jobs: DeploymentRecord[]) {
  const panel = job.projectId === controlPlane.id
  const cleanup = job.machineAction === 'remove'
  const busy = jobs.some(d => d.projectId === job.projectId && ['running', 'building', 'queued'].includes(d.status))
  const reason = panel ? 'NanoVercel manages this service outside History.'
    : cleanup ? 'Cleanup jobs have no service to start or stop.'
    : !project || project.id !== job.projectId ? 'Project unavailable.'
    : project.deletedAt ? 'Restore the project to manage its service.'
    : busy ? 'Wait for the active job to finish.'
    : ['static', 'frontend-static'].includes(project.stack || '') ? 'Static sites have no service process.'
    : (job.machineId || '') !== (project.activeMachineId || project.machineId || '') ? 'This deployment belongs to a different machine.' : ''
  return {
    reason,
    services: reason ? [] : ['start', 'restart', 'stop'],
    canDelete: (panel || !!project) && ['failed', 'cancelled', 'ready', 'success'].includes(job.status),
    retryCleanup: cleanup && !!project?.deletedAt && !busy && !!job.machineId &&
      job.machineId === (project.activeMachineId || project.machineId) && ['failed', 'cancelled'].includes(job.status),
  }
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
