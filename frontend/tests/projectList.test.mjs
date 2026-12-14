import test from 'node:test'
import assert from 'node:assert/strict'
import { historyJobControls, latestDeployments, projectIconUrls, projectList, projectHealthLabel, serviceHealth } from '../src/projectList.ts'
import { defaultRegistryImage } from '../src/projectBatch.ts'

test('derives the default GHCR image from GitHub repositories', () => {
  assert.equal(defaultRegistryImage('https://github.com/SUNNYKUMAR1232/Stagepass'), 'ghcr.io/sunnykumar1232/stagepass:latest')
  assert.equal(defaultRegistryImage('https://gitlab.com/team/app'), '')
})

const historyServiceActions = (...args) => historyJobControls(...args).services

test('cleanup and panel history allow record deletion without service commands', () => {
  const p = { id: 'app', machineId: 'vm', deletedAt: 'today' }
  const d = { projectId: p.id, machineId: 'vm', machineAction: 'remove', status: 'failed' }
  const cleanup = historyJobControls(p, d, [d])
  assert.ok(cleanup.canDelete && cleanup.retryCleanup && cleanup.reason)
  assert.deepEqual(cleanup.services, [])
  assert.equal(historyJobControls(p, { ...d, status: 'queued' }, []).canDelete, false)
  assert.equal(historyJobControls(p, { ...d, machineId: 'old' }, []).retryCleanup, false)
  const panel = historyJobControls(undefined, { projectId: '__control_plane__', status: 'ready' }, [])
  assert.ok(panel.canDelete && panel.reason)
  assert.deepEqual(panel.services, [])
})

test('history controls target only idle projects on the displayed machine', () => {
  const project = { id: 'app', machineId: 'old', activeMachineId: 'current' }
  const job = { projectId: 'app', machineId: 'current', status: 'ready' }
  assert.deepEqual(historyServiceActions(project, job, [job]), ['start', 'restart', 'stop'])
  assert.deepEqual(historyServiceActions(project, { ...job, machineId: 'old' }, []), [])
  for (const status of ['queued', 'building', 'running']) {
    assert.deepEqual(historyServiceActions(project, job, [{ ...job, status }]), [])
  }
  for (const changes of [{ deletedAt: 'today' }, { stack: 'frontend-static' }]) {
    assert.deepEqual(historyServiceActions({ ...project, ...changes }, job, []), [])
  }
})

test('workspace lists exclude the control plane even if supplied by the server', () => {
  const app = { id: 'app', name: 'App' }
  const projects = [app, { id: '__control_plane__', name: 'Control plane' }]
  assert.deepEqual(projectList(projects), [app])
  assert.deepEqual(projectList(projects, 'control'), [])
  assert.deepEqual(projectList([]), [])
})

test('admin service totals include the control plane once and exclude deleted projects', () => {
  const rows = projectList([{ id: '__control_plane__' }, { deletedAt: '2026-01-01' }, { serviceState: 'failed' }], '', true)
  assert.deepEqual(rows.map(serviceHealth), ['live', 'error'])
})

test('live requires a running or static service and a successful response or redirect', () => {
  for (const serviceState of ['active', 'static']) {
    for (const httpCode of [199, 200, 399, 400, undefined]) {
      assert.equal(serviceHealth({ serviceState, httpCode }), [200, 399].includes(httpCode) ? 'live' : 'other')
    }
  }
  for (const serviceState of ['inactive', 'failed', 'degraded']) {
    assert.equal(serviceHealth({ serviceState, httpCode: 200 }), 'error')
  }
  assert.equal(serviceHealth({}), 'other')
})

test('project table search matches name or URL and keeps deleted rows hidden', () => {
  const app = { id: 'app', name: 'Stagepass', publicUrl: 'https://events.example' }
  const rows = [app, { ...app, id: 'old', deletedAt: '2026-01-01' }]
  assert.deepEqual(projectList(rows, ' STAGE '), [app])
  assert.deepEqual(projectList(rows, 'events.example'), [app])
  assert.deepEqual(projectList(rows, 'missing'), [])
})

test('build log uses the newest deployment per project, including running builds', () => {
  const active = { projectId: 'a', startedAt: '2026-12-03', status: 'running' }
  const other = { projectId: 'b', startedAt: '2026-12-04' }
  const latest = latestDeployments([{ projectId: 'a' }, active, other, { projectId: 'a', startedAt: '2026-12-01' }])
  assert.equal(latest.get('a'), active)
  assert.equal(latest.get('b'), other)
  assert.equal(latest.get('c'), undefined)
})

test('icons use the deployed origin or built-in logo and allow initials as fallback', () => {
  assert.deepEqual(projectIconUrls({ id: '__control_plane__' }), ['/favicon.svg'])
  const urls = projectIconUrls({ publicUrl: 'https://app.example:8080/path?q=1' })
  assert.equal(urls[0], 'https://app.example:8080/favicon.ico')
  assert.ok(urls.includes('https://app.example:8080/favicon.svg'))
  for (const publicUrl of [undefined, 'invalid', 'file:///tmp/app']) {
    assert.deepEqual(projectIconUrls({ publicUrl }), [])
  }
})

test('machine responses and local fallbacks do not claim public reachability', () => {
  const remote = { machineId: 'worker', httpCode: 200, serviceState: 'active' }
  assert.equal(projectHealthLabel(remote), 'MACHINE \u00b7 200')
  const local = { ...remote, serviceState: 'local-only' }
  assert.equal(serviceHealth(local), 'other')
  assert.equal(projectHealthLabel(local), 'LOCAL ONLY \u00b7 200')
  assert.equal(projectHealthLabel({ serviceState: 'active', httpCode: 200 }), 'LIVE \u00b7 200')
})
