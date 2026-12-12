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

export function projectList(projects: Project[]) {
  return [controlPlane, ...projects.filter(p => !p.deletedAt && p.id !== controlPlane.id)]
}
