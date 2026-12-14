import { tableLoader } from '../shared/tableLoader'
import React from 'react';
import { Badge, Card, Col, Empty, Progress, Row, Space, Statistic, Table, Tag, Typography } from 'antd';
import {
  AlertOutlined,
  CloudServerOutlined,
  ClusterOutlined,
  LaptopOutlined,
  TeamOutlined,
} from '@ant-design/icons';
import type { AdminMachineMatrixRow, AdminMatrixPayload, AdminUserMatrixRow, IncidentRecord } from '../../types';
import { DemoAccountManager } from './DemoAccountManager';

const { Text } = Typography;

interface AdminMatrixPageProps {
  matrix: AdminMatrixPayload;
  loading?: boolean;
}

const providerLabel = (p: string) => {
  switch (p) {
    case 'local':
      return 'Local Laptop';
    case 'aws':
      return 'AWS EC2';
    case 'oracle':
      return 'Oracle Cloud';
    default:
      return 'VPS / Metal';
  }
};

export const AdminMatrixPage: React.FC<AdminMatrixPageProps> = ({ matrix, loading }) => {
  const s = matrix.summary;
  const users = matrix.users || [];
  const machines = matrix.machines || [];
  const incidents = matrix.incidents || [];
  const providers = s?.providers || {};
  const totalMach = Math.max(1, s?.totalMachines || 0);
  const deployTotal = Math.max(1, s?.totalDeployments || 0);
  const deploySuccessPct = s?.totalDeployments
    ? Math.round(((s.totalDeployments - (s.failedDeployments || 0)) / deployTotal) * 100)
    : 100;

  const userColumns = [
    {
      title: 'User / Account',
      key: 'email',
      render: (_: unknown, r: AdminUserMatrixRow) => (
        <Space direction="vertical" size={0}>
          <Text strong>{r.email}</Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {r.workspaceName || r.tenantId}
          </Text>
        </Space>
      ),
    },
    {
      title: 'Role',
      dataIndex: 'role',
      key: 'role',
      render: (role: string) => (
        <Tag color={role === 'super-admin' ? 'gold' : 'blue'}>{role}</Tag>
      ),
    },
    {
      title: 'Projects Matrix',
      key: 'projects',
      render: (_: unknown, r: AdminUserMatrixRow) => (
        <Space>
          <Tag color={r.liveProjects === r.projects && r.projects > 0 ? 'green' : 'default'}>
            {r.liveProjects} / {r.projects} live
          </Tag>
        </Space>
      ),
    },
    {
      title: 'Machines Matrix',
      key: 'machines',
      render: (_: unknown, r: AdminUserMatrixRow) => (
        <Tag color={r.connectedMachines > 0 ? 'cyan' : 'default'}>
          {r.connectedMachines} / {r.machines} online
        </Tag>
      ),
    },
    {
      title: 'Created',
      dataIndex: 'createdAt',
      key: 'createdAt',
      render: (t?: string) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {t ? new Date(t).toLocaleString() : 'Built-in'}
        </Text>
      ),
    },
  ];

  const machineColumns = [
    {
      title: 'Machine',
      key: 'name',
      render: (_: unknown, m: AdminMachineMatrixRow) => (
        <Space>
          {m.provider === 'local' ? (
            <LaptopOutlined style={{ color: '#60a5fa' }} />
          ) : (
            <CloudServerOutlined style={{ color: '#60a5fa' }} />
          )}
          <Text strong>{m.name}</Text>
        </Space>
      ),
    },
    {
      title: 'Owner / Workspace',
      key: 'owner',
      render: (_: unknown, m: AdminMachineMatrixRow) => (
        <Space direction="vertical" size={0}>
          <Text>{m.ownerEmail || 'admin'}</Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {m.workspaceName || m.tenantId}
          </Text>
        </Space>
      ),
    },
    {
      title: 'Provider',
      dataIndex: 'provider',
      key: 'provider',
      render: (p: string) => <Tag>{providerLabel(p)}</Tag>,
    },
    {
      title: 'Status',
      dataIndex: 'status',
      key: 'status',
      render: (st: string) => (
        <Badge
          status={st === 'connected' ? 'success' : 'processing'}
          text={st === 'connected' ? 'Connected' : 'Pending'}
        />
      ),
    },
    {
      title: 'Public IP',
      dataIndex: 'publicIp',
      key: 'publicIp',
      render: (ip?: string) => (ip ? <Tag color="geekblue">{ip}</Tag> : <Text type="secondary">--</Text>),
    },
    {
      title: 'Last Heartbeat',
      dataIndex: 'lastSeen',
      key: 'lastSeen',
      render: (ls?: string) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {ls ? new Date(ls).toLocaleString() : 'Waiting for agent'}
        </Text>
      ),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <DemoAccountManager />
      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic
              title="Users & Workspaces"
              value={s?.totalUsers ?? users.length}
              prefix={<TeamOutlined style={{ color: '#60a5fa' }} />}
              suffix={<Text type="secondary" style={{ fontSize: 13 }}>/ {s?.totalTenants ?? 1} tenants</Text>}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic
              title="Global Services Live"
              value={s?.liveProjects ?? 0}
              suffix={`/ ${s?.totalProjects ?? 0}`}
            />
            <Progress
              percent={s?.totalProjects ? Math.round(((s.liveProjects || 0) / s.totalProjects) * 100) : 0}
              size="small"
              strokeColor="#34d399"
              showInfo={false}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic
              title="Connected Machines"
              value={s?.connectedMachines ?? 0}
              suffix={`/ ${s?.totalMachines ?? 0}`}
              prefix={<CloudServerOutlined style={{ color: '#60a5fa' }} />}
            />
            <Progress
              percent={s?.totalMachines ? Math.round(((s.connectedMachines || 0) / s.totalMachines) * 100) : 0}
              size="small"
              strokeColor="#60a5fa"
              showInfo={false}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic title="Deploy Success Rate" value={deploySuccessPct} suffix="%" />
            <Text type="secondary">
              {s?.totalDeployments ?? 0} deploys · {s?.incidentCount ?? incidents.length} incidents
            </Text>
          </Card>
        </Col>
      </Row>

      <Card
        size="small"
        title={
          <Space>
            <ClusterOutlined style={{ color: '#60a5fa' }} />
            <span>Infrastructure Provider Matrix</span>
          </Space>
        }
      >
        <Row gutter={[16, 16]}>
          {[
            { key: 'local', label: 'Local Laptops', color: '#60a5fa' },
            { key: 'aws', label: 'AWS EC2', color: '#f59e0b' },
            { key: 'oracle', label: 'Oracle Cloud (OCI)', color: '#ef4444' },
            { key: 'vps', label: 'Any VPS / Bare Metal', color: '#34d399' },
          ].map((item) => {
            const cnt = providers[item.key] || 0;
            const pct = s?.totalMachines ? Math.round((cnt / totalMach) * 100) : 0;
            return (
              <Col xs={24} sm={12} lg={6} key={item.key}>
                <div className="nv-matrix-tile">
                  <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 6 }}>
                    <Text strong>{item.label}</Text>
                    <Tag>{cnt}</Tag>
                  </div>
                  <Progress percent={pct} size="small" strokeColor={item.color} />
                </div>
              </Col>
            );
          })}
        </Row>
      </Card>

      <Card
        title={
          <Space>
            <TeamOutlined style={{ color: '#60a5fa' }} />
            <span>All Users &amp; Tenant Workspaces Matrix</span>
            <Tag color="blue">{users.length}</Tag>
          </Space>
        }
      >
        <Table
          rowKey="id"
          loading={tableLoader(loading)}
          dataSource={users}
          columns={userColumns}
          pagination={{ pageSize: 8, hideOnSinglePage: true }}
          scroll={{ x: 'max-content' }}
        />
      </Card>

      <Card
        title={
          <Space>
            <CloudServerOutlined style={{ color: '#60a5fa' }} />
            <span>Global Machines Monitoring Matrix</span>
            <Tag color="blue">{machines.length}</Tag>
          </Space>
        }
      >
        <Table
          rowKey="id"
          loading={tableLoader(loading)}
          dataSource={machines}
          columns={machineColumns}
          pagination={{ pageSize: 8, hideOnSinglePage: true }}
          scroll={{ x: 'max-content' }}
          locale={{ emptyText: <Empty description="No external machines registered yet" /> }}
        />
      </Card>

      {incidents.length > 0 && (
        <Card
          size="small"
          title={
            <Space>
              <AlertOutlined style={{ color: '#fbbf24' }} />
              <span>Watchdog Incident Matrix</span>
              <Tag color="gold">{incidents.length}</Tag>
            </Space>
          }
        >
          <Table
            rowKey={(r: IncidentRecord) => `${r.timestamp}-${r.projectId}`}
            dataSource={incidents}
            pagination={{ pageSize: 5, hideOnSinglePage: true }}
            columns={[
              { title: 'Time', dataIndex: 'timestamp', key: 'timestamp' },
              { title: 'Project', dataIndex: 'projectId', key: 'projectId' },
              { title: 'Action', dataIndex: 'action', key: 'action', render: (a: string) => <Tag>{a}</Tag> },
              { title: 'Message', dataIndex: 'message', key: 'message' },
            ]}
          />
        </Card>
      )}
    </Space>
  );
};
