import test from 'node:test'
import assert from 'node:assert/strict'
import { applicationNames, createApplications, deploymentWorkspace } from '../src/projectBatch.ts'

test('deployment targets follow the project or active workspace even for a global fleet', () => {
  const admin = {workspaceId:'default', includeHost:true}
  assert.equal(deploymentWorkspace(admin), 'default')
  assert.equal(deploymentWorkspace(admin, 'team'), 'team')
  assert.equal(deploymentWorkspace({workspaceId:'team', includeHost:false}), 'team')
  assert.equal(deploymentWorkspace({includeHost:true}), 'default')
  assert.equal(deploymentWorkspace({includeHost:false}), undefined)
})

test('single project keeps its name and batch projects get unique subdomains', () => {
  const apps = ['frontend','backend'].map(rootDir => ({rootDir}))
  assert.deepEqual(applicationNames('Lenny', apps), ['lenny-frontend','lenny-backend'])
  assert.deepEqual(applicationNames('Lenny', apps.slice(1)), ['Lenny'])
  const ids = applicationNames('x'.repeat(64), ['apps/web','apps-web','.'].map(rootDir=>({rootDir})))
  assert.equal(new Set(ids).size, 3)
  assert.ok(ids.every(id=>id.length<=63))
})

test('both projects are submitted before either returns and errors stay per app', async t => {
  const requests = []
  t.mock.method(globalThis,'fetch', (url,opts) => new Promise(resolve => {
    requests.push({url, data:JSON.parse(opts.body),resolve})
  }))
  const apps = [{rootDir:'frontend',stack:'node'},{rootDir:'backend',stack:'python'}]
  const pending = createApplications(apps)
  assert.deepEqual(requests.map(r=>r.data),apps)
  requests[1].resolve(Response.json({error:'Already exists'},{status:409}))
  requests[0].resolve(Response.json({deployment:{id:'job'}}))
  const results = await pending
  assert.equal(results[0].status,'fulfilled')
  assert.equal(results[1].reason.message,'Already exists')
})
