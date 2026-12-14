import { DatabaseOutlined, GlobalOutlined, SyncOutlined, HddOutlined, CheckCircleOutlined } from '@ant-design/icons'
import { useEffect, useState } from 'react'
import { Button, Checkbox, Form, Input, Select, Typography } from 'antd'
import './repositoryPreview.css'

import type { Application as App } from '../../projectBatch'
import { publishedPort } from '../../deploymentMode'

function AppPicker({ apps, value = [], onChange, deploy }: {
  apps: App[], value?: App[], onChange?: (next: App[]) => void, deploy: boolean
}) {
  const available = apps.filter(app => !deploy || !app.issue)
  const all = available.length > 0 && available.every(app => value.some(v => v.rootDir === app.rootDir))
  return <div className="nv-app-picker">
    <Checkbox checked={all} disabled={!available.length} indeterminate={!all && !!value.length}
      onChange={e => onChange?.(e.target.checked ? available : [])}>Select all available apps</Checkbox>
    {apps.map(app => <div key={app.rootDir}>
      <Checkbox checked={value.some(v => v.rootDir === app.rootDir)} disabled={deploy && !!app.issue} onChange={e => {
        onChange?.(apps.filter(item => item === app ? e.target.checked : value.some(v => v.rootDir === item.rootDir)))
      }}>{app.rootDir} · {app.framework}</Checkbox>
      {app.issue && <Typography.Text type="warning">{app.issue}</Typography.Text>}
    </div>)}
  </div>
}

type ComposeService = { name: string, image?: string, type?: string, public?: boolean, migration?: boolean, ports?: string[] }
function serviceOrder(service: ComposeService) {
  if (service.public) return 3
  if (service.migration) return 1
  return ['application','backend','frontend'].includes(service.type || 'application') ? 2 : 0
}
type Preview = { composeFile?: string, apps: App[], containers: string[], compose?: { services: ComposeService[], variables: { name: string, autoGenerate?: boolean, hasDefault?: boolean, requirement?: string }[], warnings: string[] }, preflight?: { ready: boolean, checks: { name: string, status: string, message: string }[] } }
type Result = { key: string, data?: Preview, error?: string }

function ComposeAutomation({variables, useSubdomain}: {variables: NonNullable<Preview['compose']>['variables'], useSubdomain: boolean}) {
  const form = Form.useFormInstance()
  const required = variables.filter(v=>v.requirement === ':?').map(v=>v.name)
  const secrets = variables.filter(v => v.autoGenerate).map(v => v.name)
  const entries = Form.useWatch('envVars',form) ?? []
  const domain = Form.useWatch('domain', form)
  const generated = secrets.filter(name => !entries.some((entry: {key?:string,value?:string}) => entry?.key?.trim() === name && entry.value))
  const missing = required.filter(name=>name !== 'APP_ORIGIN' && !secrets.includes(name) && !entries.some((entry:{key?:string,value?:string})=>entry?.key?.trim()===name && entry.value))
  const needsOrigin = required.includes('APP_ORIGIN') && !entries.some((entry:{key?:string,value?:string}) => entry?.key?.trim() === 'APP_ORIGIN' && entry.value?.trim())
  return <>
    {!!generated.length && <Typography.Text type="secondary">NanoVercel will generate and save {generated.join(', ')} once when you create this project.</Typography.Text>}
    {needsOrigin && (useSubdomain || domain?.trim()
      ? <Typography.Text type="secondary">APP_ORIGIN will use the assigned project URL.</Typography.Text>
      : <Typography.Text type="warning">Choose a domain below or enter APP_ORIGIN.</Typography.Text>)}
    {!!missing.length && <Typography.Text type="warning">Required environment variables · {missing.join(', ')}</Typography.Text>}
  </>
}

