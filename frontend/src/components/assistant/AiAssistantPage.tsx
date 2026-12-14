import { AssistantMark } from './AssistantMark'
import { nanoGuide } from '../../nanoGuide'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { Button, Dropdown, Input, Modal, Select, message } from 'antd'
import { ArrowUpOutlined, CloseOutlined, CloudServerOutlined, CopyOutlined, DeleteOutlined, ExpandOutlined, CompressOutlined, GithubOutlined, HeartOutlined, SettingOutlined, StopFilled, ThunderboltOutlined, ToolOutlined } from '@ant-design/icons'
import { gsap } from 'gsap'
import { MachineReview, type RequestPlan } from '../machines/MachineReview'
import { matchMachine, parseTasks, runRecipe, taskLabel, recipes, type Task } from '../../machineTasks'
import type { AIAction, ChatMessage, MetricsPayload } from '../../types'
import './assistant.css'
import { useFleet } from '../../useFleet'
import { diagnose, openRouterModel, readAssistantStream, scrubLog } from '../../assistantStream'

const Markdown = lazy(() => import('./AssistantMarkdown'))

// Local and JSON answers arrive in one piece. Keep playback short even for long replies.
async function reveal(text: string, signal: AbortSignal, update: (value: string) => void) {
  signal.throwIfAborted()
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const chars = Array.from(text)
  const step = Math.max(12, Math.ceil(chars.length / 28))
  for (let i = step; i < chars.length; i += step) {
    update(chars.slice(0, i).join(''))
    await new Promise(resolve => setTimeout(resolve, 28))
    signal.throwIfAborted()
  }
}

function Answer({ text }: { text: string }) {
  return <Suspense fallback={<div className="nv-ai-text">{text}</div>}>
    <Markdown text={text} />
  </Suspense>
}

type Props = {
  admin: boolean
  metricsPayload: MetricsPayload
  onRefresh: () => void
  onClose: () => void
  account: string
}

const tasks = ['deploy', ...Object.keys(recipes)] as Task[]
const shortcuts = [
  { task: 'deploy', title: 'Deploy a repo', icon: GithubOutlined },
  { task: 'health', title: 'Check health', icon: HeartOutlined },
  { task: 'docker', title: 'Set up Docker', icon: CloudServerOutlined },
  { task: 'cache', title: 'Clean cache', icon: ToolOutlined },
] as const

function animate(node: HTMLElement | null, build: (node: HTMLElement) => void) {
  if (!node) return
  const motion = gsap.matchMedia()
  motion.add('(prefers-reduced-motion: no-preference)', () => build(node))
  return () => { motion.revert() }
}

const enter = (node: HTMLElement | null) => animate(node, el => {
  gsap.from(el, { y: 18, opacity: 0, duration: .28, ease: 'power3.out', clearProps: 'transform,opacity' })
})
const welcome = (node: HTMLElement | null) => animate(node, el => {
  gsap.from(el.querySelectorAll('h2, p, button'), { y: 12, opacity: 0, stagger: .045, duration: .35, clearProps: 'transform,opacity' })
  gsap.from(el.querySelector('.nv-ai-art'), { scale: .6, duration: .62, ease: 'back.out(1.7)' })
  gsap.to(el.querySelectorAll('.nv-ai-loop'), { rotation: '+=360', transformOrigin: '50% 50%', duration: 20, repeat: -1, ease: 'none' })
  gsap.to(el.querySelector('.nv-ai-star'), { scale: .78, transformOrigin: '50% 50%', duration: 1.7, yoyo: true, repeat: -1, ease: 'sine.inOut' })
})
const thinking = (node: HTMLElement | null) => animate(node, el => {
  gsap.to(el.children, { y: -5, duration: .35, stagger: .12, yoyo: true, repeat: -1, ease: 'sine.inOut' })
})

