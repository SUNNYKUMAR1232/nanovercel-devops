import { useEffect, useMemo, useRef, useState } from 'react'
import { Badge, Button, Popover, Empty, Typography, notification, theme } from 'antd'
import { gsap } from 'gsap'
import { ArrowRightOutlined, BellOutlined, CheckCircleFilled, CloseCircleFilled, WarningFilled } from '@ant-design/icons'
import type { MetricsPayload } from '../types'

type Event = {
  id: string
  title: string
  time: string
  detail: string
  type: 'success' | 'error' | 'warning'
  target: 'history' | 'projects'
}

function projectEvents(metrics: MetricsPayload) {
  const names = new Map(metrics.projects?.filter(p => !p.deletedAt).map(p => [p.id, p.name]))
  const events: Event[] = []
  for (const d of metrics.deployments ?? []) {
    const name = names.get(d.projectId)
    if (!name || !['ready', 'success', 'failed', 'error'].includes(d.status)) continue
    const failed = d.status === 'failed' || d.status === 'error'
    events.push({
      id: 'deploy-' + d.id, time: d.finishedAt || d.startedAt, target: 'history',
      title: name + (failed ? ' deployment failed' : ' deployed successfully'),
      type: failed ? 'error' : 'success',
      detail: failed ? 'Check the build logs in deployment history.' : 'Deployment is ready.',
    })
  }
  for (const i of metrics.incidents ?? []) {
    const name = names.get(i.projectId)
    if (!name) continue
    events.push({
      id: 'incident-' + i.projectId + '-' + i.timestamp, time: i.timestamp, target: 'projects',
      type: 'warning', title: name + ' failed a health check', detail: [i.message, i.action].filter(Boolean).join(' · '),
    })
  }
  return events.sort((a, b) => Date.parse(b.time) - Date.parse(a.time)).slice(0, 30)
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

export function ProjectAlerts({ metrics, navigate }: { metrics: MetricsPayload; navigate: (page: string) => void }) {
  const bell = useRef<HTMLSpanElement>(null)
  const { token } = theme.useToken()
  const styles = {
    success: { color: token.colorSuccess, background: token.colorSuccessBg, icon: CheckCircleFilled },
    error: { color: token.colorError, background: token.colorErrorBg, icon: CloseCircleFilled },
    warning: { color: token.colorWarning, background: token.colorWarningBg, icon: WarningFilled },
  }
  const events = useMemo(() => projectEvents(metrics), [metrics])
  const previous = useRef<Set<string> | null>(null)
  const [read, setRead] = useState(() => new Set(events.map(e => e.id)))
  const [open, setOpen] = useState(false)
  const [api, context] = notification.useNotification({ maxCount: 3 })
  const unread = open ? 0 : events.filter(e => !read.has(e.id)).length

  useEffect(() => {
    const known = previous.current
    previous.current = new Set(events.map(e => e.id))
    if (!known) return
    const incoming = events.filter(e => !known.has(e.id))
    if (!incoming.length) return
    const ring = bell.current && motionAllowed() ? gsap.fromTo(bell.current,
      { rotation: 0, transformOrigin: '50% 15%' },
      { keyframes: { rotation: [0, -22, 19, -12, 7, 0], easeEach: 'sine.inOut' }, duration: 0.65 },
    ) : null
    for (const event of incoming.slice(0, 3).reverse()) {
      api[event.type]({ key: event.id, title: <span ref={animateTitle} style={{ display: 'inline-block' }}>{event.title}</span>, description: event.detail, placement: 'bottomRight' })
    }
    return () => { ring?.revert() }
  }, [events, api])

  function close() {
    setRead(new Set(events.map(e => e.id)))
    setOpen(false)
  }

  const content = (
    <div style={{ width: 'min(312px, 100vw - 56px)', maxHeight: 'min(340px, 60dvh)', overflowY: 'auto', overscrollBehavior: 'contain' }}>
      {!events.length && <Empty description="No recent deployments or incidents" />}
      {events.map((event, index) => {
        const { icon: Icon, color, background } = styles[event.type]
        return <article key={event.id} data-index={index} ref={animateRow}
          style={{ display: 'flex', gap: 12, paddingBlock: 10,
            borderBottom: '1px solid ' + token.colorBorderSecondary }}>
          <span className="nv-event-icon" style={{ display: 'grid', placeItems: 'center', flex: '0 0 36px',
            height: 36, borderRadius: 12, fontSize: 18, color, background }}>
            <Icon />
          </span>
          <div style={{ minWidth: 0, overflowWrap: 'anywhere' }}>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>{new Date(event.time).toLocaleString()}</Typography.Text>
            <div style={{ marginBlock: 4 }}><Typography.Text strong>{event.title}</Typography.Text></div>
            <Typography.Text type="secondary">{event.detail}</Typography.Text>
            <div><Button type="link" style={{ padding: 0, whiteSpace: 'normal', height: 'auto', marginTop: 8 }}
              onClick={() => { close(); navigate(event.target) }}>
              {event.target === 'history' ? 'View deployment history' : 'View projects'} <ArrowRightOutlined />
            </Button></div>
          </div>
        </article>
      })}
    </div>
  )

  return <>
    {context}
    <Popover title="Project alerts" content={content} trigger="click" placement="bottom"
      open={open} destroyOnHidden onOpenChange={next => next ? setOpen(true) : close()}>
      <Badge count={unread} size="small">
        <Button type="text" icon={<span ref={bell} style={{ display: 'inline-flex' }}><BellOutlined /></span>}
          aria-label={`Project alerts, ${unread} unread`} aria-expanded={open} title="Project alerts" />
      </Badge>
    </Popover>
  </>
}