export function RepositoryPreview({ settings = false, deploy = true, useSubdomain = false }: { settings?: boolean, deploy?: boolean, useSubdomain?: boolean }) {
  const form = Form.useFormInstance()
  const repo = String(Form.useWatch(settings ? 'repoUrl' : 'repo_url', form) || '').trim()
  const branch = String(Form.useWatch('branch', form) || 'main').trim()
  const root = Form.useWatch('rootDir', form)
  const runtime = Form.useWatch('stack', form)
  const docker = Form.useWatch('deploymentMode', form) === 'docker'
  const compose = Form.useWatch('deploymentMode', form) === 'compose'
  const selected = Form.useWatch('applications', form) as App[] | undefined
  const [result, setResult] = useState<Result>()
  const [attempt, retry] = useState(0)
  const supported = /^(https:\/\/github\.com\/|git@github\.com:)[\w.-]+\/[\w.-]+\/?$/.test(repo)
  const source = JSON.stringify([repo, branch])
  const savedFile = Form.useWatch('composeFile', form)
  const file = compose ? savedFile || '' : ''
  const key = JSON.stringify([source, file, compose, attempt])
  const current = result?.key === key ? result : undefined
  const preview = current?.data
  const apps = preview?.apps ?? []
  const containers = preview?.containers ?? []
  const composeServices = preview?.compose?.services ?? []
  const composeVariables = preview?.compose?.variables ?? []
  const composeWarnings = preview?.compose?.warnings ?? []
  const preflightChecks = preview?.preflight?.checks ?? []
  const multiple = !settings && apps.length > 1
  const chosen = apps.find(app => app.rootDir === root)

  useEffect(() => {
    if (!settings && !docker && !compose) form.setFieldsValue({ applications: [], rootDir: undefined, stack: undefined, publishDir: undefined })
    if (!supported || (docker && !compose)) return
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      try {
        const response = await fetch('/api/projects/inspect', { method: 'POST', signal: controller.signal,
          headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ repoUrl: repo, branch, composeFile:file }) })
        const data = await response.json()
        if (!response.ok || !data || (data.apps != null && !Array.isArray(data.apps))) throw Error(data?.error || 'Preview unavailable.')
        data.apps ??= []
        if (controller.signal.aborted) return
        setResult({ key, data })
        if (compose && data.compose && settings) {
          const services: ComposeService[] = data.compose.services ?? []
          const published = services.filter(s => s.public && s.ports?.length)
          const selectedService = form.getFieldValue('composePublicService')
          const service = published.find(s => s.name === selectedService) ?? published[0]
          const port = publishedPort(service?.ports?.[0])
          form.setFieldsValue({
            composeFile: data.composeFile,
            composePublicService: service?.name,
            ...(port && { port }),
            migrationServices: services.filter(s => s.migration).map(s => s.name),
          })
        }
        if (!settings && compose && data.compose) {
          const services = data.compose.services ?? []
          form.setFieldValue('autoAppOrigin', (data.compose.variables ?? []).some(
            (variable: {name: string, requirement?: string}) => variable.name === 'APP_ORIGIN' && variable.requirement === ':?'
          ))
          const publicService = services.find((service: ComposeService) => service.public && service.ports?.length)
          form.setFieldsValue({ stack: 'compose', composeFile: data.composeFile, secretNames: (data.compose.variables ?? []).filter((v: {autoGenerate?: boolean}) => v.autoGenerate).map((v:{name:string})=>v.name), composePorts: Object.fromEntries(services.map((s:ComposeService)=>[s.name,s.ports?.[0]])), composePublicService: publicService?.name, migrationServices: services.filter((service: ComposeService) => service.migration).map((service: ComposeService) => service.name) })
        }
        if (!settings && !compose && form.getFieldValue('stack') !== 'docker') {
          const valid = (data.apps as App[]).filter(app => !app.issue)
          const match = valid.find(app => app.rootDir === '.') || (valid.length === 1 ? valid[0] : undefined)
          if ((data.apps ?? []).length > 1) form.setFieldsValue({ applications: match ? [match] : [] })
          else if (match) form.setFieldsValue({ rootDir: match.rootDir, stack: match.stack, publishDir: match.publishDir })
        }
      } catch (error) {
        if (!controller.signal.aborted) setResult({ key, error: error instanceof Error ? error.message : 'Preview unavailable.' })
      }
    }, 550)
    return () => { clearTimeout(timer); controller.abort() }
  }, [repo, branch, supported, settings, key, form, docker, compose, file])

  const select = (dir: string) => {
    const app = apps.find(a => a.rootDir === dir)
    if (!settings && app) form.setFieldsValue({ stack: app.stack, publishDir: app.publishDir })
  }
  const validate = async () => {
    if (!deploy || settings) return
    if (supported && !current) throw Error('Wait for repository detection to finish.')
    if (preview && !chosen) throw Error(apps.length ? 'Choose the app to deploy.' : 'Save without auto deploy and configure custom commands in Settings.')
    if (chosen?.issue) throw Error(chosen.issue)
  }
  if (docker && !compose) return <>
    {runtime === 'docker-image' ? <Form.Item name="startCmd" label="Registry image" extra="Auto-filled from the GitHub repository. Change it for a different registry or tag." rules={[{ required: true, whitespace: true, message: 'Enter an image reference' }]}>
      <Input placeholder="registry.example.com/team/app:1.0" />
    </Form.Item> : !settings && <Form.Item name="rootDir" label="Dockerfile folder" extra="The application should listen on PORT. For a fixed port, set NV_CONTAINER_PORT in settings.">
      <Input placeholder="Repository root" />
    </Form.Item>}
  </>
  if (compose) {
    const files = containers.filter(name => /\.ya?ml$/i.test(name))
    const published = composeServices.filter(s => s.public && s.ports?.length)
    const production = /\.(release|production|prod)\.ya?ml$/i.test(preview?.composeFile || '')
    return <section className="nv-stack">
      <Form.Item name="stack" hidden><Input /></Form.Item>
      <Form.Item name="composeFile" label="Compose configuration" rules={[{validator: async (_, value) => {
        if (!preview?.compose || value !== preview.composeFile) throw Error('Select a detected Compose file and wait for its preview.')
      }}]}>
        <Select placeholder="Choose a Compose file" loading={supported && !current}
          options={files.map(value => ({value}))} />
      </Form.Item>
      {current?.error && <div>{current.error} <Button onClick={() => retry(n=>n+1)}>Retry</Button></div>}
      {!supported && <span>Choose a GitHub repository to detect services.</span>}
      {preview && !preview.compose && <span>No readable Compose configuration found.</span>}
      {preview?.compose && <>
        <Typography.Text type="success"><CheckCircleOutlined /> {production ? 'Production configuration detected' : 'Compose configuration detected'}</Typography.Text>
        <strong>Detected services</strong>
        {[...composeServices].sort((a,b) => serviceOrder(a) - serviceOrder(b)).map(s => {
          const Icon = s.migration ? SyncOutlined : s.public ? GlobalOutlined : s.type === 'postgresql' ? DatabaseOutlined : HddOutlined
          const version = s.image?.match(/postgres:(\d+)/)?.[1]
          return <div className="nv-service" key={s.name}><Icon /><div><b>{s.name}</b>
            <small>{s.migration ? 'Migration' : s.type === 'postgresql' ? 'PostgreSQL ' + (version || '') : s.type}</small></div>
            <small>{s.public ? 'Public' : 'Private'}</small></div>
        })}
        <Form.Item name="composePublicService" hidden={published.length < 2} label="Public service">
          <Select options={published.map(s=>({value:s.name}))} onChange={name => {
            if (settings) form.setFieldValue('port', publishedPort(published.find(s => s.name === name)?.ports?.[0]))
          }} />
        </Form.Item>
        {composeWarnings.map((warning,i)=><Typography.Text type="warning" key={i}>{warning}</Typography.Text>)}
        <hr />
        {!settings && <ComposeAutomation variables={composeVariables} useSubdomain={useSubdomain} />}
        {preflightChecks.filter(check => check.status !== 'passed' && !check.message.includes('Required environment variable')).map((check,i) =>
          <Typography.Text key={i} type="warning">{check.message}</Typography.Text>)}
      </>}
    </section>
  }
  if (!repo) return null
  return <section className="nv-repository">
    <strong>Repository detection</strong>
    <div role="status">
      {supported && !current && 'Checking the selected branch…'}
      {current?.error && <>{current.error} <Button type="link" size="small" onClick={() => retry(n => n + 1)}>Retry</Button></>}
      {(!supported || current?.error) && <div>Set a folder or leave it blank to detect after checkout.</div>}
      {preview && (apps.length > 1 ? (settings ? 'Choose one application for this project.' : 'Choose one or more apps. Each gets its own project, settings and logs. Builds run in parallel when memory allows.') :
        apps.length === 1 ? 'One application found.' : 'No supported app found. Check the branch or configure a custom runtime.')}
      {!!containers.length && <div>Container files · {containers.join(', ')}. Docker is not started automatically.</div>}
    </div>
    {preview?.compose && <div className="nv-compose-review" aria-label="Compose deployment review">
      <strong>Compose deployment review</strong>
      <div className="nv-compose-services">{composeServices.map(service => <div key={service.name}><b>{service.name}</b><span>{service.type || 'application'}{service.public ? ' · public' : ' · private'}</span>{service.ports?.length ? <small>{service.ports.join(', ')}</small> : null}</div>)}</div>
      {!!composeVariables.length && <div><b>Configuration detected</b><div className="nv-compose-vars">{composeVariables.map(variable => <span key={variable.name}>{variable.name}{variable.hasDefault ? ' · default' : variable.requirement === ':?' ? ' · required' : ' · review'}</span>)}</div></div>}
      {!!composeWarnings.length && <Typography.Text type="warning">Security review: {composeWarnings.join(' ')}</Typography.Text>}
      {preview.preflight && <div className={preview.preflight.ready ? 'nv-preflight-ready' : 'nv-preflight-blocked'}>{preview.preflight.ready ? 'Ready for deployment review' : 'Deployment blocked until required configuration is provided'}{preflightChecks.filter(check => check.status !== 'passed').map(check => <div key={check.name}>{check.status}: {check.message}</div>)}</div>}
    </div>}

    {!settings && <>
      <Form.Item name="stack" hidden><Input /></Form.Item>
      <Form.Item name="publishDir" hidden><Input /></Form.Item>
      {multiple ? <Form.Item name="applications" label="Applications" preserve={false}
        rules={[{ validator: async (_, apps: App[]) => {
          if (!apps?.length) throw Error('Choose at least one application.')
          if (deploy && apps.some(app => app.issue)) throw Error('Deselect apps with setup issues or disable auto deploy.')
        } }]}>
        <AppPicker apps={preview!.apps} deploy={deploy} />
      </Form.Item> : <Form.Item name="rootDir" label="Application folder" rules={[{ validator: validate }]}>
        {apps.length ? <Select placeholder="Choose an application" onChange={select} options={apps.map(app => ({
          value: app.rootDir, label: app.rootDir + ' · ' + app.framework,
        }))} /> : <Input placeholder="Auto-detect after checkout" />}
      </Form.Item>}
    </>}
    {settings && preview && <div className="nv-repo-choices">{apps.map(app =>
      <Button size="small" key={app.rootDir} onClick={() => form.setFieldsValue({
        rootDir: app.rootDir, stack: app.stack, publishDir: app.publishDir || '', buildCmd: app.buildCmd, startCmd: app.startCmd,
      })}>Use {app.rootDir} · {app.framework}</Button>)}</div>}
    {(multiple ? selected || [] : chosen ? [chosen] : []).map(chosen => <div key={chosen.rootDir}>
      {!!chosen.dependencies?.length && <div>Dependencies · {chosen.dependencies.join(', ')}</div>}
      {chosen.issue && <Typography.Text type="warning">{chosen.issue}</Typography.Text>}
      <details><summary>Suggested commands{multiple ? ' · ' + chosen.rootDir : ''}</summary>
        <div>Build</div><code>{chosen.buildCmd || 'No build required'}</code>
        <div>{chosen.publishDir ? 'Publish directory' : 'Start'}</div><code>{chosen.publishDir || chosen.startCmd || 'Custom command required'}</code>
      </details>
    </div>)}
  </section>
}