function ProviderSettings({ config, close, refresh }: {
  config: NonNullable<MetricsPayload['groqAi']>
  close: () => void
  refresh: () => void
}) {
  const [provider, setProvider] = useState(config.provider || 'groq')
  const [model, setModel] = useState(config.model || '')
  const [apiKey, setKey] = useState('')
  const [models, setModels] = useState<string[]>([])
  const [saving, setSaving] = useState(false)
  const [loading, setLoading] = useState(false)
  const saved = config.keySet && provider === (config.provider || 'groq')
  useEffect(() => {
    if (!saved && !apiKey.trim() && provider !== 'openrouter' && provider !== 'gemini') return
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      setLoading(true)
      try {
        const res = await fetch('/api/ai/models', { method: 'POST', signal: controller.signal,
          headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ provider, apiKey: apiKey.trim() }) })
        const data = await res.json()
        if (controller.signal.aborted) return
        if (!res.ok || !data.models?.length) throw Error()
        setModels(data.models)
        setModel(current => data.models.includes(current) ? current : data.models[0])
      } catch {
        if (!controller.signal.aborted) message.error('Could not load models. Check the provider and key.')
      } finally { if (!controller.signal.aborted) setLoading(false) }
    }, 400)
    return () => { clearTimeout(timer); controller.abort() }
  }, [provider, apiKey, saved])

  async function save() {
    setSaving(true)
    try {
      const res = await fetch('/api/ai/config', { method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider, apiKey: apiKey.trim(), model }) })
      if (!res.ok) throw Error((await res.json()).error || 'Could not save settings')
      close()
      refresh()
      message.success('AI settings saved')
    } catch (e) { message.error(e instanceof Error ? e.message : 'Could not save settings') }
    finally { setSaving(false) }
  }

  return <Modal open title="AI settings" onCancel={close} onOk={save} okText="Save settings"
    confirmLoading={saving} okButtonProps={{ disabled: loading || !model || (!saved && !apiKey.trim() && provider !== 'openrouter' && provider !== 'gemini') }}>
    <div className="nv-ai-settings">
      <label htmlFor="ai-provider">Provider</label>
      <Select id="ai-provider" value={provider} onChange={value => {
        setProvider(value); setModels([]); setKey(''); setModel(value === 'openrouter' ? openRouterModel : ''); setLoading(false)
      }} options={['OpenRouter', 'Gemini', 'Groq', 'APInex', 'OpenCode', 'OpenAI', 'Anthropic'].map(label => ({ value: label.toLowerCase(), label }))} />
      {provider === 'gemini' ? <div>
        Gemini credentials are configured on the server, not in this form.
        Set <code>GEMINI_API_KEY</code> on the Gemini service and use the same
        <code> NANOVERCEL_GEMINI_TOKEN</code> in both services. Start Gemini and
        restart NanoVercel before saving.
      </div> : <><label htmlFor="ai-key">API key</label>
      <Input.Password id="ai-key" autoComplete="new-password" placeholder={saved ? 'Keep saved key' : 'Enter API key'}
        value={apiKey} onChange={e => { setKey(e.target.value); setModels([]); setModel(provider === 'openrouter' ? openRouterModel : ''); setLoading(false) }} /></>}
      <label htmlFor="ai-model">Model</label>
      <Select id="ai-model" showSearch loading={loading} value={model || undefined}
        placeholder={provider === 'gemini' ? 'Server-configured model' : 'Enter a key to load models'}
        onChange={setModel} options={models.map(value => ({ value }))} />
    </div>
  </Modal>
}

