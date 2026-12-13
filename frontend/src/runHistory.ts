import type { DeploymentRecord } from './types'

export const activeRun = (status: string) => ['queued', 'building', 'running'].includes(status)
export const successfulRun = (status: string) => status === 'ready' || status === 'success'
export const resultLabel = (status: string) => successfulRun(status) ? 'Succeeded' :
  status ? status[0].toUpperCase() + status.slice(1) : 'Unknown'

export function runDuration(run: DeploymentRecord) {
  const elapsed = Date.parse(run.finishedAt || '') - Date.parse(run.startedAt)
  if (!Number.isFinite(elapsed) || elapsed < 0) return '—'
  if (elapsed < 1000) return '<1s'
  const seconds = Math.floor(elapsed / 1000)
  if (seconds < 60) return seconds + 's'
  const minutes = Math.floor(seconds / 60)
  return minutes < 60 ? minutes + 'm ' + seconds % 60 + 's' : Math.floor(minutes / 60) + 'h ' + minutes % 60 + 'm'
}

export function runHistory(runs: DeploymentRecord[], query: string, filter: string,
  projectName: (run: DeploymentRecord) => string, machine: (run: DeploymentRecord) => string) {
  const search = query.trim().toLowerCase().replaceAll('-', ' ')
  const active: DeploymentRecord[] = []
  const history: DeploymentRecord[] = []
  const counts: Record<string, number> = { All: 0, Succeeded: 0, Failed: 0, Cancelled: 0 }
  for (const run of runs) {
    if (activeRun(run.status)) {
      active.push(run)
      continue
    }
    if (search && ![projectName(run), machine(run), run.projectId, run.commit, run.summary,
      run.trigger || 'manual', run.id].join(' ').toLowerCase().replaceAll('-', ' ').includes(search)) continue
    const label = resultLabel(run.status)
    counts.All++
    if (label !== 'All' && Object.hasOwn(counts, label)) counts[label]++
    if (filter === 'All' || label === filter) history.push(run)
  }
  active.sort((a, b) => Number(a.status === 'queued') - Number(b.status === 'queued'))
  return { active, history, counts }
}
