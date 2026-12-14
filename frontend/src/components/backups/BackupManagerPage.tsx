import React, { useEffect, useMemo, useState } from 'react';
import { Button, Card, Drawer, Empty, Form, InputNumber, message, Popconfirm, Select, Space, Switch, Table, Tag, Typography } from 'antd';
import { CheckCircleOutlined, CloudDownloadOutlined, CloudServerOutlined, DeleteOutlined, HistoryOutlined, PlayCircleOutlined, PlusOutlined, ReloadOutlined, SettingOutlined } from '@ant-design/icons';
import type { MachineRecord, Project } from '../../types';
import './backupManager.css';

const { Text, Title } = Typography;
type BackupSchedule = { id: string; projectId: string; machineId: string; frequency: 'daily' | 'weekly' | 'monthly'; hour: number; retention: number; enabled: boolean; lastRun?: string; nextRun: string };
type BackupJob = { id: string; projectId: string; machineId: string; status: string; queuedAt: string; finishedAt?: string; name?: string; size?: string; error?: string };
interface BackupManagerPageProps { machines: MachineRecord[]; includeHost?: boolean; }

const formatDate = (value?: string) => value ? new Date(value).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' }) : 'Not run yet';
const frequencyLabel = (frequency: BackupSchedule['frequency']) => ({ daily: 'Every day', weekly: 'Every week', monthly: 'Every month' }[frequency]);

