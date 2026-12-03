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
      (p.domain || '').toLowerCase().includes(searchText.toLowerCase())
  );

  const columns = [
    {
      title: 'Project',
      dataIndex: 'name',
      key: 'name',
      render: (name: string) => <Text strong>{name}</Text>,
    },
    {
      title: 'Domain',
      dataIndex: 'domain',
      key: 'domain',
      render: (d: string) =>
        d ? (
          <a href={`https://${d}`} target="_blank" rel="noreferrer">
            <LinkOutlined /> {d}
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
      dataIndex: 'status',
      key: 'status',
      render: (s: string) => {
        const color = s === 'running' ? 'green' : s === 'failed' ? 'red' : 'blue';
        return <Tag color={color}>{(s || 'unknown').toUpperCase()}</Tag>;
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
            cancelText="Cancel"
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
      title="Projects"
      extra={
        <Space wrap>
          <Input
            placeholder="Search projects..."
            prefix={<SearchOutlined />}
            value={searchText}
            onChange={(e) => setSearchText(e.target.value)}
            allowClear
            style={{ width: 220 }}
          />
          <Button type="primary" icon={<PlusOutlined />} onClick={onOpenCreate}>
            New Project
          </Button>
        </Space>
      }
    >
      {filtered.length === 0 && !loading ? (
        <Empty description="No projects found">
          <Button type="primary" icon={<PlusOutlined />} onClick={onOpenCreate}>
            Create your first project
          </Button>
        </Empty>
      ) : (
        <Table
          rowKey="id"
          dataSource={filtered}
          columns={columns}
          loading={loading}
          pagination={{ pageSize: 10 }}
        />
      )}
    </Card>
  );
};
