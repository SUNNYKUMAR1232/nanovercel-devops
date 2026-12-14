import { useEffect, useMemo, useRef, useState } from 'react'
import { Badge, Button, Modal, Popover, Typography, notification, theme } from 'antd'
import { CheckOutlined, ClearOutlined, CloseOutlined } from '@ant-design/icons'
import './projectAlerts.css'
import { gsap } from 'gsap'
import { ArrowRightOutlined, BellOutlined, CheckCircleFilled, CloseCircleFilled, LinkOutlined, WarningFilled } from '@ant-design/icons'
import type { MetricsPayload } from '../../types'

type Event = {
  id: string
  project: string
  title: string
  time: string
  detail: string
  liveUrl?: string
  commit?: string
  type: 'success' | 'error' | 'warning'
  target: 'history' | 'projects'
}

function projectEvents(metrics: MetricsPayload) {
  const projects = new Map(metrics.projects?.filter(p => !p.deletedAt).map(p => [p.id, p]))
  const events: Event[] = []
  for (const d of metrics.deployments ?? []) {
    if (d.machineAction) continue
    const project = projects.get(d.projectId)
    const name = project?.name
    if (!name || !['ready', 'success', 'failed', 'error'].includes(d.status)) continue
    const failed = d.status === 'failed' || d.status === 'error'
    events.push({
      id: 'deploy-' + d.id, time: d.finishedAt || d.startedAt, target: 'history',
      project: name, title: failed ? 'Deployment failed' : 'Deployment ready',
      type: failed ? 'error' : 'success',
      detail: failed ? 'Check the build logs in deployment history.' : project?.publicUrl ? 'Live URL is ready.' : 'Deployment is ready.',
      liveUrl: !failed ? project?.publicUrl : undefined,
      commit: d.commit,
    })
  }
  for (const i of metrics.incidents ?? []) {
    const name = projects.get(i.projectId)?.name
    if (!name) continue
    events.push({
      id: 'incident-' + i.projectId + '-' + i.timestamp, time: i.timestamp, target: 'projects',
      type: 'warning', project: name, title: 'Health check failed', detail: [i.message, i.action].filter(Boolean).join(' · '),
    })
  }
  const unique = new Map<string, Event>()
  for (const event of events.sort((a, b) => Date.parse(b.time) - Date.parse(a.time))) {
    if (!unique.has(event.id)) unique.set(event.id, event)
  }
  return Array.from(unique.values()).slice(0, 30)
}

