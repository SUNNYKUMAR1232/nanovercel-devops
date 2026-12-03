import React, { useState } from 'react';
import { Card, Table, Tag, Button, Space, Input, Empty, Popconfirm, Typography, Drawer, Spin } from 'antd';
import {
  PlusOutlined,
  RocketOutlined,
  ReloadOutlined,
  FileTextOutlined,
  StopOutlined,
  SearchOutlined,
  LinkOutlined,
  HistoryOutlined,
  RollbackOutlined,
} from '@ant-design/icons';
import type { DeploymentRecord, Project } from '../types';

const { Text } = Typography;

interface ProjectsPageProps {
  projects: Project[];
  deployments: DeploymentRecord[];
  loading: boolean;
  onOpenCreate: () => void;
  onAction: (id: string, action: string, commit?: string) => void;
  onOpenLogs: (project: Project) => void;
}

const deployStatusColor = (status: string) => {
  if (status === 'success') return 'green';
  if (status === 'running' || status === 'queued') return 'processing';
  return 'red';
};

export const ProjectsPage: React.FC<ProjectsPageProps> = ({
  projects,
  deployments,
  loading,
  onOpenCreate,
  onAction,
  onOpenLogs,
}) => {
  const [searchText, setSearchText] = useState('');
  const [historyProject, setHistoryProject] = useState<Project | null>(null);
  const [depLogOpen, setDepLogOpen] = useState(false);
  const [depLogLoading, setDepLogLoading] = useState(false);
  const [depLogText, setDepLogText] = useState('');
  const [depLogTitle, setDepLogTitle] = useState('Build Log');

  const filtered = projects.filter(
    (p) =>
      p.name.toLowerCase().includes(searchText.toLowerCase()) ||
      (p.publicUrl || p.host || '').toLowerCase().includes(searchText.toLowerCase())
  );

  const projectMap = new Map(projects.map((p) => [p.id, p]));

  const openDeployLog = async (dep: DeploymentRecord) => {
    const pName = projectMap.get(dep.projectId)?.name || dep.projectId;
    setDepLogTitle(`Deployment Log — ${pName} (${dep.commit || dep.id})`);
    setDepLogOpen(true);
    setDepLogLoading(true);
    setDepLogText('');
    try {
      const res = await fetch(`/api/deployments/log?id=${encodeURIComponent(dep.id)}`);
      if (res.ok) {
        const data = await res.json();
        setDepLogText(data.log || data.deployment?.log || 'No build log recorded.');
      } else {
        setDepLogText('Failed to load deployment log.');
      }
    } catch {
      setDepLogText('Error loading deployment log.');
    } finally {
      setDepLogLoading(false);
    }
  };

  const renderProjectStatus = (project: Project) => {
    const isLive = (project.serviceState === 'active' || project.stack === 'frontend-static') && project.httpCode === 200;
    const color = isLive ? 'green' : project.serviceState === 'active' ? 'gold' : 'red';
    const label = isLive ? `LIVE · ${project.httpCode}` : (project.serviceState || 'inactive').toUpperCase();
    return <Tag color={color}>{label}</Tag>;
  };

  const renderProjectActions = (record: Project) => (
    <Space className="nv-responsive-record-actions" wrap>
      <Button size="small" type="primary" icon={<RocketOutlined />} onClick={() => onAction(record.id, 'deploy')}>
        Deploy
      </Button>
      <Button size="small" icon={<HistoryOutlined />} onClick={() => setHistoryProject(record)}>
        History
      </Button>
      <Button size="small" icon={<ReloadOutlined />} onClick={() => onAction(record.id, 'restart')}>
        Restart
      </Button>
      <Button size="small" icon={<FileTextOutlined />} onClick={() => onOpenLogs(record)}>
        Logs
      </Button>
      <Popconfirm
        title={`Stop ${record.name}?`}
        description="This will stop the running service."
        onConfirm={() => onAction(record.id, 'stop')}
        okText="Stop"
        okButtonProps={{ danger: true }}
      >
        <Button size="small" danger icon={<StopOutlined />}>
          Stop
        </Button>
      </Popconfirm>
    </Space>
  );

  const renderDeploymentActions = (deployment: DeploymentRecord) => {
    const project = projectMap.get(deployment.projectId);
    const isCurrent =
      project?.lastCommit &&
      deployment.commit &&
      project.lastCommit === deployment.commit &&
      deployment.status === 'success';

    return (
      <Space className="nv-responsive-record-actions" wrap>
        <Button size="small" icon={<FileTextOutlined />} onClick={() => openDeployLog(deployment)}>
          Build Log
        </Button>
        {deployment.commit && (
          <Popconfirm
            title={`Rollback ${project?.name || 'project'} to ${deployment.commit.slice(0, 8)}?`}
            description="This checks out that commit, rebuilds, and restarts the service."
            onConfirm={() => onAction(deployment.projectId, 'rollback', deployment.commit)}
            okText="Rollback"
            disabled={Boolean(isCurrent)}
          >
            <Button size="small" icon={<RollbackOutlined />} disabled={Boolean(isCurrent)}>
              {isCurrent ? 'Current' : 'Rollback'}
            </Button>
          </Popconfirm>
        )}
      </Space>
    );
  };

  const columns = [
    {
      title: 'Project',
      dataIndex: 'name',
      key: 'name',
      render: (name: string, r: Project) => (
        <Space direction="vertical" size={0}>
          <Text strong>{name}</Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {r.stack || 'node'} · :{r.port || '--'} {r.lastCommit ? `· ${r.lastCommit}` : ''}
          </Text>
        </Space>
      ),
    },
    {
      title: 'Live URL',
      key: 'publicUrl',
      render: (_: unknown, r: Project) =>
        r.publicUrl ? (
          <a href={r.publicUrl} target="_blank" rel="noreferrer">
            <LinkOutlined /> {r.publicUrl}
          </a>
        ) : (
          <Text type="secondary">—</Text>
        ),
    },
    {
      title: 'Branch',
      dataIndex: 'branch',
      key: 'branch',
      render: (b: string) => <Tag>{b || 'main'}</Tag>,
    },
    {
      title: 'Status',
      key: 'status',
      render: (_: unknown, project: Project) => renderProjectStatus(project),
    },
    {
      title: 'Actions',
      key: 'actions',
      render: (_: unknown, record: Project) => renderProjectActions(record),
    },
  ];

  const renderDeployColumns = (showProjectCol: boolean) => [
    ...(showProjectCol
      ? [
          {
            title: 'Project',
            key: 'project',
            render: (_: unknown, d: DeploymentRecord) => (
              <Text strong>{projectMap.get(d.projectId)?.name || d.projectId}</Text>
            ),
          },
        ]
      : []),
    {
      title: 'Commit',
      dataIndex: 'commit',
      key: 'commit',
      render: (c: string) => (c ? <Tag color="blue">{c.slice(0, 8)}</Tag> : <Text type="secondary">--</Text>),
    },
    {
      title: 'Trigger',
      dataIndex: 'trigger',
      key: 'trigger',
      render: (t: string) => <Tag>{t || 'manual'}</Tag>,
    },
    {
      title: 'Status',
      dataIndex: 'status',
      key: 'status',
      render: (s: string, d: DeploymentRecord) => (
        <Tag color={deployStatusColor(s)}>{s === 'running' && d.stage ? `${s} (${d.stage})` : s}</Tag>
      ),
    },
    {
      title: 'Time',
      dataIndex: 'startedAt',
      key: 'startedAt',
      render: (t: string) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {t ? new Date(t).toLocaleString() : '--'}
        </Text>
      ),
    },
    {
      title: 'Rollback / Log',
      key: 'actions',
      render: (_: unknown, deployment: DeploymentRecord) => renderDeploymentActions(deployment),
    },
  ];

  const historyRows = historyProject
    ? deployments.filter((d) => d.projectId === historyProject.id)
    : [];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="Deployed Projects"
        extra={
          <Space wrap>
            <Input
              allowClear
              prefix={<SearchOutlined />}
              placeholder="Filter projects..."
              value={searchText}
              onChange={(e) => setSearchText(e.target.value)}
              style={{ width: 220 }}
            />
            <Button type="primary" icon={<PlusOutlined />} onClick={onOpenCreate}>
              New Project
            </Button>
          </Space>
        }
      >
        <div className="nv-responsive-record-list">
          {loading ? (
            <div className="nv-responsive-loading"><Spin size="small" /></div>
          ) : filtered.length > 0 ? (
            filtered.map((project) => (
              <article className="nv-responsive-record" key={project.id}>
                <div className="nv-responsive-record-heading">
                  <div className="nv-responsive-record-copy">
                    <Text strong className="nv-responsive-record-title">{project.name}</Text>
                    <Text type="secondary">
                      {project.stack || 'node'} · :{project.port || '--'}
                      {project.lastCommit ? ` · ${project.lastCommit}` : ''}
                    </Text>
                  </div>
                  {renderProjectStatus(project)}
                </div>
                <div className="nv-responsive-record-meta">
                  <Tag>{project.branch || 'main'}</Tag>
                  {project.publicUrl ? (
                    <a className="nv-responsive-record-url" href={project.publicUrl} target="_blank" rel="noreferrer">
                      <LinkOutlined /> {project.publicUrl}
                    </a>
                  ) : (
                    <Text type="secondary">No public URL</Text>
                  )}
                </div>
                {renderProjectActions(project)}
              </article>
            ))
          ) : (
            <Empty description="No projects deployed yet">
              <Button type="primary" icon={<PlusOutlined />} onClick={onOpenCreate}>
                Deploy Your First Project
              </Button>
            </Empty>
          )}
        </div>
        <Table
          className="nv-responsive-desktop-table"
          rowKey="id"
          loading={loading}
          dataSource={filtered}
          columns={columns}
          pagination={false}
          scroll={{ x: 'max-content' }}
          locale={{
            emptyText: (
              <Empty description="No projects deployed yet">
                <Button type="primary" icon={<PlusOutlined />} onClick={onOpenCreate}>
                  Deploy Your First Project
                </Button>
              </Empty>
            ),
          }}
        />
      </Card>

      <Card
        title={
          <Space>
            <HistoryOutlined style={{ color: '#60a5fa' }} />
            <span>Deployment &amp; Rollback History</span>
            <Tag color="blue">{deployments.length}</Tag>
          </Space>
        }
      >
        <div className="nv-responsive-record-list">
          {loading ? (
            <div className="nv-responsive-loading"><Spin size="small" /></div>
          ) : deployments.length > 0 ? (
            deployments.map((deployment) => (
              <article className="nv-responsive-record" key={deployment.id}>
                <div className="nv-responsive-record-heading">
                  <Text strong className="nv-responsive-record-title">
                    {projectMap.get(deployment.projectId)?.name || deployment.projectId}
                  </Text>
                  <Tag color={deployStatusColor(deployment.status)}>
                    {deployment.status === 'running' && deployment.stage
                      ? `${deployment.status} (${deployment.stage})`
                      : deployment.status}
                  </Tag>
                </div>
                <div className="nv-responsive-record-meta">
                  {deployment.commit ? (
                    <Tag color="blue">{deployment.commit.slice(0, 8)}</Tag>
                  ) : (
                    <Text type="secondary">No commit</Text>
                  )}
                  <Tag>{deployment.trigger || 'manual'}</Tag>
                  <Text type="secondary">
                    {deployment.startedAt ? new Date(deployment.startedAt).toLocaleString() : '--'}
                  </Text>
                </div>
                {renderDeploymentActions(deployment)}
              </article>
            ))
          ) : (
            <Empty description="No deployments recorded yet" />
          )}
        </div>
        <Table
          className="nv-responsive-desktop-table"
          rowKey="id"
          loading={loading}
          dataSource={deployments}
          columns={renderDeployColumns(true)}
          pagination={{ pageSize: 6, hideOnSinglePage: true }}
          scroll={{ x: 'max-content' }}
          locale={{ emptyText: <Empty description="No deployments recorded yet" /> }}
        />
      </Card>

      <Drawer
        title={historyProject ? `Rollback History — ${historyProject.name}` : 'Rollback History'}
        open={Boolean(historyProject)}
        onClose={() => setHistoryProject(null)}
        width={680}
      >
        <Table
          rowKey="id"
          dataSource={historyRows}
          columns={renderDeployColumns(false)}
          pagination={false}
          locale={{ emptyText: <Empty description="No deployments for this project yet" /> }}
        />
      </Drawer>

      <Drawer
        title={depLogTitle}
        open={depLogOpen}
        onClose={() => setDepLogOpen(false)}
        width={680}
      >
        {depLogLoading ? <Spin /> : <pre className="nv-logs-pre">{depLogText}</pre>}
      </Drawer>
    </Space>
  );
};
