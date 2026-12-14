import { PageLoader } from '../shared/PageLoader'
import { useEffect, useState } from 'react'
import { Alert, Button, Progress, Select, Tag, Tooltip, theme } from 'antd'
import { ArrowRightOutlined, BarChartOutlined, CloudServerOutlined, CodeSandboxOutlined, DeploymentUnitOutlined, RocketOutlined, SafetyCertificateOutlined } from '@ant-design/icons'
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip as ChartTooltip, XAxis, YAxis } from 'recharts'
import type { MachineRecord, MetricsPayload, Project, SystemMetrics } from '../../types'
import './overview.css'

type Props = {
  projects: Project[]
  machines?: MachineRecord[]
  fleetError: boolean
  canViewHostServices: boolean
  metricsPayload: MetricsPayload
  metricsAvailable: boolean
  metricsError: string | null
  onNavigate: (key: string) => void
  onAnalytics: (project: Project) => void
  onOpenCreate: () => void
}
type Summary = {
  Daily: number[]; Live: number; Visitors: number; Sessions: number; Pageviews: number
  Bounces: number; Seconds: number; Limited: boolean
}
type OverviewData = { utcDate: string; projects: Record<string, Summary | null> }
const fmt = (value?: number) => value == null ? '-' : value.toLocaleString()
const percent = (n: number, total: number) => total ? Math.round(100 * n / total) + '%' : '-'
const healthy = (p: Project) => p.serviceState !== 'local-only' && (p.httpCode ? p.httpCode >= 200 && p.httpCode < 400 : p.serviceState === 'active')
const succeeded = (status: string) => ['ready', 'success', 'succeeded'].includes(status)
const failed = (status: string) => ['failed', 'error', 'failure'].includes(status)
const dateLabel = (value: number) => new Date(value).toLocaleDateString('en-US', { month: 'short', day: 'numeric', timeZone: 'UTC' })

function useOverviewData() {
  const [data, setData] = useState<OverviewData>()
  const [error, setError] = useState(false)
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    let request: AbortController | undefined
    let timer: number
    async function load() {
      clearTimeout(timer)
      request?.abort()
      const controller = new AbortController()
      request = controller
      try {
        const response = await fetch('/api/analytics/overview', { signal: controller.signal })
        if (!response.ok) throw new Error()
        const result = await response.json()
        if (!controller.signal.aborted) { setData(result); setError(false) }
      } catch {
        if (!controller.signal.aborted) setError(true)
      } finally {
        if (!controller.signal.aborted) {
          setNow(Date.now())
          timer = window.setTimeout(load, 15000)
        }
      }
    }
    void load()
    window.addEventListener('nv-control-plane-view', load)
    return () => {
      window.removeEventListener('nv-control-plane-view', load)
      request?.abort()
      clearTimeout(timer)
    }
  }, [])
  return { data, error, now }
}

function Resource({ title, value, detail, color }: { title: string; value?: number; detail?: string; color: string }) {
  return <div className="ov-resource">
    <div><strong>{title}</strong><span>{detail}</span><b>{value == null ? '-' : value.toFixed(1) + '%'}</b></div>
    <Progress showInfo={false} size="small" percent={value ?? 0} strokeColor={value != null && value >= 90 ? '#f97316' : color} />
  </div>
}

function ServiceCount({ id }: { id: string }) {
  const [label, setLabel] = useState('Checking services...')
  useEffect(() => {
    const controller = new AbortController()
    async function load() {
      try {
        const response = await fetch('/api/machines/services?id=' + encodeURIComponent(id), { signal: controller.signal })
        if (!response.ok) throw new Error()
        const { services, updated, offline } = await response.json()
        if (!services || offline || Date.now() - Date.parse(updated) > 120000) throw new Error()
        const states = Object.values(services)
        const failedCount = states.filter(state => state === 'failed').length
        if (!controller.signal.aborted) setLabel(states.filter(state => state === 'running').length + ' / ' + states.length + ' services running' +
          (failedCount ? ' / ' + failedCount + ' failed' : ''))
      } catch {
        if (!controller.signal.aborted) setLabel('Service inventory unavailable')
      }
    }
    void load()
    const timer = window.setInterval(load, 30000)
    return () => { controller.abort(); clearInterval(timer) }
  }, [id])
  return <small className="ov-services">{label}</small>
}

