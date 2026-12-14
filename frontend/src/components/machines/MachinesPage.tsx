import { PageLoader } from '../shared/PageLoader'
import { MachineDocker } from './MachineDocker'
import { MachineServices } from './MachineServices'
import { controlPlane } from '../../projectList'
import type { useFleet } from '../../useFleet'
import { useLayoutEffect, useRef, useState } from 'react'
import { gsap } from 'gsap'
import { Alert, Button, Card, Collapse, Descriptions, Drawer, Empty, Input, Popconfirm, Select, Space, Tabs, Tag, Typography, message, theme } from 'antd'
import { CloudServerOutlined, DockerOutlined, DeleteOutlined, DesktopOutlined, PlusOutlined, ReloadOutlined, RightOutlined, SearchOutlined } from '@ant-design/icons'
import type { MachineRecord, SystemMetrics } from '../../types'
import { Installation } from './ConnectMachineModal'
import './machines.css'

type Node = SystemMetrics & Pick<MachineRecord, 'id' | 'name' | 'provider' | 'publicIp' | 'lastSeen' | 'status'>
const labels: Record<string, string> = { connected: 'Online', offline: 'Offline', pending: 'Pending', unavailable: 'Unavailable' }
const providers: Record<string, string> = { aws: 'AWS', vps: 'VPS', oracle: 'Oracle Cloud', local: 'Local', primary: 'Control plane' }
const seen = (time?: string) => time ? new Date(time).toLocaleString() : 'No heartbeat yet'
const memory = (m: Node) => m.memTotalMB ? [m.memUsedMB, m.memTotalMB].map(n => ((n ?? 0) / 1024).toFixed(1)).join(' / ') + ' GiB' : ''
const disk = (m: Node) => m.diskTotal ? [m.diskUsed, m.diskTotal].join(' / ') : ''

function Gauge({ label, value, detail, color }: { label: string; value?: number; detail?: string; color: string }) {
  const pct = typeof value === 'number' ? Math.min(100, Math.max(0, value)) : undefined
  const bar = useRef<HTMLSpanElement>(null)
  useLayoutEffect(() => {
    if (!bar.current || pct === undefined) return
    const tween = gsap.to(bar.current, {
      scaleX: pct / 100,
      duration: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 0.65,
      ease: 'power3.out',
    })
    return () => { tween.kill() }
  }, [pct])
  return <div className="machine-gauge">
    <Typography.Text type="secondary">{label}</Typography.Text>
    <strong>{pct === undefined ? detail || '-' : pct.toFixed(1) + '%'}</strong>
    {pct !== undefined && <div className="machine-track" aria-hidden="true">
      <span ref={bar} style={{ background: pct >= 90 ? '#f97316' : color }} />
    </div>}
    {pct !== undefined && detail && <small>{detail}</small>}
  </div>
}

function AgentSetup({ id }: { id: string }) {
  const [command, setCommand] = useState<string>()
  const [error, setError] = useState(false)
  const [loading, setLoading] = useState(false)
  async function load() {
    setLoading(true)
    setError(false)
    try {
      const response = await fetch('/api/machines?installFor=' + encodeURIComponent(id))
      if (!response.ok) throw new Error()
      const machine = (await response.json()).machines.find((m: MachineRecord) => m.id === id)
      if (typeof machine?.installCmd !== 'string') throw new Error()
      setCommand(machine.installCmd)
    } catch { setError(true) } finally { setLoading(false) }
  }
  if (command !== undefined) return <Installation command={command} />
  return <Space wrap><Button loading={loading} onClick={load}>Agent setup</Button>
    {error && <Typography.Text type="danger">Setup unavailable. Check your workspace access.</Typography.Text>}</Space>
}

