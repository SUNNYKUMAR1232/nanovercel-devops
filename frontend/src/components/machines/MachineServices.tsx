import { PageLoader } from '../shared/PageLoader'
import { useEffect, useState } from 'react'
import { Alert, Button, Empty, Input, Select, Space, Table, Tag, Typography } from 'antd'
import { ReloadOutlined, SearchOutlined } from '@ant-design/icons'

type Report = { services: Record<string, string> | null; updated: string; offline: boolean }

export function MachineServices({ id }: { id: string }) {
  const [checked, setChecked] = useState(0)
  const [report, setReport] = useState<Report>()
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('all')
  const [revision, setRevision] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    let timer: number
    async function load() {
      try {
        const res = await fetch('/api/machines/services?id=' + encodeURIComponent(id), { signal: controller.signal })
        if (res.status === 403) {
          if (!controller.signal.aborted) {
            setReport(undefined)
            setError('Administrator access is required to view control plane services.')
          }
          return
        }
        if (!res.ok) throw new Error()
        const data: Report = await res.json()
        if (!controller.signal.aborted) { setReport(data); setChecked(Date.now()); setError('') }
      } catch {
        if (!controller.signal.aborted) setError('Could not refresh services. Previous readings may be out of date.')
      }
      if (!controller.signal.aborted) timer = window.setTimeout(load, 15000)
    }
    void load()
    return () => { controller.abort(); clearTimeout(timer) }
  }, [id, revision])

  const rows = Object.entries(report?.services ?? {}).map(([name, status]) => ({ name, status }))
    .sort((a, b) => a.name.localeCompare(b.name))
  const statuses = [...new Set(rows.map(row => row.status))].sort()
  const visible = rows.filter(row => (filter === 'all' || filter === row.status) &&
    row.name.toLowerCase().includes(query.trim().toLowerCase()))
  const stale = report?.updated && checked - Date.parse(report.updated) > 120000

  return <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
    {error && <Alert type="warning" title={error} />}
    {!report && !error && <PageLoader size="panel" label="Loading services" />}
    {report && !report.services && <Empty description="No service inventory yet. Connect the machine or update its Linux agent, then wait for the next heartbeat." />}
    {report?.services && <>
      {(report.offline || stale) && <Alert type="warning" title="Showing the last reported service states. Live readings are unavailable." />}
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <div>
          <Typography.Text strong>{rows.length} services</Typography.Text>
          <br />
          <Typography.Text type="secondary">Reported {new Date(report.updated).toLocaleString()}</Typography.Text>
        </div>
        <Button icon={<ReloadOutlined />} aria-label="Refresh services" onClick={() => setRevision(n => n + 1)} />
      </div>
      <Space wrap>
        <Input allowClear prefix={<SearchOutlined />} aria-label="Search services" placeholder="Search services"
          value={query} onChange={e => setQuery(e.target.value)} />
        <Select aria-label="Service status" style={{ minWidth: 165 }} value={filter} onChange={setFilter}
          options={[{ value: 'all', label: 'All statuses' }, ...statuses.map(status => ({
            value: status, label: status + ' (' + rows.filter(row => row.status === status).length + ')',
          }))]} />
      </Space>
      <Table size="small" rowKey="name" dataSource={visible} tableLayout="fixed"
        pagination={{ pageSize: 15, hideOnSinglePage: true, showSizeChanger: false, simple: true }}
        locale={{ emptyText: rows.length ? 'No matching services' : 'No services reported' }}
        columns={[
          { title: 'Service', dataIndex: 'name', render: name => <span style={{ overflowWrap: 'anywhere' }}>{name}</span> },
          { title: 'Status', dataIndex: 'status', width: 116, render: status =>
            <Tag style={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}
              color={status === 'running' ? 'success' : status === 'failed' ? 'error' : 'default'}>{status}</Tag> },
        ]} />
    </>}
  </Space>
}
