import { useEffect, useState } from 'react'
import { Button, Form, Input, Select, Typography } from 'antd'
import './repositoryPreview.css'

type App = {
  rootDir: string
  framework: string
  stack: string
  buildCmd: string
  startCmd: string
  publishDir?: string
  dependencies?: string[]
  issue?: string
}
type Preview = { apps: App[], containers: string[] }
type Result = { key: string, data?: Preview, error?: string }

export function RepositoryPreview({ settings = false, deploy = true }: { settings?: boolean, deploy?: boolean }) {
  const form = Form.useFormInstance()
  const repo = String(Form.useWatch(settings ? 'repoUrl' : 'repo_url', form) || '').trim()
  const branch = String(Form.useWatch('branch', form) || 'main').trim()
  const root = Form.useWatch('rootDir', form)
  const [result, setResult] = useState<Result>()
  const [attempt, retry] = useState(0)
  const supported = /^(https:\/\/github\.com\/|git@github\.com:)[\w.-]+\/[\w.-]+\/?$/.test(repo)
  const key = JSON.stringify([repo, branch, attempt])
  const current = result?.key === key ? result : undefined
  const preview = current?.data
  const chosen = preview?.apps.find(app => app.rootDir === root)

  useEffect(() => {
    if (!settings) form.setFieldsValue({ rootDir: undefined, stack: undefined, publishDir: undefined })
    if (!supported) return
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      try {
        const response = await fetch('/api/projects/inspect', { method: 'POST', signal: controller.signal,
          headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ repoUrl: repo, branch }) })
        const data = await response.json()
        if (!response.ok || !Array.isArray(data.apps)) throw Error(data.error || 'Preview unavailable.')
        if (controller.signal.aborted) return
        setResult({ key, data })
        if (!settings) {
          const valid = (data.apps as App[]).filter(app => !app.issue)
          const match = valid.find(app => app.rootDir === '.') || (valid.length === 1 ? valid[0] : undefined)
          if (match) form.setFieldsValue({ rootDir: match.rootDir, stack: match.stack, publishDir: match.publishDir })
        }
      } catch (error) {
        if (!controller.signal.aborted) setResult({ key, error: error instanceof Error ? error.message : 'Preview unavailable.' })
      }
    }, 550)
    return () => { clearTimeout(timer); controller.abort() }
  }, [repo, branch, supported, settings, key, form])

  const select = (dir: string) => {
    const app = preview?.apps.find(a => a.rootDir === dir)
    if (!settings && app) form.setFieldsValue({ stack: app.stack, publishDir: app.publishDir })
  }
  const validate = async () => {
    if (!deploy || settings) return
    if (supported && !current) throw Error('Wait for repository detection to finish.')
    if (preview && !chosen) throw Error(preview.apps.length ? 'Choose the app to deploy.' : 'Save without auto deploy and configure custom commands in Settings.')
    if (chosen?.issue) throw Error(chosen.issue)
  }
  if (!repo) return null
  return <section className="nv-repository">
    <strong>Repository detection</strong>
    <div role="status">
      {supported && !current && 'Checking the selected branch…'}
      {current?.error && <>{current.error} <Button type="link" size="small" onClick={() => retry(n => n + 1)}>Retry</Button></>}
      {(!supported || current?.error) && <div>Set a folder or leave it blank to detect after checkout.</div>}
      {preview && (preview.apps.length > 1 ? 'Multiple apps found. Deploy each as a separate project.' :
        preview.apps.length === 1 ? 'One application found.' : 'No supported app found. Check the branch or configure a custom runtime.')}
      {!!preview?.containers.length && <div>Container files · {preview.containers.join(', ')}. Docker is not started automatically.</div>}
    </div>
    {!settings && <>
      <Form.Item name="stack" hidden><Input /></Form.Item>
      <Form.Item name="publishDir" hidden><Input /></Form.Item>
      <Form.Item name="rootDir" label="Application folder" rules={[{ validator: validate }]}>
        {preview?.apps.length ? <Select placeholder="Choose an application" onChange={select} options={preview.apps.map(app => ({
          value: app.rootDir, label: app.rootDir + ' · ' + app.framework,
        }))} /> : <Input placeholder="Auto-detect after checkout" />}
      </Form.Item>
    </>}
    {settings && preview && <div className="nv-repo-choices">{preview.apps.map(app =>
      <Button size="small" key={app.rootDir} onClick={() => form.setFieldsValue({
        rootDir: app.rootDir, stack: app.stack, publishDir: app.publishDir || '', buildCmd: app.buildCmd, startCmd: app.startCmd,
      })}>Use {app.rootDir} · {app.framework}</Button>)}</div>}
    {chosen && <>
      {!!chosen.dependencies?.length && <div>Dependencies · {chosen.dependencies.join(', ')}</div>}
      {chosen.issue && <Typography.Text type="warning">{chosen.issue}</Typography.Text>}
      <details><summary>Suggested commands</summary>
        <div>Build</div><code>{chosen.buildCmd || 'No build required'}</code>
        <div>{chosen.publishDir ? 'Publish directory' : 'Start'}</div><code>{chosen.publishDir || chosen.startCmd || 'Custom command required'}</code>
      </details>
    </>}
  </section>
}
