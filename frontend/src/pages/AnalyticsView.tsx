import { PageLoader } from '../components/shared/PageLoader'
import { animatePage } from '../pageMotion'
import './analytics.css'
import { controlPlane } from '../projectList'
import { useEffect, useState } from 'react'
import { Alert, Button, Card, Col, Empty, Progress, Row, Select, Tooltip, Typography, theme } from 'antd'
import { CalendarOutlined, CheckOutlined, CodeOutlined, CopyOutlined, DownOutlined, GlobalOutlined, ReloadOutlined } from '@ant-design/icons'
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip as ChartTooltip, XAxis, YAxis } from 'recharts'
import { MetricKpiCard } from '../components/shared/MetricKpiCard'
import { ChartCard } from '../components/shared/ChartCard'
import type { Project } from '../types'

type Counts = Record<string, number>
type Traffic = {
  Live: number; Visitors: number; Sessions: number; Pageviews: number; Bounces: number; Seconds: number
  Browsers: Counts; Pages: Counts; Referrers: Counts; Events: Counts
  Today: number[]; Yesterday: number[]; Heat: number[][]; Limited: boolean
}
const days = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']
const hour = (n: number) => String(n).padStart(2, '0') + ':00'

function Breakdown({ title, counts, unit }: { title: string; counts: Counts; unit: string }) {
  const rows = Object.entries(counts).sort((a, b) => b[1] - a[1])
  const total = rows.reduce((sum, [, count]) => sum + count, 0)
  return <Card title={title} extra={<Typography.Text type="secondary">{unit}</Typography.Text>} style={{ height: '100%' }}>
    {!rows.length && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="No events recorded" />}
    {rows.slice(0, 6).map(([key, count]) => <div key={key} style={{ marginBottom: 8 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', gap: 12 }}>
        <Typography.Text ellipsis={{ tooltip: key }}>{key}</Typography.Text>
        <strong>{count.toLocaleString()}</strong>
      </div>
      <Progress percent={100 * count / total} showInfo={false} size="small" strokeColor="#8b5cf6" />
    </div>)}
  </Card>
}

function Report({ data }: { data: Traffic }) {
  const { token } = theme.useToken()
  const { Visitors, Sessions, Pageviews, Bounces, Seconds } = data
  const duration = Sessions ? Math.round(Seconds / Sessions) : 0
  const kpis = [
    ['Unique visitors', Visitors.toLocaleString()], ['Sessions', Sessions.toLocaleString()],
    ['Pageviews', Pageviews.toLocaleString()], ['Pages / session', Sessions ? (Pageviews / Sessions).toFixed(1) : '-'],
    ['Bounce rate', Sessions ? (Bounces * 100 / Sessions).toFixed(1) + '%' : '-'],
    ['Avg. session', Sessions ? Math.floor(duration / 60) + 'm ' + duration % 60 + 's' : '-'],
  ]
  const peak = Math.max(1, ...data.Heat.flat())
  return <>
    {data.Limited && <Alert type="warning" title="Daily storage limit reached. Some visits may be missing." />}
    <Row gutter={[12, 12]}>
      {kpis.map(([title, value]) => <Col key={title} xs={12} md={8} xxl={4}>
        <MetricKpiCard title={title} value={value} />
      </Col>)}
    </Row>
    <ChartCard title="Hourly pageviews" subtitle="Today and yesterday in UTC" height={235}>
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={data.Today.map((value, i) => ({ hour: hour(i), Today: i <= new Date().getUTCHours() ? value : null, Yesterday: data.Yesterday[i] }))}>
          <CartesianGrid stroke={token.colorBorderSecondary} vertical={false} />
          <XAxis dataKey="hour" minTickGap={24} stroke={token.colorTextSecondary} fontSize={11} />
          <YAxis allowDecimals={false} width={42} stroke={token.colorTextSecondary} fontSize={11} />
          <ChartTooltip contentStyle={{ background: token.colorBgElevated, borderColor: token.colorBorder, borderRadius: 8 }} />
          <Area dataKey="Yesterday" stroke="#8295b2" strokeDasharray="4 4" fill="none" isAnimationActive={false} />
          <Area dataKey="Today" stroke="#8b5cf6" strokeWidth={2} fill="#8b5cf6" fillOpacity={0.18} isAnimationActive={false} />
        </AreaChart>
      </ResponsiveContainer>
    </ChartCard>
    <Row gutter={[16, 16]}>
      <Col xs={24} lg={12}><Breakdown title="Browsers" counts={data.Browsers} unit="Sessions" /></Col>
      <Col xs={24} lg={12}><Breakdown title="Top pages" counts={data.Pages} unit="Views" /></Col>
      <Col xs={24} lg={12}><Breakdown title="Top referrers" counts={data.Referrers} unit="Sessions" /></Col>
      <Col xs={24} lg={12}><Breakdown title="Custom events" counts={data.Events} unit="Events" /></Col>
    </Row>
    <Card title="Weekly pageviews">
      <div style={{ overflowX: 'auto' }}>
        <div style={{ display: 'grid', gridTemplateColumns: '42px repeat(7, 1fr)', gap: 4, minWidth: 250, fontSize: 11 }}>
          <span />{days.map(day => <span style={{ textAlign: 'center' }} key={day}>{day}</span>)}
          {Array.from({ length: 12 }, (_, i) => [
            <span key={i}>{hour(i * 2)}</span>,
            ...days.map((day, j) => {
              const count = data.Heat[j][i]
              const label = day + ' ' + hour(i * 2) + ' UTC: ' + count + ' views'
              return <Tooltip title={label} key={label}>
                <div role="img" aria-label={label} style={{ borderRadius: 3, height: 18,
                  background: count ? 'rgba(16,185,129,' + (0.25 + 0.75 * count / peak) + ')' : token.colorFillSecondary }} />
              </Tooltip>
            }),
          ])}
        </div>
      </div>
    </Card>
  </>
}

type AnalyticsProps = {
  projects: Project[]
  selected: string
  onSelect: (id: string) => void
}

export function AnalyticsView({ projects, selected, onSelect }: AnalyticsProps) {
  const project = projects.find(p => p.id === selected) ?? projects[0]
  if (!project) return <p role="status">Create a project to view web analytics.</p>
  return <LiveReport key={project.id} project={project} projects={projects} onSelect={onSelect} />
}

function TrackingSetup({ project, views }: { project: Project; views?: number }) {
  const { token } = theme.useToken()
  const [expanded, setExpanded] = useState<boolean>()
  const [copy, setCopy] = useState<'idle' | 'done' | 'manual'>('idle')
  const open = expanded ?? (views === 0)
  const snippet = '<script defer src="/_deploy/analytics.js" data-project="' + project.id + '"></script>'
  useEffect(() => {
    if (copy !== 'done') return
    const timer = window.setTimeout(() => setCopy('idle'), 2200)
    return () => window.clearTimeout(timer)
  }, [copy])
  async function copyTag() {
    try {
      await navigator.clipboard.writeText(snippet)
      setCopy('done')
    } catch { setCopy('manual') }
  }
  return <section className="tracking-setup" aria-label="Analytics setup"
    style={{ background: token.colorBgContainer, borderColor: token.colorBorderSecondary, color: token.colorText }}>
    <button className="tracking-toggle" aria-expanded={open} aria-controls="tracking-instructions"
      onClick={() => setExpanded(!open)}>
      <span className="tracking-symbol" style={{color: token.colorPrimaryText}}><CodeOutlined /></span>
      <span className="tracking-heading">
        <strong>Analytics tracking</strong>
        <span title={project.name || project.id} style={{color: token.colorTextSecondary}}>{project.name || project.id}</span>
      </span>
      {views !== undefined && <span className="tracking-state" role="status" style={{
        color: views ? token.colorSuccessText : token.colorWarningText,
        background: views ? token.colorSuccessBg : token.colorWarningBg,
      }}>{views ? 'Pageviews recorded' : 'Waiting for first visit'}</span>}
      <DownOutlined className="tracking-chevron" />
    </button>
    <div id="tracking-instructions" hidden={!open}>
      <div className="tracking-body" style={{borderColor: token.colorBorderSecondary}}>
        <div className="tracking-code">
          <div className="tracking-codebar">
            <span><i /> HTML</span>
            <Button size="small" icon={copy === 'done' ? <CheckOutlined /> : <CopyOutlined />} onClick={copyTag}>
              {copy === 'done' ? 'Copied' : 'Copy script'}
            </Button>
          </div>
          <pre><code>{'<script defer\n  src='}<span>"/_deploy/analytics.js"</span>{'\n  data-project='}<span>"{project.id}"</span>{'>\n</script>'}</code></pre>
          <span role="status">{copy === 'manual' ? 'Select the script and copy it manually.' : copy === 'done' ? 'Script copied' : ''}</span>
        </div>
        <ol className="tracking-steps" style={{color: token.colorTextSecondary}}>
          <li><strong style={{color: token.colorText}}>Add the script</strong>Paste it before <code>&lt;/head&gt;</code> in your site’s HTML.</li>
          <li><strong style={{color: token.colorText}}>Redeploy and visit</strong>Open the project’s dedicated NanoVercel domain.</li>
          <li><strong style={{color: token.colorText}}>Check this report</strong>Pageviews refresh automatically every 10 seconds.</li>
        </ol>
      </div>
    </div>
  </section>
}

function LiveReport({ project, projects, onSelect }: Omit<AnalyticsProps, 'selected'> & { project: Project }) {
  const { token } = theme.useToken()
  const [today, setToday] = useState(() => new Date())
  const [refreshing, setRefreshing] = useState(false)
  const [data, setData] = useState<Traffic>()
  const [error, setError] = useState(false)
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    let request: AbortController | undefined
    const load = async () => {
      request?.abort()
      const controller = new AbortController()
      request = controller
      try {
        const response = await fetch('/api/analytics?project=' + encodeURIComponent(project.id), { signal: controller.signal })
        if (!response.ok) throw new Error()
        const result = await response.json()
        if (controller.signal.aborted) return
        setToday(new Date())
        setData(result)
        setError(false)
      } catch {
        if (!controller.signal.aborted) setError(true)
      } finally {
        if (!controller.signal.aborted) setRefreshing(false)
      }
    }
    void load()
    const timer = window.setInterval(load, 10000)
    if (project.id === controlPlane.id) window.addEventListener('nv-control-plane-view', load)
    return () => {
      request?.abort()
      clearInterval(timer)
      window.removeEventListener('nv-control-plane-view', load)
    }
  }, [project.id, retry])
  const start = new Date(today)
  start.setUTCDate(start.getUTCDate() - 6)
  const dates = new Intl.DateTimeFormat('en-US', { month: 'short', day: 'numeric', timeZone: 'UTC' })
  const status = error ? 'Offline' : data ? 'Live' : 'Loading'
  return <div style={{ display: 'grid', gap: 16, gridTemplateColumns: 'minmax(0, 1fr)' }}>
    <header className="traffic-toolbar" style={{ background: token.colorBgContainer, borderColor: token.colorBorderSecondary, color: token.colorText }}>
      <div className="traffic-identity">
        <span className="traffic-mark" aria-hidden="true">
          {project.id === controlPlane.id
            ? <img src="/favicon.svg" width="100%" height="100%" alt="" />
            : <GlobalOutlined />}
        </span>
        <div className="traffic-project">
          <Select aria-label="Select project" variant="borderless" value={project.id} onChange={onSelect}
            suffixIcon={<DownOutlined />} showSearch={{ optionFilterProp: 'label' }}
            popupMatchSelectWidth={false}
            options={projects.map(p => ({ value: p.id, label: p.name || p.id }))} />
          {project.host && <span className="traffic-host" style={{ color: token.colorTextSecondary }}>{project.host}</span>}
        </div>
      </div>
      <div className="traffic-controls" style={{ borderColor: token.colorBorderSecondary }}>
        <Tooltip title={error ? 'Last update failed' : 'Unique browsers active in the last 60 seconds. Updates every 10 seconds.'}>
          <span className="traffic-status" role="status" style={{ color: error ? token.colorError : data ? token.colorSuccessText : token.colorTextSecondary }}>
            {data && !error ? data.Live.toLocaleString() + ' live now' : status}
          </span>
        </Tooltip>
        <Tooltip title="Last 7 calendar days in UTC">
          <span className="traffic-period" style={{ color: token.colorTextSecondary }}>
            <CalendarOutlined />{dates.formatRange(start, today)} UTC
          </span>
        </Tooltip>
        <Tooltip title="Refresh report">
          <Button aria-label="Refresh report" icon={<ReloadOutlined spin={refreshing} />} disabled={refreshing}
            onClick={() => { setRefreshing(true); setRetry(n => n + 1) }} />
        </Tooltip>
      </div>
    </header>
    {project.id !== controlPlane.id
      ? <TrackingSetup project={project} views={error ? undefined : data?.Pageviews} />
      : !error && data?.Pageviews === 0 && <Alert type="info" title="Waiting for the first pageview" description="This report updates every 10 seconds." />}
    {error && <Alert type="error" title="Could not update analytics. Use Refresh to try again." />}
    {!data && !error && <PageLoader size="panel" label="Loading analytics" />}
    {data && <div ref={animatePage} data-page="report" style={{ display: 'contents' }}><Report data={data} /></div>}
  </div>
}
