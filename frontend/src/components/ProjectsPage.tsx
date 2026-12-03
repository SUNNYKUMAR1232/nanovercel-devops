import React, { useState } from 'react';
import { Card, Table, Tag, Button, Space, Input, Empty, Popconfirm, Typography } from 'antd';
import {
  PlusOutlined,
  RocketOutlined,
  ReloadOutlined,
  FileTextOutlined,
  StopOutlined,
  SearchOutlined,
  LinkOutlined,
} from '@ant-design/icons';
import type { Project } from '../types';

const { Text } = Typography;

interface ProjectsPageProps {
  projects: Project[];
  loading: boolean;
  onOpenCreate: () => void;
  onAction: (id: string, action: string) => void;
  onOpenLogs: (project: Project) => void;
}

export const ProjectsPage: React.FC<ProjectsPageProps> = ({
  projects,
  loading,
  onOpenCreate,
  onAction,
  onOpenLogs,
}) => {
  const [searchText, setSearchText] = useState('');

  const filtered = projects.filter(
    (p) =>
      p.name.toLowerCase().includes(searchText.toLowerCase()) ||
      (p.publicUrl || p.host || '').toLowerCase().includes(searchText.toLowerCase())
  );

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
      render: (_: unknown, r: Project) => {
        const isLive = (r.serviceState === 'active' || r.stack === 'frontend-static') && r.httpCode === 200;
        const color = isLive ? 'green' : r.serviceState === 'active' ? 'gold' : 'red';
        const label = isLive ? `LIVE · ${r.httpCode}` : (r.serviceState || 'inactive').toUpperCase();
        return <Tag color={color}>{label}</Tag>;
      },
    },
    {
      title: 'Actions',
      key: 'actions',
      render: (_: unknown, record: Project) => (
        <Space wrap>
          <Button size="small" type="primary" icon={<RocketOutlined />} onClick={() => onAction(record.id, 'deploy')}>
            Deploy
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
      ),
    },
  ];

  return (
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
      <Table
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
  );
};
