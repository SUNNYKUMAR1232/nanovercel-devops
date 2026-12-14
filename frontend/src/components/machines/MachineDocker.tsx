import { DockerTabs } from './DockerTabs'
import { AppstoreOutlined, ClearOutlined, ClusterOutlined, DatabaseOutlined, DownloadOutlined, PartitionOutlined, PlusOutlined } from '@ant-design/icons'
import { CodeOutlined, ContainerOutlined, DeleteOutlined, LockOutlined, PlayCircleOutlined, PoweroffOutlined, ReloadOutlined, SearchOutlined } from '@ant-design/icons'
import { useEffect, useState } from 'react'
import { Alert, Button, Drawer, Empty, Input, Popconfirm, Space, Spin, Select, Tag, Typography } from 'antd'

type Container = { id: string; name: string; status: string; image: string; protected: boolean; usage: string; stack: string }
type Action = { id: string; actor: string; target: string; created: string; claimed?: string; name: string; action: string; status: string; updated: string }
type Snapshot = {
  orphans?: string[]
  online: boolean
  report: { updated: string; available: boolean; cleanup?: boolean; containers: Container[]; stacks: string[]; images: string[]; networks: string[]; volumes: string[] }
  history: Action[]
  output: { id: string; text: string }
}

export function MachineDocker({ id, name }: { id: string; name: string }) {
  const [data, setData] = useState<Snapshot>()
  const [error, setError] = useState('')
  const [revision, refresh] = useState(0)
  const [query, setQuery] = useState('')
  const [runningOnly, setRunningOnly] = useState(false)
  const [filters, setFilters] = useState<Record<string, string>>({})
  const [status, setStatus] = useState('all')
  const [creating, setCreating] = useState('')
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [logs, setLogs] = useState<{ container: Container; request?: string }>()
  const [sending, setSending] = useState(false)
  const [failure, setFailure] = useState('')
  const url = '/api/machines/docker?id=' + encodeURIComponent(id)
  const reportUrl = logs?.request ? url + '&logRequest=' + encodeURIComponent(logs.request) : url
  useEffect(() => {
    const controller = new AbortController()
    let timer: number
    async function load() {
      try {
        const res = await fetch(reportUrl, { signal: controller.signal })
        if (!res.ok) throw Error(res.status === 403 ? 'Workspace owner access required.' : 'Docker report unavailable.')
        const report = await res.json()
        if (!controller.signal.aborted) { setData(report); setError('') }
      } catch (e) {
        if (!controller.signal.aborted) { setError(String(e)); setData(undefined) }
      }
      if (!controller.signal.aborted) timer = window.setTimeout(load, 4000)
    }
    void load()
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [revision, reportUrl])

  async function submit(target: string, action: string, container?: Container) {
    if (container) setLogs({ container })
    setSending(true)
    setFailure('')
    try {
      const res = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ target, action }) })
      if (!res.ok) throw Error()
      if (container) {
        const job: Action = await res.json()
        setLogs(current => current?.container.id === target ? { container, request: job.id } : current)
      } else if (creating && ['pull', 'create-network', 'create-volume'].includes(action)) {
        setDraft(current => ({ ...current, [creating]: '' }))
        setCreating('')
      }
    } catch { setFailure('Could not confirm the action. Check history before retrying.') }
    finally { setSending(false); refresh(v => v + 1) }
  }


  if (error) return <Alert type="warning" title={error} />
  if (!data) return <Spin />
  const { online, report, history, output } = data
  const busy = sending || ['queued', 'running'].includes(history[0]?.status)
  const disabled = !online || busy
  const containers = report.containers ?? []
  const exited = containers.filter(c => !c.protected && c.status.startsWith('Exited')).length
  const cleanup = history[0]?.action === 'cleanup' ? history[0] : undefined
  const logJob = history.find(row => row.id === logs?.request && row.target === logs?.container.id && row.action === 'logs')
  const logText = logJob && output.id === logJob.id ? output.text : ''
  const waiting = !failure && (!logJob || ['queued', 'running'].includes(logJob.status))
  const running = (c: Container) => /^Up\b/.test(c.status) && !c.status.includes('(Paused)')
  const visible = containers.filter(c => (!runningOnly || running(c)) &&
    [c.name, c.image, c.stack].join(' ').toLowerCase().includes(query.trim().toLowerCase()))
  const matches = (key: string, value: string) => value.toLowerCase().includes((filters[key] || '').trim().toLowerCase())
  const search = (key: string, placeholder: string) => <Input allowClear prefix={<SearchOutlined />}
    aria-label={placeholder} placeholder={placeholder} value={filters[key] || ''}
    onChange={e => setFilters({ ...filters, [key]: e.target.value })} />
  const stacks = (report.stacks ?? []).filter(name => matches('stacks', name))
  const actions = history.filter(row => (status === 'all' || row.status === status) &&
    matches('history', [row.name, row.actor, row.action, row.target, row.id].join(' ')))
  const controls = {
    start: <PlayCircleOutlined />, stop: <PoweroffOutlined />, restart: <ReloadOutlined />, remove: <DeleteOutlined />,
  }
  return <div className="nv-engine">
    <div className="nv-engine-bar">
      <span className="nv-engine-state" data-online={online}>{online ? 'Engine online' : 'Unavailable'}</span>
      <span>{containers.filter(running).length} of {containers.length} running</span>
      {!report.updated.startsWith('0001') && <time dateTime={report.updated}>Updated {new Date(report.updated).toLocaleTimeString()}</time>}
      <Popconfirm title={`Clean Docker on ${name}?`} disabled={disabled || !report.cleanup}
        description={<div style={{ maxWidth: 300 }}>
          Permanently remove all unprotected exited containers ({exited} currently listed) and their writable data,
          unused images and unused build cache across this machine. Running containers and volumes stay intact.
        </div>}
        okText="Clean Docker" okButtonProps={{ danger: true }} onConfirm={() => submit('unused', 'cleanup')}>
        <Button size="small" icon={<ClearOutlined />} disabled={disabled || !report.cleanup}
          loading={!!cleanup && ['queued', 'running'].includes(cleanup.status)}>Clean Docker</Button>
      </Popconfirm>
      <Button size="small" type="text" icon={<ReloadOutlined />} aria-label="Refresh Docker" onClick={() => refresh(v => v + 1)} />
    </div>
    {(data.orphans ?? []).map(stack => <div key={stack}>
      <Popconfirm title={`Remove orphan stack ${stack} on ${name}?`}
        description="Stops and removes all containers in this stack and deletes their writable layers. Volumes are retained."
        okText="Remove containers" okButtonProps={{ danger: true }} disabled={disabled}
        onConfirm={() => submit(stack, 'purge-stack')}>
        <Button danger disabled={disabled}>Remove orphan stack {stack}</Button>
      </Popconfirm>
    </div>)}
    {history[0]?.action === 'purge-stack' && ['failed', 'expired'].includes(history[0].status) &&
      <Alert type="warning" title="Stack cleanup incomplete"
        description="Check Docker availability and protected containers. Retry from Trash for a project or use Remove orphan stack if its project record is gone." />}
    {history[0]?.action === 'purge-stack' && history[0].status === 'done' &&
      <Alert type="success" title={`Verified no containers remain for ${history[0].target}. Volumes were retained.`} />}
    {online && !report.cleanup && <Typography.Text type="secondary">Update the machine agent to enable Docker cleanup.</Typography.Text>}
    {cleanup?.status === 'done' && output.id === cleanup.id &&
      <Alert type="success" title="Docker cleanup complete" description={output.text} />}
    {!online && <Alert type="info" title={id === "__host__" ? "Start the local-agent Compose profile to manage this host." : "Check the machine agent and Docker Engine. Previous readings may be stale."} />}
    {failure && !logs && <Alert type="error" title={failure} />}
    {history[0] && history[0].action !== 'logs' && <Typography.Text className="nv-latest"  type="secondary">Latest action · {history[0].name} · {history[0].action} · {history[0].status}</Typography.Text>}
    <Drawer title={<Space><CodeOutlined />Container logs</Space>} placement="right"
      size="min(680px, 100vw)" open={!!logs} onClose={() => { setLogs(undefined); setFailure('') }} destroyOnHidden
      styles={{ body: { display: 'flex', flexDirection: 'column', gap: 14, padding: 18 } }}>
      {logs && <>
        <div style={{ overflowWrap: 'anywhere' }}>
          <Typography.Text strong>{logs.container.name}</Typography.Text><br />
          <Typography.Text type="secondary">{logs.container.image}</Typography.Text>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
          <Typography.Text type="secondary">Last 100 lines{logJob?.status === 'done' && ' / ' + new Date(logJob.updated).toLocaleTimeString()}</Typography.Text>
          <Space>
            {logText && <Typography.Text copyable={{ text: logText }}>Copy</Typography.Text>}
            <Button icon={<ReloadOutlined />} loading={waiting} disabled={disabled || waiting}
              onClick={() => submit(logs.container.id, 'logs', logs.container)}>Refresh</Button>
          </Space>
        </div>
        {failure ? <Alert type="error" title={failure} /> :
          waiting ? <Space role="status"><Spin size="small" />Waiting for the machine to return logs...</Space> :
          logJob?.status === 'failed' ? <Alert type="error" title="Could not read logs" description={logText} /> :
          !logText ? <Alert type="info" title="This log snapshot is no longer available. Refresh to request it again." /> :
          <pre tabIndex={0} aria-label="Container log output" style={{
            flex: 1, minHeight: 0, margin: 0, padding: 16, borderRadius: 10, overflow: 'auto',
            background: '#0b1120', color: '#dbeafe', font: '13px/1.65 Consolas, monospace',
            whiteSpace: 'pre-wrap', overflowWrap: 'anywhere',
          }}>{logText}</pre>}
      </>}
    </Drawer>
    {history[0]?.status === 'failed' && history[0].action !== 'logs' && output.id === history[0].id && output.text &&
      <Alert type="error" title="Docker action failed" description={output.text} />}
    <DockerTabs items={[
      { key: 'containers', label: 'Containers', count: containers.length, children: <>
        <div className="nv-engine-tools">
          <Input allowClear prefix={<SearchOutlined />} placeholder="Find a container, image or stack"
            aria-label="Search containers" value={query} onChange={e => setQuery(e.target.value)} />
          <Button aria-pressed={runningOnly} type={runningOnly ? 'primary' : 'default'}
            onClick={() => setRunningOnly(!runningOnly)}>Running only</Button>
        </div>
        <div className="nv-containers">
          {visible.map(c => {
            const active = running(c)
            const state = !online ? 'stale' : c.status.includes('unhealthy') ? 'warning' : active ? 'active' : 'idle'
            return <article className="nv-container" key={c.id} data-state={state}>
              <div className="nv-container-name">
                <span className="nv-container-icon"><ContainerOutlined /></span>
                <div><strong>{c.name}</strong><code>{c.image}</code>{c.stack && <small>Stack / {c.stack}</small>}</div>
              </div>
              <div className="nv-container-state">{c.status}</div>
              <div className="nv-container-actions">
                {c.protected ? <span><LockOutlined /> Protected</span> : <>
                  <Button size="small" type="text" icon={<CodeOutlined />} disabled={disabled} onClick={() => submit(c.id, 'logs', c)} title="Last 100 lines">Logs</Button>
                  {(Object.keys(controls) as Array<keyof typeof controls>).map(action =>
                    <Popconfirm key={action} title={action + ' ' + c.name + '?'} description={action === 'remove' ? 'Removes a stopped container and its writable layer.' : undefined}
                      onConfirm={() => submit(c.id, action)} disabled={disabled}>
                      <Button type="text" size="small" icon={controls[action]} title={action} aria-label={action + ' ' + c.name}
                        danger={action === 'remove'} disabled={disabled || (active && ['start', 'remove'].includes(action))} />
                    </Popconfirm>)}
                </>}
              </div>
              {c.usage && <div className="nv-container-metrics">{c.usage.split(/(?<=CPU|RAM) \/ /).map((item, i) => <span key={i}>{item}</span>)}</div>}
            </article>
          })}
          {!visible.length && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={containers.length ? 'No matching containers' : 'No containers reported'} />}
        </div>
      </> },
      ...(['images', 'volumes', 'networks'] as const).map(key => {
        const type = key.slice(0, -1)
        const label = key[0].toUpperCase() + key.slice(1)
        const name = draft[key]?.trim() || ''
        const isImage = key === 'images'
        const action = isImage ? 'pull' : 'create-' + type
        const Icon = { images: AppstoreOutlined, volumes: DatabaseOutlined, networks: PartitionOutlined }[key]
        const resources = report[key] ?? []
        const rows = resources.filter(item => matches(key, item))
        return {
          key, label, count: resources.length,
          children: <>
            <div className="nv-engine-tools">
              {search(key, 'Search ' + key)}
              <Button type="primary" icon={isImage ? <DownloadOutlined /> : <PlusOutlined />} disabled={disabled}
                aria-expanded={creating === key} onClick={() => setCreating(creating === key ? '' : key)}>
                {isImage ? 'Pull image' : 'Create ' + type}
              </Button>
            </div>
            {creating === key && <div className="nv-create-resource">
              <Input autoFocus aria-label={type + ' name'} value={draft[key] || ''}
                placeholder={isImage ? 'registry.example.com/app:tag' : 'New ' + type + ' name'}
                onChange={e => setDraft({ ...draft, [key]: e.target.value })}
                onPressEnter={() => { if (!disabled && name) void submit(name, action) }} />
              <Button onClick={() => setCreating('')}>Cancel</Button>
              <Button type="primary" disabled={disabled || !name} onClick={() => submit(name, action)}>{isImage ? 'Pull' : 'Create'}</Button>
            </div>}
            <div className="nv-resource-list">
              {rows.map((item, i) => {
                const [target, detail] = item.split(' | ')
                const locked = disabled || target.includes('<none>')
                return <article className="nv-resource" key={item + i}>
                  <span className="nv-resource-symbol"><Icon /></span>
                  <div className="nv-resource-title"><strong>{target}</strong>
                    {detail && <small>{isImage ? 'Size' : 'Driver'} / {detail}</small>}
                  </div>
                  <Popconfirm title={'Remove ' + target + '?'} description={key === 'volumes' ? 'Permanently deletes all data in this volume.' : undefined}
                    disabled={locked} onConfirm={() => submit(target, 'remove-' + type)}>
                    <Button type="text" danger disabled={locked} icon={<DeleteOutlined />} aria-label={'Remove ' + target} title={'Remove ' + type} />
                  </Popconfirm>
                </article>
              })}
              {!rows.length && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={resources.length ? 'No matching ' + key : 'No ' + key + ' reported'} />}
            </div>
            {!isImage && <div className="nv-resource-note"><LockOutlined /> Only unused {key} created through NanoVercel can be removed.</div>}
          </>,
        }
      }),
      { key: 'stacks', label: 'Compose', count: report.stacks?.length ?? 0, children: <>
        <div className="nv-engine-tools">{search('stacks', 'Search Compose stacks')}</div>
        <div className="nv-resource-list">
          {stacks.map(name => {
            const members = containers.filter(c => c.stack === 'nv-stack-' + name)
            return <article key={name} className="nv-resource nv-compose">
              <span className="nv-resource-symbol"><ClusterOutlined /></span>
              <div className="nv-resource-title"><strong>{name}</strong>
                <small>{members.length ? members.filter(running).length + ' of ' + members.length + ' containers running' : 'No containers reported'}</small>
              </div>
              <Space wrap>
                {['up', 'stop', 'restart'].map(op => <Popconfirm key={op} title={(op === 'up' ? 'Deploy' : op) + ' ' + name + '?'}
                  onConfirm={() => submit(name, 'stack-' + op)} disabled={disabled}>
                  <Button type={op === 'up' ? 'primary' : 'default'} disabled={disabled}>
                    {op === 'up' ? 'Deploy / update' : op === 'stop' ? 'Stop' : 'Restart'}
                  </Button>
                </Popconfirm>)}
              </Space>
            </article>
          })}
          {!stacks.length && <Empty image={<ClusterOutlined />} styles={{ image: { height: 46, fontSize: 34 } }}
            description={report.stacks?.length ? 'No matching stacks' : 'No approved Compose stacks'}>
            {!report.stacks?.length && <Typography.Text type="secondary">Approved stacks from the Linux machine agent appear here.</Typography.Text>}
          </Empty>}
        </div>
      </> },
      { key: 'history', label: 'Audit history', count: history.length, children: <>
        <div className="nv-engine-tools">
          {search('history', 'Search actions, users or targets')}
          <Select aria-label="Filter audit status" value={status} onChange={setStatus}
            options={['all', 'done', 'running', 'queued', 'failed', 'expired', 'cancelled'].map(value => ({
              value, label: value === 'all' ? 'All statuses' : value[0].toUpperCase() + value.slice(1),
            }))} />
        </div>
        <div className="nv-audit">
          {actions.map(row => <details key={row.id} data-status={row.status}>
            <summary>
              <div className="nv-resource-title">
                <strong>{row.action.replaceAll('-', ' ')} / {row.name}</strong>
                <small>{row.actor} &middot; {new Date(row.updated).toLocaleString()}</small>
              </div>
              <Tag color={row.status === 'done' ? 'success' : ['expired','failed'].includes(row.status) ? 'error' : 'processing'}>{row.status}</Tag>
            </summary>
            <dl>
              <dt>Queued</dt><dd>{new Date(row.created).toLocaleString()}</dd>
              {row.claimed && <><dt>Claimed</dt><dd>{new Date(row.claimed).toLocaleString()}</dd></>}
              {!['queued', 'running'].includes(row.status) && <><dt>Finished</dt><dd>{new Date(row.updated).toLocaleString()}</dd></>}
              <dt>Request</dt><dd><code>{row.id}</code></dd>
              <dt>Target</dt><dd><code>{row.target}</code></dd>
            </dl>
            <Space wrap>
              {row.status === 'queued' && <Popconfirm title="Cancel this queued Docker action?" onConfirm={() => submit(row.id, 'cancel-job')}>
                <Button size="small" disabled={sending}>Cancel</Button>
              </Popconfirm>}
              {['failed', 'cancelled'].includes(row.status) && ['start','stop','restart','pull','stack-up','stack-restart','stack-stop'].includes(row.action) &&
                <Popconfirm title={`Retry ${row.action} on ${row.name}?`} onConfirm={() => submit(row.target, row.action)}>
                  <Button size="small" disabled={disabled}>Retry</Button>
                </Popconfirm>}
              {!['queued','running'].includes(row.status) && <Popconfirm title="Delete this audit entry?" description="This permanently removes the record only." onConfirm={() => submit(row.id, 'delete-job')}>
                <Button size="small" danger disabled={sending}>Delete record</Button>
              </Popconfirm>}
            </Space>
          </details>)}
          {!actions.length && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={history.length ? 'No matching actions' : 'No actions recorded yet'} />}
        </div>
      </> },
    ]} />
  </div>
}

