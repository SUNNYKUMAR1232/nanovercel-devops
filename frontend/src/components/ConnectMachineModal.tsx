import { useState } from 'react'
import { Alert, Button, Form, Input, Modal, Select, Typography, message } from 'antd'
import { CopyOutlined } from '@ant-design/icons'

export function Installation({ command }: { command: string }) {
  if (!command) return <Alert type="info" showIcon title="An HTTPS control plane domain is required"
    description="Open NanoVercel through a reachable HTTPS domain. Then open this machine in Resources to get the installation command. Localhost is not reachable from a remote machine." />
  return <>
    <Typography.Paragraph>Run this once on the Linux host with systemd. The agent will connect to {window.location.host}. Keep the command private because it contains the agent credential.</Typography.Paragraph>
    <Button icon={<CopyOutlined />} onClick={async () => {
      try {
        await navigator.clipboard.writeText(command)
        message.success('Installation command copied')
      } catch {
        message.error('Allow clipboard access for this site and try again.')
      }
    }}>Copy agent installation command</Button>
  </>
}

export function ConnectMachineModal({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [command, setCommand] = useState<string>()
  async function register(values: { name: string; provider: string }) {
    if (saving) return
    setSaving(true)
    setError('')
    try {
      const response = await fetch('/api/machines', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...values, name: values.name.trim() }),
      })
      const body = await response.json()
      if (!response.ok || !body.ok) throw new Error(body.error || 'Could not add this machine.')
      setCommand(body.installCmd || '')
      onCreated()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Registration failed. Please retry.')
    } finally {
      setSaving(false)
    }
  }
  return <Modal open title={command === undefined ? 'Add machine' : 'Machine registered'}
    onCancel={onClose} closable={!saving} keyboard={!saving} mask={{ closable: !saving }} footer={null}>
    {command === undefined ?
      <Form layout="vertical" onFinish={register} initialValues={{ provider: 'vps' }} requiredMark={false}>
        <Typography.Paragraph type="secondary">Connect a Linux machine with systemd using the NanoVercel agent.</Typography.Paragraph>
        <Form.Item name="name" label="Machine name" rules={[{ required: true, whitespace: true, message: 'Enter a machine name.' }]}>
          <Input maxLength={80} placeholder="production-01" />
        </Form.Item>
        <Form.Item name="provider" label="Provider">
          <Select options={[
            { value: 'vps', label: 'VPS or bare metal' }, { value: 'aws', label: 'AWS EC2 / Lightsail' },
            { value: 'oracle', label: 'Oracle Cloud' }, { value: 'local', label: 'Local Linux / WSL2' },
          ]} />
        </Form.Item>
        {error && <Alert type="error" title={error} />}
        <Button type="primary" htmlType="submit" block loading={saving}>Register machine</Button>
      </Form> : <>
        <Installation command={command} />
        <Button type="primary" block style={{ marginTop: 18 }} onClick={onClose}>Done</Button>
      </>}
  </Modal>
}
