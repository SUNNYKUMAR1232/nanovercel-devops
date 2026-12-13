import test from 'node:test'
import assert from 'node:assert/strict'
import { projectList, serviceHealth } from '../src/projectList.ts'

test('service totals include the control plane once and exclude deleted projects', () => {
  const rows = projectList([{ id: '__control_plane__' }, { deletedAt: '2026-01-01' }, { serviceState: 'failed' }])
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
