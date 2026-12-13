import test from 'node:test'
import assert from 'node:assert/strict'
import { runHistory, runDuration } from '../src/runHistory.ts'

const runs = ['queued', 'ready', 'running', 'failed', 'success', 'cancelled', 'building'].map((status, i) =>
  ({ id: String(i), status, projectId: 'p', trigger: 'settings-updated', commit: i === 3 ? 'abcdef' : undefined }))
const select = (query = '', filter = 'All') => runHistory(runs, query, filter, () => 'Stagepass', () => 'server')

test('groups finished results and keeps active jobs visible once, queued last', () => {
  const { active, history, counts } = select('', 'Failed')
  assert.deepEqual(active.map(r => r.status), ['running', 'building', 'queued'])
  assert.deepEqual(history, [runs[3]])
  assert.deepEqual(counts, { All: 4, Succeeded: 2, Failed: 1, Cancelled: 1 })
  assert.equal(select('absent').active.length, 3)
  assert.equal(select('absent').history.length, 0)
})

test('search matches displayed triggers, project, machine and optional commit', () => {
  for (const query of ['settings updated', 'settings-updated', ' StagePASS ', 'server']) {
    assert.equal(select(query, 'Succeeded').history.length, 2)
  }
  assert.deepEqual(select('ABC').history, [runs[3]])
})

test('duration does not invent a time for incomplete or reversed records', () => {
  const duration = finishedAt => runDuration({startedAt: '2026-12-14T02:30:00Z', finishedAt})
  for (const value of [undefined, 'bad', '2026-12-14T02:29:59Z']) assert.equal(duration(value), '—')
  assert.equal(duration('2026-12-14T02:30:00Z'), '<1s')
  assert.equal(duration('2026-12-14T02:31:25Z'), '1m 25s')
  assert.equal(duration('2026-12-14T04:31:25Z'), '2h 1m')
})