export const BackupManagerPage: React.FC<BackupManagerPageProps> = ({ machines, includeHost = false }) => {
  const [form] = Form.useForm();
  const [schedules, setSchedules] = useState<BackupSchedule[]>([]);
  const [jobs, setJobs] = useState<BackupJob[]>([]);
  const [backupProjects, setBackupProjects] = useState<Project[] | null>(null);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [showPolicy, setShowPolicy] = useState(false);

  const refresh = async () => {
    setLoading(true);
    try {
      const response = await fetch('/api/backups/projects');
      const body = await response.json();
      if (!response.ok) throw new Error(body?.error || 'Could not load backup schedules');
      setSchedules(Array.isArray(body.schedules) ? body.schedules : []);
      setJobs(Array.isArray(body.jobs) ? body.jobs : []);
      setBackupProjects(Array.isArray(body.projects) ? body.projects : []);
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not load backup schedules');
    } finally { setLoading(false); }
  };
  useEffect(() => { void refresh(); }, []);

  const save = async (values: { projectId: string; machineId: string; frequency: string; hour: number; retention: number; enabled?: boolean; runNow?: boolean }) => {
    setSaving(true);
    try {
      const response = await fetch('/api/backups/projects', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(values) });
      const body = await response.json();
      if (!response.ok) throw new Error(body?.error || 'Could not save backup schedule');
      message.success(values.runNow ? 'Backup policy saved and run queued' : 'Backup policy saved');
      form.resetFields(); setShowPolicy(false); await refresh();
    } catch (error) { message.error(error instanceof Error ? error.message : 'Could not save backup schedule'); }
    finally { setSaving(false); }
  };
  const remove = async (id: string) => {
    const response = await fetch(`/api/backups/projects?id=${encodeURIComponent(id)}`, { method: 'DELETE' });
    if (!response.ok) { message.error((await response.json().catch(() => null))?.error || 'Could not remove policy'); return; }
    message.success('Backup policy removed'); await refresh();
  };
  const visibleProjects = backupProjects || [];
  const projectName = (id: string) => visibleProjects.find((project) => project.id === id)?.name || id;
  const machineName = (id: string) => id === '__host__' ? 'Control plane' : machines.find((machine) => machine.id === id)?.name || id || 'Host';
  const selectedProject = Form.useWatch('projectId', form) as string | undefined;
  const selectedProjectRecord = selectedProject ? visibleProjects.find((project) => project.id === selectedProject) : undefined;
  const projectMachineId = selectedProjectRecord?.machineId || '';
  const availableMachines = selectedProject ? machines.filter((machine) => machine.id === projectMachineId) : machines;
  const machineOptions = [...availableMachines.map((machine) => ({ value: machine.id, label: `${machine.name} · ${machine.status}` }))];
  if (includeHost && !projectMachineId && selectedProject) machineOptions.unshift({ value: '__host__', label: 'Control plane · Local' });
  const readyJobs = jobs.filter((job) => job.status === 'ready').length;
  const queuedJobs = jobs.filter((job) => job.status === 'queued' || job.status === 'running').length;
  const latestJob = jobs[0];
  const protectedProjects = useMemo(() => new Set(schedules.map((schedule) => schedule.projectId)).size, [schedules]);
  const openPolicy = (projectId?: string) => {
    form.resetFields();
    form.setFieldsValue({ frequency: 'daily', hour: 2, retention: 14, enabled: true, runNow: false });
    if (projectId) {
      const project = visibleProjects.find((item) => item.id === projectId);
      form.setFieldsValue({ projectId, machineId: project?.machineId || (includeHost ? '__host__' : undefined) });
    }
    setShowPolicy(true);
  };

  return <div className="nv-backup-page">
    <section className="nv-backup-hero">
      <div><div className="nv-backup-eyebrow"><CloudDownloadOutlined /> DATA PROTECTION</div><Title level={2}>Project backups</Title><Text>Protect each deployed app on the machine where it runs.</Text></div>
      <Space wrap><Button icon={<ReloadOutlined />} onClick={() => void refresh()} loading={loading}>Refresh</Button><Button type="primary" icon={<PlusOutlined />} onClick={() => openPolicy()}>New policy</Button></Space>
    </section>
    <div className="nv-backup-stat-grid">
      <Card className="nv-backup-stat"><Text>Protected projects</Text><strong>{protectedProjects}</strong><small>of {visibleProjects.length} deployed</small></Card>
      <Card className="nv-backup-stat"><Text>Active policies</Text><strong>{schedules.filter((schedule) => schedule.enabled).length}</strong><small>{schedules.length} total policies</small></Card>
      <Card className="nv-backup-stat"><Text>Completed runs</Text><strong>{readyJobs}</strong><small>archives available</small></Card>
      <Card className="nv-backup-stat"><Text>Queue</Text><strong>{queuedJobs}</strong><small>{queuedJobs ? 'waiting for a machine' : 'all machines caught up'}</small></Card>
    </div>
    <div className="nv-backup-layout">
      <Card className="nv-backup-panel nv-backup-policies" title={<span><CloudServerOutlined /> Project protection</span>} extra={<Tag color={schedules.length ? 'blue' : 'default'}>{protectedProjects}/{visibleProjects.length} protected</Tag>}>
        {visibleProjects.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="No deployed projects yet" /> : <div className="nv-backup-project-grid">
          {visibleProjects.map((project) => {
            const policy = schedules.find((schedule) => schedule.projectId === project.id);
            return <article className={`nv-backup-project-card ${policy ? 'is-protected' : 'is-unprotected'}`} key={project.id}>
              <div className="nv-backup-project-card-top"><div className="nv-backup-project-mark"><CloudDownloadOutlined /></div><Tag color={policy?.enabled ? 'green' : policy ? 'orange' : 'default'}>{policy?.enabled ? 'Protected' : policy ? 'Paused' : 'Needs policy'}</Tag></div>
              <strong className="nv-backup-project-name">{project.name}</strong>
              <Text type="secondary"><CloudServerOutlined /> {machineName(policy?.machineId || project.machineId || (includeHost ? '__host__' : ''))}</Text>
              {policy ? <><div className="nv-backup-project-plan"><HistoryOutlined /> {frequencyLabel(policy.frequency)} · {String(policy.hour).padStart(2, '0')}:00 UTC</div><Text type="secondary">Next run {formatDate(policy.nextRun)}</Text><div className="nv-backup-project-actions"><Popconfirm title="Remove this backup policy?" description="Existing archives remain on the machine." onConfirm={() => void remove(policy.id)}><Button size="small" danger type="text" icon={<DeleteOutlined />}>Remove</Button></Popconfirm></div></> : <Button className="nv-backup-project-cta" type="dashed" icon={<PlusOutlined />} onClick={() => openPolicy(project.id)}>Protect project</Button>}
            </article>;
          })}
        </div>}
      </Card>
      <Card className="nv-backup-panel nv-backup-next" title={<span><CheckCircleOutlined /> Latest activity</span>}>
        {latestJob ? <><div className="nv-backup-next-status"><Tag color={latestJob.status === 'ready' ? 'green' : latestJob.status === 'failed' ? 'red' : 'processing'}>{latestJob.status}</Tag><strong>{projectName(latestJob.projectId)}</strong></div><Text type="secondary">{latestJob.name || latestJob.error || 'Waiting for the selected machine'}</Text><div className="nv-backup-next-row"><span>Queued</span><strong>{formatDate(latestJob.queuedAt)}</strong></div><div className="nv-backup-next-row"><span>Machine</span><strong>{machineName(latestJob.machineId)}</strong></div><div className="nv-backup-next-row"><span>Archive size</span><strong>{latestJob.size || '—'}</strong></div></> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="No backup runs yet" />}
      </Card>
    </div>
    <Card className="nv-backup-panel" title={<span><PlayCircleOutlined /> Backup activity</span>} extra={<Text type="secondary">Most recent 20 runs</Text>}>
      <Table<BackupJob> rowKey="id" loading={loading} dataSource={jobs.slice(0, 20)} pagination={false} locale={{ emptyText: 'No backup runs yet' }} columns={[{ title: 'Project', render: (_, record) => <Text strong>{projectName(record.projectId)}</Text> }, { title: 'Machine', render: (_, record) => machineName(record.machineId) }, { title: 'Queued', render: (_, record) => formatDate(record.queuedAt) }, { title: 'Status', render: (_, record) => <Tag color={record.status === 'ready' ? 'green' : record.status === 'failed' ? 'red' : 'processing'}>{record.status}</Tag> }, { title: 'Archive', render: (_, record) => record.name ? `${record.name} · ${record.size || 'size unavailable'}` : record.error || 'Waiting for machine' }]} />
    </Card>
    <Drawer className="nv-backup-policy-drawer" title={<span><SettingOutlined /> New protection policy</span>} open={showPolicy} onClose={() => setShowPolicy(false)} width={440} footer={null}>
      <Text type="secondary">The policy is pinned to the project’s current deployment machine. Offline machines will run it when they reconnect.</Text>
      <Form form={form} layout="vertical" onFinish={save} initialValues={{ frequency: 'daily', hour: 2, retention: 14, enabled: true, runNow: false }} style={{ marginTop: 18 }}>
        <div className="nv-backup-form-grid">
          <Form.Item name="projectId" label="Project" rules={[{ required: true, message: 'Choose a project' }]}><Select showSearch optionFilterProp="label" placeholder="Choose a project" options={visibleProjects.map((project) => ({ value: project.id, label: project.name }))} onChange={(id) => { const machineId = visibleProjects.find((project) => project.id === id)?.machineId; form.setFieldValue('machineId', machineId || (includeHost ? '__host__' : undefined)); }} /></Form.Item>
          <Form.Item name="machineId" label="Deployment machine" rules={[{ required: true, message: 'Choose a machine' }]}><Select placeholder="Selected deployment machine" options={machineOptions} /></Form.Item>
          <Form.Item name="frequency" label="Frequency"><Select options={[{ value: 'daily', label: 'Every day' }, { value: 'weekly', label: 'Every week' }, { value: 'monthly', label: 'Every month' }]} /></Form.Item>
          <Form.Item name="hour" label="UTC hour"><InputNumber min={0} max={23} style={{ width: '100%' }} /></Form.Item><Form.Item name="retention" label="Keep versions"><InputNumber min={1} max={100} style={{ width: '100%' }} /></Form.Item>
        </div>
        <div className="nv-backup-form-footer"><Space wrap><Form.Item name="enabled" valuePropName="checked" noStyle><Switch checkedChildren="Enabled" unCheckedChildren="Paused" /></Form.Item><Form.Item name="runNow" valuePropName="checked" noStyle><Switch checkedChildren="Run now" unCheckedChildren="Schedule only" /></Form.Item></Space><Button type="primary" htmlType="submit" loading={saving}>Save policy</Button></div>
      </Form>
    </Drawer>
  </div>;
};
