import assert from 'node:assert/strict'
import test from 'node:test'
import { matchMachine, parseTasks, recipes, runRecipe } from '../src/machineTasks.ts'

test('recognizes machine requests and keeps repository names separate from tasks', () => {
  assert.deepEqual(parseTasks('deploy https://github.com/tools/jenkins to staging'), {
    tasks: ['deploy'], repo: 'https://github.com/tools/jenkins',
  })
  assert.deepEqual(parseTasks('install claudflre and configer').tasks, ['cloudflare'])
  assert.deepEqual(parseTasks('setup docker and genkins').tasks, ['jenkins'])
  assert.deepEqual(parseTasks('clean cache on staging').tasks, ['cache'])
  assert.deepEqual(parseTasks('clean Docker build cache').tasks, ['buildCache'])
  assert.deepEqual(parseTasks('do not install Docker').tasks, [])
  assert.deepEqual(parseTasks('why did my deploy fail?').tasks, [])
})

test('terminal requests are scoped and require a successful final exit', async t => {
  let response = '{"type":"out","text":"ready"}\n{"type":"exit"}\n'
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    assert.equal(path, '/api/terminal/exec')
    assert.deepEqual(JSON.parse(options.body), { machineId: 'staging', command: recipes.health.command })
    return new Response(response)
  })
  let output
  const run = () => runRecipe('health', 'staging', text => { output = text })
  await run()
  assert.equal(output, 'ready')
  response = '{"type":"exit","code":1}\n'
  await assert.rejects(run(), /exit 1/)
  response = '{"type":"out","text":"starting"}\n'
  await assert.rejects(run(), /Connection closed/)
})

test('health follow-up matches one exact machine and never guesses', () => {
  assert.deepEqual(parseTasks('check health').tasks, ['health'])
  const choices = [{name:'Control plane', value:'__host__'}, {name:'Web', value:'a'}, {name:'Web', value:'b'}]
  assert.equal(matchMachine(' CONTROL PLANE ', choices), '__host__')
  assert.equal(matchMachine('web', choices), undefined)
  assert.equal(matchMachine('b', choices), 'b')
  assert.equal(matchMachine('unknown', choices), undefined)
})