function motionAllowed() {
  return !window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

function animateTitle(node: HTMLSpanElement | null) {
  if (!node || !motionAllowed()) return
  const tween = gsap.from(node, { y: 7, opacity: 0, duration: 0.32, ease: 'power2.out' })
  return () => { tween.revert() }
}

function animateRow(node: HTMLElement | null) {
  if (!node || !motionAllowed()) return
  const index = Number(node.dataset.index)
  const timeline = gsap.timeline({ delay: Math.min(index, 5) * 0.055 })
  timeline.from(node, { x: 20, opacity: 0, duration: 0.32, ease: 'power2.out' })
    .from(node.querySelector('.nv-event-icon'), { scale: 0.45, duration: 0.36, ease: 'back.out(2)' }, 0.06)
  return () => { timeline.revert() }
}

type Inbox = { read: string[]; hidden: string[] }

export function ProjectAlerts({ scope, metrics, navigate }: { scope: string; metrics: MetricsPayload; navigate: (page: string) => void }) {
  const bell = useRef<HTMLSpanElement>(null)
  const compactQuery = useMemo(() => window.matchMedia('(max-width: 600px), (max-height: 480px)'), [])
  const [compact, setCompact] = useState(compactQuery.matches)
  useEffect(() => {
    const resize = () => setCompact(compactQuery.matches)
    compactQuery.addEventListener('change', resize)
    return () => compactQuery.removeEventListener('change', resize)
  }, [compactQuery])
  const { token } = theme.useToken()
  const styles = {
    success: { color: token.colorSuccess, background: token.colorSuccessBg, icon: CheckCircleFilled },
    error: { color: token.colorError, background: token.colorErrorBg, icon: CloseCircleFilled },
    warning: { color: token.colorWarning, background: token.colorWarningBg, icon: WarningFilled },
  }
  const events = useMemo(() => projectEvents(metrics), [metrics])
  const previous = useRef<Set<string> | null>(null)
  const storageKey = 'nv-inbox-v1:' + scope
  const [inbox, setInbox] = useState<Inbox>(() => {
    try {
      const saved = JSON.parse(localStorage.getItem(storageKey) || 'null')
      if (Array.isArray(saved?.read) && Array.isArray(saved?.hidden)) return saved
    } catch { /* Start with an empty inbox preference list. */ }
    return { read: [], hidden: [] }
  })
  const [issuesOnly, setIssuesOnly] = useState(false)
  const [undo, setUndo] = useState<string[]>([])
  const visible = events.filter(e => !inbox.hidden.includes(e.id))
  const [open, setOpen] = useState(false)
  const [api, context] = notification.useNotification({ maxCount: 3 })
  const unread = visible.filter(e => !inbox.read.includes(e.id)).length

  useEffect(() => {
    const known = previous.current
    previous.current = new Set(events.map(e => e.id))
    if (!known) return
    const incoming = events.filter(e => !known.has(e.id) && !inbox.hidden.includes(e.id) && !inbox.read.includes(e.id))
    if (!incoming.length) return
    const ring = bell.current && motionAllowed() ? gsap.fromTo(bell.current,
      { rotation: 0, transformOrigin: '50% 15%' },
      { keyframes: { rotation: [0, -22, 19, -12, 7, 0], easeEach: 'sine.inOut' }, duration: 0.65 },
    ) : null
    for (const event of incoming.slice(0, 3).reverse()) {
      const failed = event.type === 'error'
      api[event.type]({ key: event.id, className: 'nv-deployment-toast', title: <span ref={animateTitle} className="nv-toast-title">{event.title}</span>,
        description: <div className="nv-toast-copy"><strong>{event.project}</strong><span>{event.detail}</span>{event.liveUrl && <a href={event.liveUrl} target="_blank" rel="noreferrer">{event.liveUrl} <ArrowRightOutlined /></a>}{event.commit && <small>Commit {event.commit.slice(0, 8)}</small>}</div>,
        btn: failed ? <Button size="small" type="link" onClick={() => { api.destroy(event.id); navigate('history') }}>View build log <ArrowRightOutlined /></Button> : undefined,
        placement: compact ? 'top' : 'bottomRight', duration: failed ? 0 : 5 })
    }
    return () => { ring?.revert() }
  }, [events, api, inbox])

  function update(changes: Partial<Inbox>) {
    setInbox((current) => {
      const value = { ...current, ...changes }
      try { localStorage.setItem(storageKey, JSON.stringify(value)) } catch { /* Session only */ }
      return value
    })
  }

  function dismiss(ids: string[]) {
    setUndo(ids)
    update({ hidden: Array.from(new Set([...inbox.hidden, ...ids])).slice(-500) })
    ids.forEach(id => api.destroy(id))
  }

  const issues = visible.filter(e => e.type !== 'success')
  const rows = issuesOnly ? issues : visible
  const content = (
    <section className="nv-inbox" aria-label="Project notifications" style={{ color: token.colorText, borderColor: token.colorBorderSecondary }}>
      <header className="nv-inbox-header">
        <div className="nv-inbox-title"><span className="nv-inbox-title-icon"><BellOutlined /></span><div><strong>Notifications</strong><Typography.Text type="secondary">Deployment activity & health</Typography.Text></div></div>
        <div className="nv-inbox-header-actions"><Badge count={unread} showZero size="small" /><Button type="text" size="small" disabled={!unread} title="Read notifications stay in All until cleared" icon={!compact && <CheckOutlined />}
          onClick={() => update({ read: Array.from(new Set([...inbox.read, ...visible.map(e => e.id)])).slice(-500) })}>Mark all read</Button>
        {compact && <Button type="text" aria-label="Close notifications" icon={<CloseOutlined />} onClick={() => setOpen(false)} />}</div>
      </header>
      <div className="nv-inbox-tabs" style={{ background: token.colorFillTertiary }}>
        {[false, true].map(filter => <button key={String(filter)} aria-pressed={filter === issuesOnly}
          style={{ color: filter === issuesOnly ? token.colorText : token.colorTextSecondary,
            background: filter === issuesOnly ? token.colorBgElevated : undefined }}
          onClick={() => setIssuesOnly(filter)}>
          {filter ? 'Issues' : 'All'} <span>{filter ? issues.length : visible.length}</span>
        </button>)}
      </div>
      <div className="nv-inbox-list" key={String(issuesOnly)}>
        {!rows.length && <div className="nv-inbox-empty">
          <CheckCircleFilled style={{ color: token.colorSuccess, fontSize: 26 }} />
          <strong>{issuesOnly ? 'No issues to review' : 'All caught up'}</strong>
          <Typography.Text type="secondary">{issuesOnly ? 'Failed deployments and health checks appear here.' : 'New project alerts will appear here.'}</Typography.Text>
        </div>}
        {rows.map((event, index) => {
          const { icon: Icon, color, background } = styles[event.type]
          const date = new Date(event.time)
          const timestamp = date.toDateString() === new Date().toDateString()
            ? date.toLocaleTimeString(undefined, {hour:'numeric', minute:'2-digit'})
            : date.toLocaleDateString(undefined, {month:'short', day:'numeric'})
          const fresh = !inbox.read.includes(event.id)
          return <article key={event.id} data-index={index} ref={animateRow}
            style={{ borderColor: token.colorBorderSecondary, background: fresh ? token.colorFillQuaternary : undefined }}>
            <button className="nv-inbox-item" title={event.project + ' · ' + date.toLocaleString()}
              aria-label={`${fresh ? 'Unread, ' : ''}${event.title}, ${event.project}, ${date.toLocaleString()}. Open ${event.target}`} onClick={() => {
              update({read: [...inbox.read, event.id].slice(-500)})
              setOpen(false)
              navigate(event.target)
            }}>
              <span className="nv-event-icon" style={{color, background}}><Icon />
                {fresh && <i style={{background:token.colorPrimary, borderColor:token.colorBgElevated}} />}
              </span>
              <span className="nv-inbox-copy">
                <span className="nv-inbox-heading">
                  <strong>{event.title}</strong>
                  <time style={{color:token.colorTextSecondary}}>{timestamp}</time>
                </span>
                <span className="nv-inbox-project" style={{color:token.colorTextSecondary}}>{event.project}</span>
                {event.detail && <span className="nv-inbox-detail" title={event.detail}>{event.detail}</span>}
                {event.liveUrl && <a className="nv-inbox-live" href={event.liveUrl} target="_blank" rel="noreferrer" onClick={(click) => click.stopPropagation()}><LinkOutlined /> {event.liveUrl}</a>}
                {event.commit && <span className="nv-inbox-commit">Commit {event.commit.slice(0, 8)}</span>}
                <span className="nv-inbox-link" style={{color:token.colorPrimaryText}}>
                  {event.target === 'history' ? 'View history' : 'View projects'} <ArrowRightOutlined />
                </span>
              </span>
            </button>
            <Button type="text" size="small" icon={<CloseOutlined />} aria-label={'Dismiss ' + event.title + ' for ' + event.project}
              onClick={() => dismiss([event.id])} />
          </article>
        })}
      </div>
      <footer style={{borderColor: token.colorBorderSecondary}}>
        <span role="status">{undo.length ? <>{undo.length} cleared <Button type="link" size="small" onClick={() => {
          update({hidden: inbox.hidden.filter(id => !undo.includes(id))})
          setUndo([])
        }}>Undo</Button></> : unread ? `${unread} unread` : 'All read'}</span>
        <Button size="small" type="text" disabled={!rows.length} icon={<ClearOutlined />}
          onClick={() => dismiss(rows.map(e => e.id))}>{issuesOnly ? 'Clear issues' : 'Clear all'}</Button>
      </footer>
    </section>
  )

  const trigger = (
    <Badge count={unread} size="small">
      <Button type="text" icon={<span ref={bell} style={{ display: 'inline-flex' }}><BellOutlined /></span>}
        onClick={compact ? () => setOpen(true) : undefined}
        aria-label={`Project alerts, ${unread} unread`} aria-expanded={open} title="Project alerts" />
    </Badge>
  )
  const container = { padding: 0, borderRadius: 16 }
  return <>
    {context}
    {compact ? <>
      {trigger}
      <Modal open={open} centered destroyOnHidden footer={null} closable={false}
        aria-label="Notifications" onCancel={() => setOpen(false)} width="min(440px, calc(100vw - 24px))"
        styles={{ container, root: { padding: 0 } }}>
        {content}
      </Modal>
    </> : <Popover content={content} trigger="click" placement="bottomRight" arrow={false} styles={{container}}
      open={open} destroyOnHidden onOpenChange={setOpen}>
      {trigger}
    </Popover>}
  </>
}