export function MachinesPage({ source, metrics, metricsError, onAdd, onRefresh }: {
  source: ReturnType<typeof useFleet>; metrics?: SystemMetrics; metricsError: string | null
  onAdd: () => void; onRefresh: () => void
}) {
  const { token } = theme.useToken()
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState('all')
  const [selected, setSelected] = useState('')
  const { fleet, error } = source
  const nodes: Node[] = [...(fleet?.machines ?? [])]
  if (metrics || fleet?.includeHost) nodes.unshift({
    ...metrics, id: '__host__', name: controlPlane.name, provider: 'primary',
    lastSeen: metrics?.timestamp, status: metrics && !metricsError ? 'connected' : 'unavailable',
  })
  const matching = nodes.filter(m => [m.name, m.hostname, m.provider, providers[m.provider], m.publicIp].join(' ').toLowerCase().includes(search.trim().toLowerCase()))
  const visible = matching.filter(m => filter === 'all' || m.status === filter)
  const current = nodes.find(m => m.id === selected)
  async function removeMachine(id: string) {
    try {
      const response = await fetch('/api/machines?id=' + encodeURIComponent(id), { method: 'DELETE' })
      const payload = await response.json().catch(() => ({}))
      if (!response.ok) throw new Error(payload.error || 'Could not remove machine')
      message.success(payload.status === 'removing' ? 'Machine cleanup started' : 'Machine removed')
      setSelected('')
      onRefresh()
    } catch (error) { message.error(error instanceof Error ? error.message : 'Could not remove machine') }
  }
  return <Card className="machine-panel" styles={{ body: { padding: 18 } }}>
    <div className="machine-heading">
      <Space><CloudServerOutlined style={{ fontSize: 21, color: '#8273ed' }} /><Typography.Text strong style={{ fontSize: 18 }}>Machines</Typography.Text>
        <Tag>{nodes.filter(m => m.status === 'connected').length} / {nodes.length} online</Tag></Space>
      <Space><Button aria-label="Refresh machines" icon={<ReloadOutlined />} onClick={onRefresh} />
        <Button icon={<PlusOutlined />} type="primary" onClick={onAdd}>Add machine</Button></Space>
    </div>
    <div className="machine-tools">
      <Input aria-label="Search machines" placeholder="Search name, provider or IP" prefix={<SearchOutlined />} value={search} allowClear onChange={e => setSearch(e.target.value)} />
      <Select aria-label="Filter machines" value={filter} onChange={setFilter} options={['all', ...Object.keys(labels)].map(key => ({
        value: key, label: (labels[key] || 'All machines') + ' (' + matching.filter(m => key === 'all' || m.status === key).length + ')',
      }))} />
    </div>
    {error && <Alert type="warning" title="Could not refresh machines. Displayed readings may be stale." />}
    {metricsError && (metrics || fleet?.includeHost) && <Alert type="warning" title={metricsError} />}
    {!fleet && !error && <PageLoader size="panel" label="Loading machines" />}
    {fleet && !visible.length && <Empty description={nodes.length ? 'No machines match your filters' : 'Add a machine to start monitoring it.'} />}
    {visible.map(m => {
      const online = m.status === 'connected'
      return <section key={m.id} className="machine-group" aria-label={m.name} style={{ borderColor: token.colorBorderSecondary }}>
      <article className="machine-row" onClick={() => setSelected(m.id)}>
        <div className="machine-identity">
          <span className="machine-emblem" data-online={online}>{m.provider === 'primary' ? <DesktopOutlined /> : <CloudServerOutlined />}</span>
          <div className="machine-info">
          <Button type="link" onClick={() => setSelected(m.id)}>{m.name}</Button>
          <small>{m.provider === 'primary' ? m.hostname || controlPlane.host : providers[m.provider] || m.provider}{m.publicIp && ' / ' + m.publicIp}</small>
          <Space size={4} wrap>
            <Tag color={online ? 'success' : m.status === 'pending' ? 'processing' : 'default'}>{labels[m.status] || m.status}</Tag>
            {online && (m.diskPctNum ?? 0) >= 85 && (
              <Tag color="error" role="alert">Low disk space · {m.diskPctNum}% used</Tag>
            )}
            {m.provider === 'primary' ? <Tag color="purple">Control plane</Tag> : <Tag>VM</Tag>}
          </Space>
          </div>
        </div>
        {online ? <>
          <Gauge label="CPU" value={m.cpuPercent} color="#8b5cf6" detail={m.cpuPercent == null && m.load1m != null ? m.load1m.toFixed(2) + ' load' : undefined} />
          <Gauge label="Memory" value={m.memTotalMB ? m.memPercent : undefined} color="#3b82f6" detail={memory(m)} />
          <Gauge label="Disk" value={m.diskTotal ? m.diskPctNum : undefined} color="#14b8a6" detail={disk(m)} />
          <div className="machine-gauge"><Typography.Text type="secondary">Uptime</Typography.Text><strong>{m.uptime || '-'}</strong></div>
        </> : <Typography.Text className="machine-waiting" type="secondary">{m.lastSeen ? 'Last seen ' + seen(m.lastSeen) : 'Waiting for the first heartbeat'}</Typography.Text>}
        <div className="machine-actions" onClick={event => event.stopPropagation()}>
          {m.provider !== 'primary' && <Popconfirm title={'Remove ' + m.name + '?'} description="All deployed projects, systemd services, and project files on this machine will be removed." onConfirm={() => removeMachine(m.id)} okText="Remove machine" okButtonProps={{ danger: true }}>
            <Button type="text" danger aria-label={'Remove ' + m.name} icon={<DeleteOutlined />} />
          </Popconfirm>}
          <Button className="machine-open" type="text" aria-label={'View resources for ' + m.name} icon={<RightOutlined />} onClick={() => setSelected(m.id)} />
        </div>
      </article>
      <Collapse ghost expandIconPlacement="end" destroyOnHidden className="machine-docker-branch"
        defaultActiveKey={m.id === '__host__' ? ['docker'] : []}
        items={[{ key: 'docker', label: <span className="machine-branch-title"><DockerOutlined />Docker containers</span>,
          children: <MachineDocker id={m.id} name={m.name} /> }]} />
      </section>
    })}
    <Drawer size={620} open={!!current} title={current?.name} onClose={() => setSelected('')} destroyOnHidden>
      {current && <Tabs key={current.id} destroyOnHidden items={[
        { key: 'resources', label: 'Resources', children: <Space orientation="vertical" size="large" style={{ width: '100%' }}>
        <Descriptions bordered size="small" column={1} title="Last reported resources" items={Object.entries({
          Status: labels[current.status], Provider: providers[current.provider], ...(current.provider === 'primary' ? { Hostname: current.hostname || controlPlane.host } : { 'IP address': current.publicIp || '-' }),
          'Last seen': seen(current.lastSeen), CPU: current.cpuPercent == null ? '-' : current.cpuPercent.toFixed(1) + '%',
          Memory: memory(current) || '-', Disk: disk(current) || '-', Uptime: current.uptime || '-',
        }).map(([key, value]) => ({ key, label: key, children: value }))} />
        {current.provider !== 'primary' && <AgentSetup key={current.id} id={current.id} />}
      </Space> },
        { key: 'services', label: 'System services', children: <MachineServices id={current.id} /> },
      ]} />}
    </Drawer>
  </Card>
}