export default function OverviewPage({ projects, machines, fleetError, canViewHostServices, metricsPayload: payload, metricsAvailable,
  metricsError, onNavigate, onAnalytics, onOpenCreate }: Props) {
  const { token } = theme.useToken()
  const { data, error, now } = useOverviewData()
  const [site, setSite] = useState('')
  const [node, setNode] = useState('')
  const selected = projects.find(p => p.id === site)
  const reports = (selected ? [selected] : projects).map(p => data?.projects[p.id])
  const complete = !!data && reports.every(Boolean)
  const sum = (key: 'Live' | 'Pageviews' | 'Visitors' | 'Sessions' | 'Bounces' | 'Seconds') =>
    reports.reduce((total, report) => total + (report?.[key] ?? 0), 0)
  const allViews = data && projects.every(p => data.projects[p.id])
    ? projects.reduce((n, p) => n + (data.projects[p.id]?.Pageviews ?? 0), 0) : undefined
  const start = Date.parse(data?.utcDate ?? new Date(now).toISOString().slice(0, 10)) - 6 * 86400000
  const days = Array.from({ length: 7 }, (_, i) => ({
    day: dateLabel(start + i * 86400000),
    views: reports.reduce((n, report) => n + (report?.Daily[i] ?? 0), 0),
  }))
  const byID = new Map(projects.map(p => [p.id, p]))
  const deployments = (payload.deployments ?? []).filter(d => byID.has(d.projectId) && Date.parse(d.startedAt ?? '') >= start)
    .sort((a, b) => Date.parse(b.startedAt!) - Date.parse(a.startedAt!))
  const wins = deployments.filter(d => succeeded(d.status)).length
  const failures = deployments.filter(d => failed(d.status)).length
  const incidents = (payload.incidents ?? []).filter(i => byID.has(i.projectId) && Date.parse(i.timestamp) >= start)
  const nodes: (SystemMetrics & { id: string; name: string; status: string })[] = [
    ...(canViewHostServices ? [{ ...payload.metrics, id: '__host__', name: 'Control plane', status: payload.metrics && !metricsError ? 'connected' : 'unavailable' }] : []),
    ...(machines ?? []),
  ]
  const machine = nodes.find(m => m.id === node) ?? nodes[0]
  const online = nodes.filter(m => m.status === 'connected').length
  const tiles = [
    { label: 'Healthy projects', value: metricsAvailable ? projects.filter(healthy).length + ' / ' + projects.length : '-',
      hint: canViewHostServices ? 'Including control plane' : 'Workspace projects', icon: <CodeSandboxOutlined />, color: '#818cf8', target: 'projects' },
    { label: 'Pageviews', value: fmt(allViews), hint: 'All projects / 7 days', icon: <BarChartOutlined />, color: '#38bdf8', target: 'analytics' },
    { label: 'Machines online', value: machines ? online + ' / ' + nodes.length : '-', hint: machines ? (nodes.length - online) + ' pending or offline' : 'Waiting for inventory',
      icon: <CloudServerOutlined />, color: '#14b8a6', target: 'resources' },
    { label: 'Deployments', value: metricsAvailable ? fmt(deployments.length) : '-', hint: wins + ' successful / ' + failures + ' failed',
      icon: <RocketOutlined />, color: '#e99a39', target: 'history' },
  ]
  const link = (label: string, action: () => void) => <Button size="small" type="link" onClick={action}>{label}<ArrowRightOutlined /></Button>
  const mem = machine?.memTotalMB ? [machine.memUsedMB, machine.memTotalMB].map(v => ((v ?? 0) / 1024).toFixed(1)).join(' / ') + ' GiB' : ''
  const partial = error || fleetError || metricsError || (data && !complete)
  return <div className="ov" style={{ color: token.colorText }}>
    {partial && <Alert showIcon type="warning" title={metricsError || (fleetError ? 'Machine list could not refresh.' : 'Traffic data is incomplete. Retrying automatically.')} />}
    {reports.some(r => r?.Limited) && <Alert type="warning" title="A project reached its daily tracking limit. Counts may be incomplete." />}
    <div className="ov-tiles">
      {tiles.map(t => <button className="ov-tile ov-panel" key={t.label} onClick={() => onNavigate(t.target)}>
        <span className="ov-inline"><i style={{ color: t.color, background: t.color + '1c' }}>{t.icon}</i>{t.label}</span>
        <b>{t.value}</b><small>{t.hint}</small>
      </button>)}
    </div>
    <div className="ov-pair">
      <section className="ov-panel">
        <div className="ov-line"><h2>Web analytics</h2>
          <Tooltip title="Unique browsers active in the last 60 seconds, counted separately per project">
            <strong role="status" style={{ color: complete && !error ? token.colorSuccessText : token.colorTextSecondary, fontSize: 12 }}>
              {complete && !error ? '\u25cf ' + fmt(sum('Live')) + ' live now' : 'Live count unavailable'}
            </strong>
          </Tooltip>
          <Select aria-label="Traffic project" value={selected?.id ?? ''} onChange={setSite} size="small"
            options={[{ value: '', label: 'All projects' }, ...projects.map(p => ({ value: p.id, label: p.name }))]} />
        </div>
        <div className="ov-totals">
          {['Pageviews', 'Visitors', 'Sessions', 'Bounce rate'].map((label, i) =>
            <Tooltip key={label} title={i === 1 && !selected ? 'Visitors are counted separately for each project.' : undefined}>
              <div><small>{label}</small><b>{complete ? [fmt(sum('Pageviews')), fmt(sum('Visitors')), fmt(sum('Sessions')), percent(sum('Bounces'), sum('Sessions'))][i] : '-'}</b></div>
            </Tooltip>)}
        </div>
        <div className="ov-plot">
          {complete ? <ResponsiveContainer width="100%" height="100%">
            <AreaChart data={days} margin={{ left: 0, right: 16, top: 6, bottom: 0 }}>
              <defs><linearGradient id="ov-views" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="#8173f8" stopOpacity={0.45} /><stop offset="100%" stopColor="#8173f8" stopOpacity={0.02} />
              </linearGradient></defs>
              <CartesianGrid stroke={token.colorBorderSecondary} vertical={false} strokeDasharray="4 4" />
              <XAxis dataKey="day" tickLine={false} axisLine={false} fontSize={11} stroke={token.colorTextSecondary} minTickGap={10} />
              <YAxis allowDecimals={false} width={36} tickLine={false} axisLine={false} stroke={token.colorTextSecondary} fontSize={11} />
              <ChartTooltip contentStyle={{ background: token.colorBgElevated, borderColor: token.colorBorder, borderRadius: 8 }} />
              <Area isAnimationActive={false} dataKey="views" name="Pageviews" type="monotone" stroke="#8b7cf6" strokeWidth={2.5} dot={{ r: 3 }} fill="url(#ov-views)" />
            </AreaChart>
          </ResponsiveContainer> : error || data ? 'Traffic unavailable' : <PageLoader size="compact" label="Loading traffic" />}
        </div>
        <div className="ov-line ov-foot"><small>{selected ? 'Daily pageviews' : 'Visitors counted per project'}</small>
          {projects.length > 0 && link('Web analytics', () => onAnalytics(selected ?? projects[0]))}</div>
      </section>
      <section className="ov-panel">
        <div className="ov-line"><h2>Machine resources</h2>
          {machine && <Select size="small" aria-label="Resource machine" value={machine.id} onChange={setNode}
            options={nodes.map(m => ({ value: m.id, label: m.name }))} />}</div>
        {machine ? <>
        <div className="ov-line ov-host"><strong>{machine.hostname || machine.name}</strong>
          <Tag color={machine.status === 'connected' ? 'success' : 'default'}>{machine.status === 'connected' ? 'Online' : machine.status}</Tag></div>
        {machine.status === 'connected' ? <>
          <Resource title="CPU" value={machine.cpuPercent} color="#9177fb" detail={machine.cpuPercent == null ? 'Waiting for samples' : undefined} />
          <Resource title="Memory" value={machine.memTotalMB ? machine.memPercent : undefined} detail={mem} color="#4499f6" />
          <Resource title="Disk" value={machine.diskTotal ? machine.diskPctNum : undefined} detail={machine.diskTotal ? machine.diskUsed + ' / ' + machine.diskTotal : ''} color="#14b8a6" />
          {(machine.id !== '__host__' || canViewHostServices) && <ServiceCount key={machine.id} id={machine.id} />}
        </> : <p>Waiting for current machine readings.</p>}
        <div className="ov-line ov-foot"><small>Uptime &middot; {machine.uptime || '-'}</small>{link('Resources', () => onNavigate('resources'))}</div>
        </> : <p>{machines ? 'Add a machine to see resource usage.' : 'Waiting for machine inventory.'}</p>}
      </section>
    </div>
    <div className="ov-pair">
      <section className="ov-panel">
        <div className="ov-line"><h2>Recent deployments</h2>{link('History', () => onNavigate('history'))}</div>
        <div className="ov-inline ov-deploy"><DeploymentUnitOutlined />
          <strong>{wins + failures ? percent(wins, wins + failures) + ' success rate' : 'No completed builds'}</strong>
          {deployments.length > wins + failures && <small>{deployments.length - wins - failures} other statuses</small>}</div>
        {deployments.slice(0, 5).map(d => <div className="ov-row" key={d.id}>
          <div><strong>{byID.get(d.projectId)?.name}</strong><small>{d.commit?.slice(0, 7)} {d.trigger}</small></div>
          <small>{new Date(d.startedAt!).toLocaleString()}</small>
          <Tag color={succeeded(d.status) ? 'success' : failed(d.status) ? 'error' : 'processing'}>{d.status}</Tag>
        </div>)}
        {!deployments.length && <div className="ov-empty"><span>No deployments in the last 7 days.</span>
          <Button size="small" onClick={onOpenCreate}>Deploy project</Button></div>}
      </section>
      <section className="ov-panel">
        <div className="ov-line"><h2>Project health</h2>{link('Projects', () => onNavigate('projects'))}</div>
        <div className="ov-row ov-label"><small>Project</small><small>Views</small><small>Status</small></div>
        {projects.slice(0, 6).map(p => <button key={p.id} className="ov-row" onClick={() => onAnalytics(p)} title={'View analytics for ' + p.name}>
          <div><strong>{p.name}</strong><small>{p.host || p.stack || p.id}</small></div>
          <span>{fmt(data?.projects[p.id]?.Pageviews)}</span>
          <Tag color={healthy(p) ? 'success' : 'default'}>{healthy(p) ? 'Healthy' : p.serviceState || 'Unknown'}</Tag>
        </button>)}
      </section>
    </div>
    {canViewHostServices && <section className="ov-panel ov-line ov-security">
      <h2><SafetyCertificateOutlined /> System activity</h2>
      <span>Allowed since restart <b>{fmt(payload.security?.totalAllowed)}</b></span>
      <span>Blocked <b>{fmt(payload.security?.totalBlocked)}</b></span>
      <span>Locked IPs <b>{fmt(payload.security?.lockedCount)}</b></span>
      <span>Incidents (7d) <b>{metricsAvailable ? incidents.length : '-'}</b></span>
    </section>}
  </div>
}
