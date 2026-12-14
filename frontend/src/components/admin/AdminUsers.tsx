import { tableLoader } from '../shared/tableLoader'
import { useEffect, useState } from 'react'
import { Alert, Button, Card, Checkbox, Flex, Input, Select, Table, Tag, Typography, message } from 'antd'
import { DownloadOutlined, ReloadOutlined, SearchOutlined } from '@ant-design/icons'

type Account = {
  id: string
  email: string
  github: string
  workspace: string
  role: string
  createdAt: string
  lastLoginAt: string
  logins: number
  method: string
  optInAt: string
}

const date = (value: string) => value ? new Date(value).toLocaleString() : 'Not recorded'
const subscribed = (user: Account) => Boolean(user.email && user.optInAt)

async function directory(signal?: AbortSignal): Promise<Account[]> {
  const response = await fetch('/api/admin/users', { cache: 'no-store', signal })
  if (!response.ok) throw Error()
  const data = await response.json()
  if (!Array.isArray(data.users)) throw Error()
  return data.users
}

export function AdminUsers() {
  const [users, setUsers] = useState<Account[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [revision, setRevision] = useState(0)
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState('all')

  useEffect(() => {
    const controller = new AbortController()
    directory(controller.signal).then(rows => {
      if (!controller.signal.aborted) { setUsers(rows); setError(false) }
    }).catch(() => {
      if (!controller.signal.aborted) { setUsers([]); setError(true) }
    }).finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [revision])

  const query = search.trim().toLowerCase()
  const matches = (u: Account) => [u.email, u.github, u.workspace].some(v => v.toLowerCase().includes(query))
  const filtered = users.filter(u => matches(u) && (filter === 'all' || subscribed(u)))
  const count = filtered.filter(subscribed).length

  async function exportContacts() {
    try {
      // Recheck preferences in case someone unsubscribed while this tab was open.
      const current = await directory()
      setUsers(current)
      const emails = [...new Set(current.filter(u => matches(u) && subscribed(u)).map(u => u.email))]
      if (!emails.length) return message.info('No matching subscribers.')
      const lines = emails.map(email => {
        const value = /^[=+@-]/.test(email) ? "'" + email : email
        return '"' + value.replaceAll('"', '""') + '"'
      })
      const link = document.createElement('a')
      link.href = URL.createObjectURL(new Blob([['email', ...lines].join('\r\n')], { type: 'text/csv;charset=utf-8' }))
      link.download = 'nanovercel-subscribers.csv'
      link.click()
      setTimeout(() => URL.revokeObjectURL(link.href), 1000)
    } catch { message.error('Could not verify subscriptions. No file was exported.') }
  }

  return <Card title="Users" extra={<Button icon={<ReloadOutlined />} loading={loading}
    onClick={() => { setLoading(true); setRevision(n => n + 1) }}>Refresh</Button>}>
    <Flex vertical gap={16}>
      <Flex wrap gap={12}>
        <Input prefix={<SearchOutlined />} allowClear placeholder="Search email, GitHub or workspace"
          aria-label="Search users" style={{ maxWidth: 320 }} onChange={e => setSearch(e.target.value)} />
        <Select aria-label="Filter users" value={filter} onChange={setFilter} options={[
          { value: 'all', label: 'All users' }, { value: 'subscribed', label: 'Marketing subscribers' },
        ]} style={{ width: 200 }} />
        <Button type="primary" icon={<DownloadOutlined />} disabled={!count || loading} onClick={exportContacts}>
          Export subscribers ({count})
        </Button>
      </Flex>
      {error && <Alert type="error" title="Could not load users. Try refreshing." />}
      <Typography.Text type="secondary">Sign-ins include registration and are counted from when tracking began. Only opted-in emails are exported.</Typography.Text>
      <Table<Account> rowKey="id" size="small" loading={tableLoader(loading)} dataSource={filtered} scroll={{ x: 970 }}
        pagination={{ pageSize: 10, showSizeChanger: false, showTotal: n => n + ' users' }}
        columns={[
          { title: 'Account', render: (_, u) => <div>{u.email || (u.github ? '@' + u.github : u.id)}
            <div><Typography.Text type="secondary">{u.workspace} · {u.role}</Typography.Text></div></div> },
          { title: 'Joined', dataIndex: 'createdAt', render: date },
          { title: 'Last sign-in', dataIndex: 'lastLoginAt', defaultSortOrder: 'descend',
            sorter: (a,b) => a.lastLoginAt.localeCompare(b.lastLoginAt),
            render: (v,u) => <>{date(v)}<div>{u.method}</div></> },
          { title: 'Sign-ins', dataIndex: 'logins', sorter: (a,b) => a.logins - b.logins },
          { title: 'Marketing email', render: (_,u) => subscribed(u)
            ? <><Tag color="green">Subscribed</Tag><div>{date(u.optInAt)}</div></>
            : <Tag>{u.email ? 'Not subscribed' : 'No email'}</Tag> },
        ]} />
    </Flex>
  </Card>
}

export const marketingLabel = 'Email me NanoVercel product updates and offers.'

export function EmailPreferences() {
  const [enabled, setEnabled] = useState<boolean>()
  const [saving, setSaving] = useState(false)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    fetch('/api/account/marketing', { signal: controller.signal }).then(async res => {
      if (!res.ok) throw Error()
      setEnabled((await res.json()).enabled)
    }).catch(() => { if (!controller.signal.aborted) setFailed(true) })
    return () => controller.abort()
  }, [])
  async function update(value: boolean) {
    setSaving(true)
    try {
      const res = await fetch('/api/account/marketing', {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enabled: value }),
      })
      if (!res.ok) throw Error()
      setEnabled((await res.json()).enabled)
      message.success('Email preference saved')
    } catch { message.error('Could not save your preference. Please retry.') }
    finally { setSaving(false) }
  }
  return <Card title="Email preferences" loading={!failed && enabled === undefined}>
    {failed ? <Alert type="error" title="Could not load email preferences. Reload to retry." /> :
      <Checkbox disabled={saving} checked={enabled} onChange={e => void update(e.target.checked)}>{marketingLabel}</Checkbox>}
  </Card>
}
