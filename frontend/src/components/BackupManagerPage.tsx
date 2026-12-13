import React, { useEffect, useState } from 'react';
import { Button, Card, Form, InputNumber, message, Popconfirm, Select, Space, Switch, Table, Tag, Typography } from 'antd';
import { DeleteOutlined, PlayCircleOutlined, ReloadOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import type { MachineRecord, Project } from '../types';

const { Text } = Typography;

type BackupSchedule = {
  id: string;
  projectId: string;
  machineId: string;
  frequency: 'daily' | 'weekly' | 'monthly';
  hour: number;
  retention: number;
  enabled: boolean;
  lastRun?: string;
  nextRun: string;
};

type BackupJob = {
  id: string;
  projectId: string;
  machineId: string;
  status: string;
  queuedAt: string;
  finishedAt?: string;
  name?: string;
  size?: string;
  error?: string;
};

interface BackupManagerPageProps {
  projects: Project[];
  machines: MachineRecord[];
  includeHost?: boolean;
}

export const BackupManagerPage: React.FC<BackupManagerPageProps> = ({ projects, machines, includeHost = false }) => {
  const [form] = Form.useForm();
  const [schedules, setSchedules] = useState<BackupSchedule[]>([]);
  const [jobs, setJobs] = useState<BackupJob[]>([]);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);

  const refresh = async () => {
    setLoading(true);
    try {
      const response = await fetch('/api/backups/projects');
      const body = await response.json();
      if (!response.ok) throw new Error(body?.error || 'Could not load backup schedules');
      setSchedules(Array.isArray(body.schedules) ? body.schedules : []);
      setJobs(Array.isArray(body.jobs) ? body.jobs : []);
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not load backup schedules');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => { void refresh(); }, []);

  const save = async (values: { projectId: string; machineId: string; frequency: string; hour: number; retention: number; enabled?: boolean; runNow?: boolean }) => {
    setSaving(true);
    try {
      const response = await fetch('/api/backups/projects', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(values),
      });
      const body = await response.json();
      if (!response.ok) throw new Error(body?.error || 'Could not save backup schedule');
      message.success(values.runNow ? 'Backup scheduled and queued' : 'Backup schedule saved');
      form.resetFields(['projectId', 'machineId', 'runNow']);
      await refresh();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not save backup schedule');
    } finally {
      setSaving(false);
    }
  };

  const remove = async (id: string) => {
    const response = await fetch(`/api/backups/projects?id=${encodeURIComponent(id)}`, { method: 'DELETE' });
    if (!response.ok) {
      message.error((await response.json().catch(() => null))?.error || 'Could not remove schedule');
      return;
    }
    message.success('Backup schedule removed');
    await refresh();
  };

  const projectName = (id: string) => projects.find((project) => project.id === id)?.name || id;
  const machineName = (id: string) => id === '__host__' ? 'NanoVercel Control Plane' : machines.find((machine) => machine.id === id)?.name || id || 'Host';
  const selectedProject = Form.useWatch('projectId', form) as string | undefined;
  const selectedProjectRecord = selectedProject ? projects.find((project) => project.id === selectedProject) : undefined;
  const projectMachineId = selectedProjectRecord?.machineId || '';
  const availableMachines = selectedProject
    ? machines.filter((machine) => machine.id === projectMachineId)
    : machines;
  const machineOptions = [...availableMachines.map((machine) => ({ value: machine.id, label: `${machine.name} · ${machine.status}` }))];
  if (includeHost && !projectMachineId && selectedProject) machineOptions.unshift({ value: '__host__', label: 'NanoVercel Control Plane · Local' });

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card title={<span><SafetyCertificateOutlined /> Project backups</span>} extra={<Button icon={<ReloadOutlined />} onClick={() => void refresh()} loading={loading}>Refresh</Button>}>
        <Text type="secondary">Backups are created on the project’s selected machine. Offline machines keep the job queued until they reconnect.</Text>
        <Form form={form} layout="vertical" onFinish={save} initialValues={{ frequency: 'daily', hour: 2, retention: 14, enabled: true, runNow: false }} style={{ marginTop: 18 }}>
          <Space wrap align="start" style={{ width: '100%' }}>
            <Form.Item name="projectId" label="Project" rules={[{ required: true }]} style={{ minWidth: 220 }}>
              <Select showSearch optionFilterProp="label" placeholder="Choose a project" options={projects.map((project) => ({ value: project.id, label: project.name }))} onChange={(id) => {
                const machineId = projects.find((project) => project.id === id)?.machineId;
                form.setFieldValue('machineId', machineId || (includeHost ? '__host__' : undefined));
              }} />
            </Form.Item>
            <Form.Item name="machineId" label="Machine" rules={[{ required: true }]} style={{ minWidth: 220 }}>
              <Select placeholder="Selected deployment machine" options={machineOptions} />
            </Form.Item>
            <Form.Item name="frequency" label="Frequency" rules={[{ required: true }]}>
              <Select options={[{ value: 'daily', label: 'Every day' }, { value: 'weekly', label: 'Every week' }, { value: 'monthly', label: 'Every month' }]} />
            </Form.Item>
            <Form.Item name="hour" label="UTC hour" rules={[{ required: true }]}>
              <InputNumber min={0} max={23} />
            </Form.Item>
            <Form.Item name="retention" label="Keep archives" rules={[{ required: true }]}>
              <InputNumber min={1} max={100} />
            </Form.Item>
          </Space>
          <Space wrap>
            <Form.Item name="enabled" valuePropName="checked" noStyle><Switch checkedChildren="Enabled" unCheckedChildren="Paused" /></Form.Item>
            <Form.Item name="runNow" valuePropName="checked" noStyle><Switch checkedChildren="Run now" unCheckedChildren="Schedule only" /></Form.Item>
            <Button type="primary" htmlType="submit" loading={saving}>Save backup schedule</Button>
          </Space>
        </Form>
      </Card>

      <Card title="Schedules">
        <Table<BackupSchedule> rowKey="id" loading={loading} dataSource={schedules} pagination={false} locale={{ emptyText: 'No project backup schedules yet' }} columns={[
          { title: 'Project', render: (_, record) => projectName(record.projectId) },
          { title: 'Machine', render: (_, record) => machineName(record.machineId) },
          { title: 'Plan', render: (_, record) => `${record.frequency} at ${String(record.hour).padStart(2, '0')}:00 UTC` },
          { title: 'Next run', render: (_, record) => new Date(record.nextRun).toLocaleString() },
          { title: 'Status', render: (_, record) => <Tag color={record.enabled ? 'green' : 'default'}>{record.enabled ? 'Enabled' : 'Paused'}</Tag> },
          { title: 'Action', render: (_, record) => <Popconfirm title="Remove this backup schedule?" onConfirm={() => void remove(record.id)}><Button danger type="text" icon={<DeleteOutlined />} aria-label="Remove backup schedule" /></Popconfirm> },
        ]} />
      </Card>

      <Card title={<span><PlayCircleOutlined /> Backup activity</span>}>
        <Table<BackupJob> rowKey="id" loading={loading} dataSource={jobs.slice(0, 20)} pagination={false} locale={{ emptyText: 'No backup runs yet' }} columns={[
          { title: 'Project', render: (_, record) => projectName(record.projectId) },
          { title: 'Machine', render: (_, record) => machineName(record.machineId) },
          { title: 'Queued', render: (_, record) => new Date(record.queuedAt).toLocaleString() },
          { title: 'Status', render: (_, record) => <Tag color={record.status === 'ready' ? 'green' : record.status === 'failed' ? 'red' : 'processing'}>{record.status}</Tag> },
          { title: 'Archive', render: (_, record) => record.name ? `${record.name} (${record.size || 'size unavailable'})` : record.error || 'Waiting for machine' },
        ]} />
      </Card>
    </Space>
  );
};
