import { useEffect, useState } from 'react'
import { Button, Checkbox, Form, Input, Select, Typography } from 'antd'
import './repositoryPreview.css'

import { defaultRegistryImage, type Application as App } from '../projectBatch'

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
type Preview = { apps: App[], containers: string[], compose?: { services: ComposeService[], variables: { name: string, hasDefault?: boolean, requirement?: string }[], warnings: string[] }, preflight?: { ready: boolean, checks: { name: string, status: string, message: string }[] } }
type Result = { key: string, data?: Preview, error?: string }

export function RepositoryPreview({ settings = false, deploy = true }: { settings?: boolean, deploy?: boolean }) {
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
  const key = JSON.stringify([repo, branch, attempt])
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
          headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ repoUrl: repo, branch }) })
        const data = await response.json()
        if (!response.ok || !Array.isArray(data.apps)) throw Error(data.error || 'Preview unavailable.')
        if (controller.signal.aborted) return
        setResult({ key, data })
        if (!settings && compose && data.compose) {
          const services = data.compose.services ?? []
          const publicService = services.find((service: ComposeService) => service.public && service.ports?.length)
          const match = publicService?.ports?.[0]?.match(/(?:^|:)(\d+)(?:$|[-:])/)
          const composeFile = (data.containers ?? []).find((file: string) => /(?:^|\/)(?:compose|docker-compose)(?:\.[^/]+)?\.ya?ml$/i.test(file))
          form.setFieldsValue({ stack: 'compose', composeFile: composeFile || form.getFieldValue('composeFile') || 'compose.yaml', composePublicService: publicService?.name, port: match ? Number(match[1]) : undefined, migrationServices: services.filter((service: ComposeService) => service.migration).map((service: ComposeService) => service.name) })
        }
        if (!settings && !compose && form.getFieldValue('stack') !== 'docker') {
          const valid = (data.apps as App[]).filter(app => !app.issue)
          const match = valid.find(app => app.rootDir === '.') || (valid.length === 1 ? valid[0] : undefined)
          if ((data.apps ?? []).length > 1) form.setFieldsValue({ applications: match ? [match] : [] })
          else if (match) form.setFieldsValue({ rootDir: match.rootDir, stack: match.stack, publishDir: match.publishDir })
        }
        if (!settings && form.getFieldValue('deploymentMode') === 'docker' && data.containers?.length) {
          form.setFieldsValue({ stack: 'docker-image', startCmd: defaultRegistryImage(repo) })
        }
      } catch (error) {
        if (!controller.signal.aborted) setResult({ key, error: error instanceof Error ? error.message : 'Preview unavailable.' })
      }
    }, 550)
    return () => { clearTimeout(timer); controller.abort() }
  }, [repo, branch, supported, settings, key, form, docker, compose])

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
    {!settings && compose && preview?.compose && <Form.Item name="composePublicService" label="Public Compose service" extra="This service receives the project domain. Its published host port is used for Caddy routing.">
      <Select options={composeServices.filter(service => service.public).map(service => ({ value: service.name, label: service.name + (service.ports?.length ? ' · ' + service.ports[0] : '') }))} placeholder="Choose the public service" />
    </Form.Item>}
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
