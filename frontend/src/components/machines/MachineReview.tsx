import { useState } from 'react'
import { Alert, Button, Flex, Input, Modal, Radio, Select, Typography } from 'antd'
import { useFleet } from '../../useFleet'
import type { Project } from '../../types'
import { recipes, repoKey, repoPattern, runRecipe, taskLabel, type Task } from '../../machineTasks'

export type RequestPlan = { task: Task; text: string; repo?: string; projectId?: string; machineId?: string }

export function MachineReview({ plan, projects, close, report, troubleshoot }: {
  plan: RequestPlan
  projects: Project[]
  close: () => void
  report: (text: string) => void
  troubleshoot: (id: string, log: string) => void
}) {
  const { fleet, error, reload } = useFleet(true)
  const [choice, select] = useState(plan.machineId)
  const [url, setUrl] = useState(plan.repo || '')
  const [branch, setBranch] = useState(plan.text.match(/\bbranch\s+([\w./-]+)/i)?.[1] || 'main')
  const [stack, setStack] = useState('node')
  const [running, setRunning] = useState(false)
  const [result, setResult] = useState('')
  const [failure, setFailure] = useState('')
  const [failedTarget, setFailedTarget] = useState('')
  const [output, setOutput] = useState('')
  const deploy = plan.task === 'deploy'
  const recipe = plan.task === 'deploy' ? null : recipes[plan.task]
  const available = projects.filter(p => !p.deletedAt)
  const matches = available.filter(p => plan.projectId ? p.id === plan.projectId
    : url ? p.repoUrl && repoKey(p.repoUrl) === repoKey(url)
    : plan.text.toLowerCase().split(/\s+/).includes(p.name.toLowerCase()))
  const [selected, setSelected] = useState<string>()
  const project = selected !== undefined ? available.find(p => p.id === selected) : matches.length === 1 ? matches[0] : undefined
  // Keep existing projects tenant-scoped, but let a new deployment choose
  // from every machine returned by the fleet endpoint.
  const tenant = project?.tenantId
  const machines = (fleet?.machines || []).filter(m => !deploy || !tenant || m.tenantId === tenant)
    .map(m => ({
      value: m.id, name: m.name, disabled: !deploy && (m.status !== 'connected' || !m.terminalConfigured),
      label: m.name + ' · ' + (m.publicIp || m.id) + ' · ' + (!deploy && !m.terminalConfigured ? 'Terminal unavailable' : m.status),
    }))
  if (fleet?.includeHost && (!deploy || !tenant || tenant === 'default')) machines.unshift({
    value: '__host__', name: 'control plane', disabled: !fleet.hostDeployable || (deploy && (project?.stack || stack).startsWith('docker')),
    label: fleet.hostDeployable ? 'Control plane · local' : 'Control plane · Agent required',
  })
  const mentioned = machines.filter(m => plan.text.replace(plan.repo || '', '').toLowerCase().endsWith(' ' + m.name.toLowerCase()))
  const target = choice ?? (mentioned.length === 1 ? mentioned[0].value : undefined)
  const machine = machines.find(m => m.value === target)
  const machineId = target === '__host__' ? '' : target
  const moving = project && (project.machineId || '') !== machineId
  const ready = !error && machine && !machine.disabled && (!deploy || (project || (repoPattern.test(url) && branch.trim())))
  const locked = running || !!result

  async function run() {
    if (!machine || !ready || locked) return
    setRunning(true)
    setFailure('')
    setOutput('')
    try {
      let summary = taskLabel(plan.task) + ' · ' + machine.name
      if (plan.task === 'deploy') {
        const post = async (path: string, body: object, method = 'POST') => {
          const response = await fetch('/api/projects' + path, {
            method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
          })
          const data = await response.json()
          if (!response.ok) throw Error(data.error || 'Deployment request failed')
          return data
        }
        let data
        if (!project) {
          data = await post('', { name: url.replace(/\/$/, '').split('/').pop()?.replace(/\.git$/i, ''), repoUrl: url,
            branch: branch.trim(), stack, machineId, autoDeploy: true })
        } else {
          if (moving) data = await post('', { projectId: project.id, machineId }, 'PATCH')
          if (!data?.deployment) data = await post('/action', { projectId: project.id, action: 'deploy' })
        }
        if (!data?.deployment?.id) throw Error('Queue status unknown. Check History before retrying.')
        summary = 'Queued ' + (project?.name || url) + ' on ' + machine.name + ' · ' + data.deployment.id
      } else {
        await runRecipe(plan.task, machine.value, setOutput)
        summary += ' · Command completed'
      }
      setResult(summary)
      report(summary)
    } catch (e) {
      setFailedTarget(machine.value)
      setFailure(e instanceof Error ? e.message : 'Could not run task')
    } finally { setRunning(false) }
  }

  return <Modal open title={taskLabel(plan.task)} onCancel={close} closable={!running} keyboard={!running}
    mask={{ closable: false }} footer={result ? <Button type="primary" onClick={close}>Done</Button> : undefined}
    cancelButtonProps={{ disabled: running }} confirmLoading={running} okButtonProps={{ disabled: !ready }}
    okText={deploy ? 'Queue deployment' : 'Run on machine'} onOk={run}>
    <Flex vertical gap={12} style={{ paddingBlock: 12 }}>
      {deploy && <>
        <Select aria-label="Project" value={project?.id || ''} disabled={locked}
          onChange={id => { setSelected(id); select(undefined); if (!id) setUrl('') }}
          options={[{ value: '', label: 'New GitHub project' }, ...available.map(p => ({ value: p.id, label: p.name }))]} />
        {project ? <Typography.Text>{project.repoUrl} · {project.branch || 'main'}</Typography.Text> : <>
          <Input aria-label="GitHub repository" disabled={locked} placeholder="https://github.com/owner/repo"
            value={url} onChange={e => setUrl(e.target.value.trim())} />
          <Input aria-label="Branch" disabled={locked} addonBefore="Branch" value={branch} onChange={e => setBranch(e.target.value)} />
          <Radio.Group optionType="button" buttonStyle="solid" disabled={locked}
            value={stack === 'docker' ? 'docker' : 'vm'} onChange={e => setStack(e.target.value === 'docker' ? 'docker' : 'node')}
            options={[{ value: 'vm', label: 'Directly on VM' }, { value: 'docker', label: 'Docker container' }]} />
          {stack === 'docker' ? <Typography.Text>Build from the repository Dockerfile.</Typography.Text> : <Select aria-label="Stack"  disabled={locked} value={stack} onChange={setStack}
            options={['node', 'nextjs-standalone', 'frontend-static', 'static', 'python', 'go'].map(value => ({ value, label: value }))} />}
          {stack === 'nextjs-standalone' && <Alert type="warning" title="This stack runs Prisma db push, which can change your database schema." />}
        </>}
      </>}
      <Select aria-label="Target machine" placeholder="Choose target machine" loading={!fleet && !error}
        disabled={locked} value={machine?.value} onChange={select} options={machines} />
      {error && <Button onClick={reload}>Retry loading machines</Button>}
      {fleet && !error && !machines.some(m => !m.disabled) &&
        <Alert type="info" title={deploy ? 'Connect a deployment machine in Resources.' : 'No available Linux target. Connect a machine and configure its SSH alias in NANOVERCEL_TERMINAL_SSH.'} />}
      <Typography.Text type="secondary">{recipe?.detail || 'Only deploy trusted repositories. Remote builds wait for the agent and require Git access on the target.'}</Typography.Text>
      {recipe && <>
        <Typography.Text type="secondary">Linux only. Remote tasks need configured SSH. Setup and cleanup require root or non-interactive sudo.</Typography.Text>
        <details><summary>Review commands</summary><pre style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{recipe.command}</pre></details>
      </>}
      {deploy && moving && machine && <Alert type="warning" title="This changes the project’s deployment target and may cancel pending builds." />}
      {failure && <Alert type="error" title={failure} />}
      {failure && <Button onClick={() => troubleshoot(failedTarget,
        [taskLabel(plan.task) + ' failed', failure, output.slice(-3000)].join('\n'))}>
        Diagnose in chat
      </Button>}
      {output && <pre style={{ maxHeight: 200, overflow: 'auto', whiteSpace: 'pre-wrap' }}>{output}</pre>}
      {result && <Alert type="success" title={result} />}
    </Flex>
  </Modal>
}
