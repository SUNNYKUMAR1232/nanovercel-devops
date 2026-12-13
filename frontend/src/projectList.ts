import type { Project } from './types'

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