export function AiAssistantPage({ admin, metricsPayload, onRefresh, onClose, account }: Props) {
  const config = metricsPayload.groqAi || {}
  const { fleet, error: fleetError, reload } = useFleet(true)
  const [target, setTarget] = useState<string>()
  const [partial, setPartial] = useState('')
  const machines = (fleet?.machines || []).map(m => ({ value: m.id, label: m.name + ' · ' + m.status }))
  if (fleet?.includeHost) machines.unshift({ value: '__host__', label: 'Control plane' })
  const machine = machines.find(m => m.value === target)
  const [expanded, setExpanded] = useState(false)
  const [settings, setSettings] = useState(false)
  const [plan, setPlan] = useState<RequestPlan>()
  const [prompt, setPrompt] = useState('')
  const [loading, setLoading] = useState(false)
  const [modal, context] = Modal.useModal()
  const request = useRef<AbortController | null>(null)
  const scroll = useRef<HTMLDivElement>(null)
  const panel = useRef<HTMLElement>(null)
  const historyKey = 'nv-chat:' + account
  const [messages, setMessages] = useState<ChatMessage[]>(() => {
    try {
      const items = JSON.parse(sessionStorage.getItem(historyKey) || '[]')
      return Array.isArray(items) ? items : []
    } catch { return [] }
  })
  const [restored, setRestored] = useState(messages.length)
  const choosingHealth = messages.at(-1)?.healthStep === 'choose'
  const choices = (fleet?.machines || []).map(m => ({
    name: m.name, value: m.id, reason: m.status !== 'connected' ? m.status : !m.terminalConfigured ? 'Terminal unavailable' : '',
  }))
  if (fleet?.includeHost) choices.unshift({ name: 'Control plane', value: '__host__', reason: fleet.hostDeployable ? '' : 'Agent required' })
  useEffect(() => {
    try { sessionStorage.setItem(historyKey, JSON.stringify(messages.slice(-30))) } catch { /* Storage unavailable */ }
  }, [historyKey, messages])

  useEffect(() => {
    if (scroll.current) scroll.current.scrollTop = scroll.current.scrollHeight
  }, [messages, loading, partial, choices.length])

  useEffect(() => {
    const viewport = window.visualViewport
    const resize = () => {
      panel.current?.style.setProperty('--ai-height', (viewport?.height || window.innerHeight) + 'px')
      panel.current?.style.setProperty('--ai-top', (viewport?.offsetTop || 0) + 'px')
    }
    resize()
    viewport?.addEventListener('resize', resize)
    viewport?.addEventListener('scroll', resize)
    return () => {
      request.current?.abort()
      viewport?.removeEventListener('resize', resize)
      viewport?.removeEventListener('scroll', resize)
    }
  }, [])

  function reply(text: string, actions?: AIAction[], model = 'NanoVercel', reasoningTokens?: number) {
    setMessages(prev => [...prev, { role: 'assistant', text, actions, model, reasoningTokens, machineId: target, machineName: machine?.label }])
  }

  function askHealth(text = 'Which machine should I check? Choose below or type its name.') {
    setMessages(prev => [...prev, { role: 'assistant', text, healthStep: 'choose' }])
  }

  async function checkHealth(id: string | undefined, answer: string) {
    if (loading) return
    const selected = choices.find(m => m.value === id)
    setMessages(prev => [...prev, { role: 'user', text: answer, machineId: id }])
    if (!selected || selected.reason || fleetError) {
      askHealth('I couldn’t match that to one available machine. Choose a machine below or type cancel.')
      return
    }
    setTarget(selected.value)
    const controller = new AbortController()
    request.current = controller
    setLoading(true)
    let output = ''
    let status = 'Health check complete.'
    setPartial('Checking ' + selected.name + '…')
    try {
      await runRecipe('health', selected.value, value => {
        output = scrubLog(value)
        setPartial('Checking ' + selected.name + '…\n' + output)
      }, controller.signal)
    } catch (error) {
      status = controller.signal.aborted ? 'Health check stopped.' :
        error instanceof Error ? scrubLog(error.message) : 'Health check failed.'
    } finally {
      setPartial('')
      setLoading(false)
      setMessages(prev => [...prev, { role: 'assistant', machineId: selected.value, machineName: selected.name,
        healthStep: 'result', text: [status, output].filter(Boolean).join('\n') }])
    }
  }

  function runAction(act: AIAction, text: string, machineId?: string) {
    const task = act.action
    if (task === 'health') return askHealth()
    if (task === 'deploy' || Object.hasOwn(recipes, task)) {
      setPlan({ task: task as Task, text, repo: act.repoUrl, machineId })
      return
    }
    if (['deploy_project', 'create_and_deploy_project', 'cleanup_storage'].includes(task)) {
      setPlan({ task: task === 'cleanup_storage' ? 'cache' : 'deploy', text, repo: act.repoUrl, projectId: act.projectId, machineId })
      return
    }
    if (!admin) return reply('This action requires the administrator.')
    modal.confirm({
      title: 'Review action', content: task + ' on ' + (act.projectId || 'the control plane'), okText: 'Run action',
      async onOk() {
        try {
          const res = await fetch('/api/ai/autofix', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(act) })
          const data = await res.json()
          reply(res.ok ? data.message || 'Action completed' : data.error || 'Action failed')
          if (res.ok) onRefresh()
        } catch { reply('Could not confirm the action. Check its status before retrying.') }
      },
    })
  }

  async function send(question = prompt) {
    const text = scrubLog(question.trim())
    if (!text || loading) return
    const parsed = parseTasks(text)
    if (choosingHealth) {
      setPrompt('')
      if (/^cancel$/i.test(text)) {
        setMessages(prev => [...prev, { role: 'user', text }])
        return reply('Health check cancelled.')
      }
      return checkHealth(matchMachine(text, choices), text)
    }
    const guidance = nanoGuide(text, metricsPayload, fleetError ? undefined : fleet?.machines, target)
    if (!guidance && parsed.tasks.length === 1 && parsed.tasks[0] === 'health' && !diagnose(text)) {
      setPrompt('')
      setMessages(prev => [...prev, { role: 'user', text }])
      return askHealth()
    }
    if (!guidance && target && !machine) return message.warning('Select an available machine.')
    setMessages(prev => [...prev, { role: 'user', text, machineId: target, local: !!guidance }])
    setPrompt('')
    const issue = diagnose(text)
    if (!guidance && issue && !config.keySet) {
      reply(issue.text, [{ action: issue.task, label: taskLabel(issue.task as Task) }])
      return
    }
    if (!guidance && !issue && parsed.tasks.length) {
      reply('Choose a task to review its target and changes before running it.',
        parsed.tasks.map(task => ({ action: task, repoUrl: parsed.repo, label: taskLabel(task) })))
      return
    }
    if (!guidance && !config.keySet) {
      reply('I don’t have a built-in answer for that yet. Try “What is NanoVercel?”, “Show my projects” or “How do I deploy?”. An administrator can connect a provider for open-ended questions.')
      return
    }
    const controller = new AbortController()
    request.current = controller
    setLoading(true)
    try {
      if (guidance) {
        await reveal(guidance, controller.signal, setPartial)
        setMessages(prev => [...prev, { role: 'assistant', text: guidance, machineId: target,
          machineName: machine?.label, model: 'NanoVercel · Built-in', local: true }])
        return
      }
      const res = await fetch('/api/ai/chat', { method: 'POST', signal: controller.signal,
        headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ prompt: text, machineId: target,
          history: messages.filter(m => !m.local && !m.healthStep && m.machineId === target).slice(-6).map(m => ({ role: m.role, content: scrubLog(m.text.slice(0, 3000)) })),
        }) })
      if (res.ok && res.headers.get('content-type')?.includes('application/x-ndjson')) {
        const data = await readAssistantStream(res, setPartial)
        reply(data.answer, data.actions, config.model || 'OpenRouter', data.reasoningTokens)
        return
      }
      const data = await res.json()
      if (!res.ok) throw Error(data.error || 'AI request failed')
      await reveal(data.answer || '', controller.signal, setPartial)
      reply(data.answer || '', data.actions, data.model)
    } catch (e) {
      if (!controller.signal.aborted) reply(e instanceof Error ? e.message : 'Could not reach the AI provider.')
      setPrompt(current => current || text)
    } finally { setPartial(''); setLoading(false) }
  }

  function openTask(task: Task) {
    if (task === 'health') return askHealth()
    setPlan({ task, text: prompt, repo: parseTasks(prompt).repo, machineId: target })
  }

  return <>
    {context}
    {plan && <MachineReview plan={plan} projects={metricsPayload.projects || []} close={() => setPlan(undefined)}
      troubleshoot={(id, log) => {
        setTarget(id)
        setPrompt(scrubLog(log))
        setPlan(undefined)
        message.info('Check the error text for secrets before sending.')
      }}
      report={text => { reply(text); onRefresh() }} />}
    {admin && settings && <ProviderSettings config={config} close={() => setSettings(false)} refresh={onRefresh} />}
    <div className="nv-ai-shade" onClick={onClose} />
    <section ref={panel} className={'nv-ai' + (expanded ? ' nv-ai-wide' : '')}
      role="dialog" aria-label="NanoVercel AI" aria-modal="true"
      onKeyDown={e => { if (e.key === 'Escape' && !e.defaultPrevented && !plan && !settings) onClose() }}>
      <div className="nv-ai-frame" ref={enter}>
        <header>
          <span className="nv-ai-logo"><AssistantMark /></span>
          <div className="nv-ai-name"><strong>NanoVercel AI</strong>
            {admin && <button type="button" onClick={() => setSettings(true)}>
              {config.keySet ? config.model || config.provider || 'AI connected' : 'Connect AI provider ↗'}
            </button>}
          </div>
          {admin && <Button type="text" title="AI settings" aria-label="AI settings" icon={<SettingOutlined />} onClick={() => setSettings(true)} />}
          {!!messages.length && <Button type="text" disabled={loading} title="Clear chat" aria-label="Clear chat" icon={<DeleteOutlined />}
            onClick={() => modal.confirm({ title: 'Clear this conversation?', content: 'This removes the messages saved in this tab.',
              okText: 'Clear chat', okButtonProps: { danger: true }, onOk: () => { setRestored(0); setMessages([]) } })} />}
          <Button type="text" className="nv-ai-expand" aria-label={expanded ? 'Collapse chat' : 'Expand chat'}
            icon={expanded ? <CompressOutlined /> : <ExpandOutlined />} onClick={() => setExpanded(v => !v)} />
          <Button type="text" aria-label="Close assistant" autoFocus icon={<CloseOutlined />} onClick={onClose} />
        </header>
        <div className="nv-ai-scroll" ref={scroll} role="log" aria-label="Conversation" aria-live="polite">
          {!messages.length && <div className="nv-ai-welcome" ref={welcome}>
            <svg aria-hidden="true" className="nv-ai-art" viewBox="0 0 160 116">
              <defs><linearGradient id="ai-spectrum" x2="1" y2="1">
                <stop stopColor="#54e6ff"/><stop offset=".48" stopColor="#8675ff"/><stop offset="1" stopColor="#e898ff"/>
              </linearGradient></defs>
              {[0, 60, 120].map(angle => <g key={angle} transform={`rotate(${angle} 80 58)`}>
                <g className="nv-ai-loop">
                  <ellipse cx="80" cy="58" rx="52" ry="26" fill="none" stroke="url(#ai-spectrum)" opacity=".7" />
                  <circle cx="132" cy="58" r="3.2" fill="url(#ai-spectrum)" />
                </g>
              </g>)}
              <image className="nv-ai-star" href="/favicon.svg" x="59" y="37" width="42" height="42" />
            </svg>
            <h2>Ask NanoVercel</h2>
            <p>Explore your workspace or learn how to deploy. Built-in answers work without an API key.</p>
            <div className="nv-guide-questions">
              {['What is NanoVercel?', 'Show my projects', 'What failed?', 'Show my machines'].map(q =>
                <button type="button" key={q} onClick={() => void send(q)}>{q}</button>)}
            </div>
            <div className="nv-ai-shortcuts">{shortcuts.map(({ task, title, icon: Icon }) =>
              <button type="button" key={task} onClick={() => openTask(task)}><Icon />{title}</button>)}</div>
          </div>}
          {messages.map((m, i) => <article key={i} className={'nv-ai-message nv-ai-' + m.role}
            ref={i >= restored ? enter : undefined}>
            {m.role === 'assistant' && <div className="nv-ai-meta">
              <strong>{m.model || 'NanoVercel'}</strong>
              <Button size="small" type="text" aria-label="Copy response" icon={<CopyOutlined />} onClick={async () => {
                try { await navigator.clipboard.writeText(m.text); message.success('Copied') }
                catch { message.error('Select the text to copy it manually.') }
              }} />
            </div>}
            {m.machineName && <small>{m.machineName}</small>}
            {m.role === 'assistant' && !m.healthStep ? <Answer text={m.text} /> : <div className="nv-ai-text">{m.text}</div>}
            {m.reasoningTokens != null && <small>Reasoning tokens: {m.reasoningTokens}</small>}
            {choosingHealth && i === messages.length - 1 && <div className="nv-health-options">
              {fleetError ? <Button onClick={reload}>Retry loading machines</Button> :
                !fleet ? 'Loading machines…' : !choices.length ? 'No machines available.' :
                choices.map(m => <Button key={m.value} disabled={!!m.reason}
                  onClick={() => void checkHealth(m.value, m.name)}>
                  {m.name}{choices.some(other => other !== m && other.name === m.name) && ' · ' + m.value}
                  {m.reason && ' · ' + m.reason}
                </Button>)}
              <Button type="text" onClick={() => reply('Health check cancelled.')}>Cancel</Button>
            </div>}
            {m.actions?.map((a, j) => <Button key={j} disabled={loading || choosingHealth} icon={<ThunderboltOutlined />} onClick={() => runAction(a, messages[i - 1]?.text || '', m.machineId)}>
              {a.label || a.action}
            </Button>)}
          </article>)}
          {partial ? <article className="nv-ai-message nv-ai-assistant" aria-busy="true"><Answer text={partial} /></article> :
            loading && <div className="nv-ai-dots" role="status" aria-label="Thinking" ref={thinking}><i/><i/><i/></div>}
        </div>
        <footer>
          {choosingHealth ? null : fleetError ? <Button onClick={reload}>Retry loading machines</Button> :
            <Select allowClear showSearch optionFilterProp="label" aria-label="Chat target" disabled={loading}
              style={{ width: '100%', marginBottom: 8 }} value={target} onChange={setTarget} options={machines}
              placeholder="Choose a machine for diagnosis" loading={!fleet} />}
          <div className="nv-ai-compose">
            <Input.TextArea aria-label="Message NanoVercel AI" autoSize={{ minRows: 1, maxRows: 4 }}
              placeholder={choosingHealth ? 'Type a machine name or cancel' : 'Paste an error, ask a question or share a GitHub link...'} variant="borderless"
              value={prompt} onChange={e => setPrompt(e.target.value)}
              onPressEnter={e => {
                if (!e.shiftKey && !e.nativeEvent.isComposing && !window.matchMedia('(pointer: coarse)').matches) {
                  e.preventDefault()
                  void send()
                }
              }} />
            <div className="nv-ai-actions">
              <Dropdown trigger={['click']} placement="topLeft" menu={{
                items: tasks.map(key => ({ key, label: taskLabel(key) })),
                onClick: ({key}) => openTask(key as Task),
              }}>
                <Button type="text" disabled={loading || choosingHealth} icon={<ThunderboltOutlined />}>Machine tasks</Button>
              </Dropdown>
              {loading ? <Button aria-label="Stop response" icon={<StopFilled />} onClick={() => request.current?.abort()} /> :
                <Button type="primary" aria-label="Send message" disabled={!prompt.trim()} icon={<ArrowUpOutlined />} onClick={() => void send()} />}
            </div>
          </div>
          <small>Review changes before running. Keep secrets out of chat.</small>
        </footer>
      </div>
    </section>
  </>
}
