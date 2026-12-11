import React, { useState } from 'react';
import { Alert, Card, Row, Col, Statistic, Progress, Space, Button, Typography, Tag, Badge, Tooltip, Modal, Form, Input, Select, Popconfirm, message, Empty } from 'antd';
import {
  PlusOutlined,
  ProjectOutlined,
  RobotOutlined,
  CheckCircleOutlined,
  CodeOutlined,
  CloudServerOutlined,
  LaptopOutlined,
  HddOutlined,
  LineChartOutlined,
  AppstoreOutlined,
  TeamOutlined,
  SettingOutlined,
  DeleteOutlined,
} from '@ant-design/icons';
import type { AdminMatrixPayload, MachineRecord, MetricSample, MetricsPayload, Project } from '../types';
import { BeszelMonitoringPanel } from './BeszelMonitoringPanel';

const { Text, Title } = Typography;

interface OverviewPageProps {
  projects: Project[];
  machines: MachineRecord[];
  metricsPayload: MetricsPayload;
  metricsAvailable: boolean;
  metricsError: string | null;
  adminMatrix?: AdminMatrixPayload | null;
  onRefresh?: () => void;
  onNavigate: (key: string) => void;
  onOpenCreate: () => void;
  onOpenConnectMachine: () => void;
}

const getStrokeColor = (val: number) => {
  if (val >= 90) return '#ff4d4f';
  if (val >= 70) return '#faad44';
  return '#52c41a';
};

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

interface SparkChartProps {
  title: string;
  samples: MetricSample[];
  valueKey: 'mem' | 'load';
  unit: string;
  color: string;
  maxValue?: number;
  currentValue: string;
  subtitle: string;
  available: boolean;
}

const TelemetryAreaChart: React.FC<SparkChartProps> = ({
  title,
  samples,
  valueKey,
  unit,
  color,
  maxValue,
  currentValue,
  subtitle,
  available,
}) => {
  const data = samples.length >= 2 ? samples : [];
  const values = data.map((d) => (valueKey === 'mem' ? d.mem : d.load));
  const peak = Math.max(...values, maxValue ? maxValue * 0.25 : 0.1);
  const ceiling = maxValue ?? Math.max(1, Math.ceil(peak * 1.25 * 10) / 10);

  const w = 440;
  const h = 130;
  const padX = 8;
  const padY = 12;
  const innerW = w - padX * 2;
  const innerH = h - padY * 2;

  const pts = values.map((v, i) => {
    const x = padX + (i / Math.max(1, values.length - 1)) * innerW;
    const ratio = Math.min(1, Math.max(0, v / ceiling));
    const y = padY + innerH - ratio * innerH;
    return { x, y, v, t: data[i]?.t || '' };
  });

  const linePath = pts.map((p, idx) => `${idx === 0 ? 'M' : 'L'} ${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join(' ');
  const areaPath = pts.length > 0
    ? `${linePath} L ${pts[pts.length - 1].x.toFixed(1)} ${(h - padY).toFixed(1)} L ${pts[0].x.toFixed(1)} ${(h - padY).toFixed(1)} Z`
    : '';
  const gradId = `grad-${valueKey}`;

  return (
    <Card
      size="small"
      title={
        <Space>
          <LineChartOutlined style={{ color }} />
          <span>{title}</span>
        </Space>
      }
      extra={
        <Space size={8}>
          <Text strong style={{ color, fontSize: 15 }}>
            {currentValue}
            {available ? unit : ''}
          </Text>
        </Space>
      }
    >
      {data.length >= 2 ? (
        <>
          <svg viewBox={`0 0 ${w} ${h}`} style={{ width: '100%', height: 130, display: 'block' }}>
            <defs>
              <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor={color} stopOpacity="0.38" />
                <stop offset="100%" stopColor={color} stopOpacity="0.02" />
              </linearGradient>
            </defs>
            {[0.25, 0.5, 0.75].map((g) => {
              const gy = padY + innerH * g;
              return (
                <line
                  key={g}
                  x1={padX}
                  y1={gy}
                  x2={w - padX}
                  y2={gy}
                  stroke="rgba(255,255,255,0.07)"
                  strokeDasharray="3 4"
                />
              );
            })}
            <path d={areaPath} fill={`url(#${gradId})`} />
            <path d={linePath} fill="none" stroke={color} strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
            <circle
              cx={pts[pts.length - 1].x}
              cy={pts[pts.length - 1].y}
              r="4"
              fill={color}
              stroke="#0b0d14"
              strokeWidth="2"
            />
          </svg>
          <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 4 }}>
            <Text type="secondary" style={{ fontSize: 11 }}>
              {data[0]?.t || '--'} → {data[data.length - 1]?.t || 'now'}
            </Text>
            <Text type="secondary" style={{ fontSize: 11 }}>
              {subtitle} · Peak {Math.max(...values).toFixed(valueKey === 'mem' ? 0 : 2)}
              {unit}
            </Text>
          </div>
        </>
      ) : (
        <Empty
          image={Empty.PRESENTED_IMAGE_SIMPLE}
          description={available ? 'Waiting for telemetry samples' : 'Telemetry unavailable'}
        />
      )}
    </Card>
  );
};

export const OverviewPage: React.FC<OverviewPageProps> = ({
  projects,
  machines,
  metricsPayload,
  metricsAvailable,
  metricsError,
  adminMatrix,
  onRefresh,
  onNavigate,
  onOpenCreate,
  onOpenConnectMachine,
}) => {
  const [selectedNode, setSelectedNode] = useState<string>('primary');
  const [editingMachine, setEditingMachine] = useState<MachineRecord | null>(null);
  const [savingMachine, setSavingMachine] = useState(false);
  const [machineForm] = Form.useForm();
  const isAdmin = Boolean(adminMatrix);
  const m = metricsPayload.metrics || {};
  const history = metricsPayload.history || [];
  const runningCount = projects.filter((p) => p.serviceState === 'active' || p.httpCode === 200).length;
  const load1m = m.load1m ?? m.cpuLoad1 ?? 0;
  const memUsed = m.memUsedMB ?? 0;
  const memTotal = m.memTotalMB ?? 0;
  const disk = Math.round(m.diskPctNum ?? 0);
  const connectedMachines = machines.filter((mc) => mc.status === 'connected');
  // Combined fleet metrics: Admin includes Primary Control Plane + all connected machines; Tenant users see only their own machines
  const fleetMemUsed = (isAdmin ? memUsed : 0) + connectedMachines.reduce((acc, mc) => acc + (mc.memUsedMB ?? 0), 0);
  const fleetMemTotal = (isAdmin ? memTotal : 0) + connectedMachines.reduce((acc, mc) => acc + (mc.memTotalMB ?? 0), 0);
  const fleetMemPct = fleetMemTotal > 0 ? Math.round((fleetMemUsed / fleetMemTotal) * 100) : (isAdmin ? Math.round(m.memPercent ?? 0) : 0);
  const loadNodes = [
    ...(isAdmin ? [load1m] : []),
    ...connectedMachines.filter((mc) => (mc.memTotalMB ?? 0) > 0).map((mc) => mc.load1m ?? 0),
  ];
  const fleetAvgLoad = loadNodes.length > 0 ? loadNodes.reduce((a, b) => a + b, 0) / loadNodes.length : 0;

  const activeMachine = selectedNode !== 'all' && selectedNode !== 'primary'
    ? machines.find((mc) => mc.id === selectedNode) || null
    : null;

  const displayLoad = selectedNode === 'primary'
    ? load1m
    : activeMachine
      ? (activeMachine.load1m ?? 0)
      : fleetAvgLoad;
  const displayCpuPct = Math.min(100, Math.round(displayLoad * 50));
  const displayMemUsed = selectedNode === 'primary'
    ? memUsed
    : activeMachine
      ? (activeMachine.memUsedMB ?? 0)
      : fleetMemUsed;
  const displayMemTotal = selectedNode === 'primary'
    ? memTotal
    : activeMachine
      ? (activeMachine.memTotalMB ?? 0)
      : fleetMemTotal;
  const displayMemPct = selectedNode === 'primary'
    ? Math.round(m.memPercent ?? 0)
    : activeMachine
      ? Math.round(activeMachine.memPercent ?? 0)
      : fleetMemPct;
  const displayDiskPct = selectedNode === 'primary'
    ? disk
    : activeMachine
      ? Math.round(activeMachine.diskPctNum ?? 0)
      : (isAdmin ? disk : 0);
  const displayDiskUsed = selectedNode === 'primary'
    ? (m.diskUsed || '--')
    : activeMachine
      ? (activeMachine.diskUsed || '--')
      : (isAdmin ? (m.diskUsed || '--') : '--');
  const displayDiskTotal = selectedNode === 'primary'
    ? (m.diskTotal || '--')
    : activeMachine
      ? (activeMachine.diskTotal || '--')
      : (isAdmin ? (m.diskTotal || '--') : '--');
  const caddyUp = metricsAvailable && typeof m.caddyUp === 'boolean' ? m.caddyUp : null;
  const postgresUp = metricsAvailable && typeof m.postgresUp === 'boolean' ? m.postgresUp : null;
  const scopeLabel = selectedNode === 'all'
    ? `Combined Fleet (${(isAdmin ? 1 : 0) + connectedMachines.length} online)`
    : selectedNode === 'primary'
      ? (m.hostname || 'Primary Host')
      : (activeMachine?.name || 'Node');

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      {metricsError && (
        <Alert
          type="warning"
          showIcon
          message={metricsAvailable ? 'Showing the last successful metrics snapshot' : 'Live metrics are unavailable'}
          description={metricsError}
          action={onRefresh && <Button size="small" onClick={onRefresh}>Retry</Button>}
        />
      )}
      <BeszelMonitoringPanel />
      {false && <Card className="nv-ai-wash">
        <Row align="middle" justify="space-between" gutter={[16, 16]}>
          <Col>
            <Space direction="vertical" size={2}>
              <Title level={4} style={{ margin: 0 }}>
                <CheckCircleOutlined style={{ color: isAdmin || connectedMachines.length > 0 ? '#52c41a' : '#faad14', marginRight: 8 }} />
                {isAdmin
                  ? `${m.hostname || 'EC2 Host'} — System Healthy`
                  : machines.length > 0
                    ? `Workspace Fleet — ${connectedMachines.length} of ${machines.length} Machines Online`
                    : 'Workspace Ready — Connect Your First Machine'}
              </Title>
              <Text type="secondary">
                {runningCount} of {projects.length} services live
                {isAdmin && metricsPayload.mainDomain ? ` · Main Domain: ${metricsPayload.mainDomain}` : ''}
                {isAdmin && m.uptime ? ` · Uptime ${m.uptime}` : ''}
                {!isAdmin && machines.length > 0 ? ` · ${machines.length} configured machine(s)` : ''}
              </Text>
            </Space>
          </Col>
          <Col>
            <Space wrap>
              <Button type="primary" className="nv-btn-gradient" icon={<PlusOutlined />} onClick={onOpenCreate}>
                Deploy Project
              </Button>
              <Button icon={<ProjectOutlined />} onClick={() => onNavigate('projects')}>
                View Projects
              </Button>
              <Button icon={<CodeOutlined />} onClick={() => onNavigate('terminal')}>
                Terminal
              </Button>
              <Button icon={<RobotOutlined />} onClick={() => onNavigate('ai')}>
                AI Assistant
              </Button>
            </Space>
          </Col>
        </Row>
      </Card>}

      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} lg={6}>
          <Card className="nv-interactive-card">
            <Statistic title="Live Services" value={metricsAvailable ? runningCount : '—'} suffix={metricsAvailable ? `/ ${projects.length}` : undefined} />
            <Text type="secondary">{metricsAvailable ? 'Auto-main-sync active' : 'Waiting for server metrics'}</Text>
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card className="nv-interactive-card">
            <Statistic title="CPU Load" value={metricsAvailable ? displayLoad : '—'} precision={metricsAvailable ? 2 : undefined} />
            {metricsAvailable && <Progress percent={displayCpuPct} strokeColor={getStrokeColor(displayCpuPct)} showInfo={false} />}
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card className="nv-interactive-card">
            <Statistic title="Memory" value={metricsAvailable ? displayMemPct : '—'} suffix={metricsAvailable ? '%' : undefined} />
            <Text type="secondary">{metricsAvailable ? `${displayMemUsed} / ${displayMemTotal} MiB` : 'Waiting for server metrics'}</Text>
            {metricsAvailable && <Progress percent={displayMemPct} strokeColor={getStrokeColor(displayMemPct)} showInfo={false} />}
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card className="nv-interactive-card">
            <Statistic title="Disk" value={metricsAvailable ? displayDiskPct : '—'} suffix={metricsAvailable ? '%' : undefined} />
            <Text type="secondary">{metricsAvailable ? `${displayDiskUsed} / ${displayDiskTotal}` : 'Waiting for server metrics'}</Text>
            {metricsAvailable && <Progress percent={displayDiskPct} strokeColor={getStrokeColor(displayDiskPct)} showInfo={false} />}
          </Card>
        </Col>
      </Row>

      <Row gutter={[16, 16]}>
        <Col xs={24} lg={12}>
          <TelemetryAreaChart
            title="Memory Utilization Trend"
            samples={history}
            valueKey="mem"
            unit="%"
            color="#60a5fa"
            maxValue={100}
            currentValue={metricsAvailable ? String(displayMemPct) : '—'}
            subtitle={metricsAvailable ? `${displayMemUsed} / ${displayMemTotal} MiB` : 'No data yet'}
            available={metricsAvailable}
          />
        </Col>
        <Col xs={24} lg={12}>
          <TelemetryAreaChart
            title="CPU Load (1m) Telemetry"
            samples={history}
            valueKey="load"
            unit=""
            color="#34d399"
            currentValue={metricsAvailable ? displayLoad.toFixed(2) : '—'}
            subtitle={metricsAvailable ? `${history.length} samples` : 'No data yet'}
            available={metricsAvailable}
          />
        </Col>
      </Row>

      <Card
        size="small"
        title={
          <Space wrap size={[6, 4]}>
            <HddOutlined style={{ color: '#34d399' }} />
            <span>Machine Health Matrix</span>
            <Tag color="blue">{m.hostname || 'Primary Host'}</Tag>
            <Tag color={caddyUp === null ? 'default' : caddyUp ? 'green' : 'red'}>Caddy {caddyUp === null ? 'UNKNOWN' : caddyUp ? 'UP' : 'DOWN'}</Tag>
            <Tag color={postgresUp === null ? 'default' : postgresUp ? 'green' : 'red'}>PostgreSQL {postgresUp === null ? 'UNKNOWN' : postgresUp ? 'UP' : 'DOWN'}</Tag>
          </Space>
        }
      >
        <Row gutter={[16, 16]}>
          <Col xs={24} md={8}>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
              <Text type="secondary">CPU Load (1m)</Text>
              <Text strong>{metricsAvailable ? load1m.toFixed(2) : '—'}</Text>
            </div>
            {metricsAvailable && <Progress percent={Math.min(100, Math.round(load1m * 50))} size="small" strokeColor={getStrokeColor(Math.min(100, Math.round(load1m * 50)))} showInfo={false} />}
          </Col>
          <Col xs={24} md={8}>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
              <Text type="secondary">RAM ({metricsAvailable ? `${m.memUsedMB ?? 0}/${m.memTotalMB ?? 0} MiB` : '—'})</Text>
              <Text strong>{metricsAvailable ? `${Math.round(m.memPercent ?? 0)}%` : '—'}</Text>
            </div>
            {metricsAvailable && <Progress percent={Math.round(m.memPercent ?? 0)} size="small" strokeColor={getStrokeColor(Math.round(m.memPercent ?? 0))} showInfo={false} />}
          </Col>
          <Col xs={24} md={8}>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
              <Text type="secondary">Disk ({metricsAvailable ? `${m.diskUsed || '--'}/${m.diskTotal || '--'}` : '—'})</Text>
              <Text strong>{metricsAvailable ? `${disk}%` : '—'}</Text>
            </div>
            {metricsAvailable && <Progress percent={disk} size="small" strokeColor={getStrokeColor(disk)} showInfo={false} />}
          </Col>
        </Row>
      </Card>

      {false && <Card
        title={
          <Space>
            <CloudServerOutlined style={{ color: '#60a5fa' }} />
            <span>Machine Fleet &amp; Node Matrix</span>
            <Tag color="blue">{(isAdmin ? 1 : 0) + machines.length} Nodes</Tag>
            <Tag color="green">{(isAdmin ? 1 : 0) + connectedMachines.length} Online</Tag>
            {selectedNode !== 'all' && <Tag color="purple">Viewing: {scopeLabel}</Tag>}
          </Space>
        }
        extra={
          <Space>
            {selectedNode !== 'all' && (
              <Button size="small" onClick={() => setSelectedNode('all')}>
                Show Combined Fleet
              </Button>
            )}
            <Button size="small" type="primary" icon={<PlusOutlined />} onClick={onOpenConnectMachine}>
              Add Machine
            </Button>
          </Space>
        }
      >
        <Row gutter={[14, 14]}>
          {isAdmin && (
          <Col xs={24} md={12} xl={8}>
            <div
              className="nv-matrix-tile"
              style={{
                cursor: 'pointer',
                borderColor: selectedNode === 'primary' ? '#a78bfa' : undefined,
                boxShadow: selectedNode === 'primary' ? '0 0 0 1px rgba(167, 139, 250, 0.45)' : undefined,
              }}
              onClick={() => setSelectedNode(selectedNode === 'primary' ? 'all' : 'primary')}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
                <Space>
                  <HddOutlined style={{ color: '#34d399', fontSize: 16 }} />
                  <Text strong>{m.hostname || 'Primary EC2 Host'}</Text>
                </Space>
                <Badge status="success" text={<Text style={{ color: '#34d399', fontSize: 12 }}>Control Plane</Text>} />
              </div>
              <Space size={6} wrap style={{ marginBottom: 10 }}>
                <Tag color="blue">Primary Host</Tag>
                <Tag color={m.caddyUp !== false ? 'green' : 'red'}>Caddy</Tag>
                <Tag color={m.postgresUp !== false ? 'green' : 'red'}>PostgreSQL</Tag>
              </Space>
              <Space direction="vertical" size={4} style={{ width: '100%' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                  <Text type="secondary">CPU Load</Text>
                  <Text>{load1m.toFixed(2)}</Text>
                </div>
                <Progress percent={Math.min(100, Math.round(load1m * 50))} size="small" strokeColor={getStrokeColor(Math.min(100, Math.round(load1m * 50)))} showInfo={false} />
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                  <Text type="secondary">RAM ({m.memUsedMB ?? 0}/{m.memTotalMB ?? 0} MiB)</Text>
                  <Text>{Math.round(m.memPercent ?? 0)}%</Text>
                </div>
                <Progress percent={Math.round(m.memPercent ?? 0)} size="small" strokeColor={getStrokeColor(Math.round(m.memPercent ?? 0))} showInfo={false} />
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                  <Text type="secondary">Disk ({m.diskUsed || '--'}/{m.diskTotal || '--'})</Text>
                  <Text>{disk}%</Text>
                </div>
                <Progress percent={disk} size="small" strokeColor={getStrokeColor(disk)} showInfo={false} />
              </Space>
            </div>
          </Col>
          )}

          {!isAdmin && machines.length === 0 && (
            <Col span={24}>
              <div className="nv-matrix-tile" style={{ textAlign: 'center', padding: '24px 16px' }}>
                <Text type="secondary" style={{ display: 'block', marginBottom: 10 }}>
                  No machines connected to your workspace yet. Connect your Local Laptop, AWS EC2, Oracle Cloud, or VPS to deploy apps.
                </Text>
                <Button type="primary" icon={<PlusOutlined />} onClick={onOpenConnectMachine}>
                  Connect Your First Machine
                </Button>
              </div>
            </Col>
          )}

          {machines.map((mc) => (
            <Col xs={24} md={12} xl={8} key={mc.id}>
              <div
                className="nv-matrix-tile"
                style={{
                  cursor: 'pointer',
                  borderColor: selectedNode === mc.id ? '#a78bfa' : undefined,
                  boxShadow: selectedNode === mc.id ? '0 0 0 1px rgba(167, 139, 250, 0.45)' : undefined,
                }}
                onClick={() => setSelectedNode(selectedNode === mc.id ? 'all' : mc.id)}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
                  <Space>
                    {mc.provider === 'local' ? (
                      <LaptopOutlined style={{ color: '#60a5fa', fontSize: 16 }} />
                    ) : (
                      <CloudServerOutlined style={{ color: '#60a5fa', fontSize: 16 }} />
                    )}
                    <Text strong>{mc.name}</Text>
                  </Space>
                  <Space size={6}>
                    <Badge
                      status={mc.status === 'connected' ? 'success' : 'processing'}
                      text={
                        <Text style={{ fontSize: 12, color: mc.status === 'connected' ? '#34d399' : '#fbbf24' }}>
                          {mc.status === 'connected' ? 'Connected' : 'Pending Agent'}
                        </Text>
                      }
                    />
                    <Tooltip title="Machine Settings & Manual Config">
                      <Button
                        type="text"
                        size="small"
                        icon={<SettingOutlined />}
                        onClick={(e) => {
                          e.stopPropagation();
                          setEditingMachine(mc);
                          machineForm.setFieldsValue({
                            name: mc.name,
                            provider: mc.provider || 'aws',
                            ipOverride: mc.publicIp || '',
                          });
                        }}
                      />
                    </Tooltip>
                  </Space>
                </div>
                <Space size={6} wrap style={{ marginBottom: 8 }}>
                  <Tag>{providerLabel(mc.provider)}</Tag>
                  {mc.publicIp && <Tag color="geekblue">{mc.publicIp}</Tag>}
                </Space>
                {(mc.memTotalMB || 0) > 0 ? (
                  <Space direction="vertical" size={4} style={{ width: '100%', marginBottom: 6 }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                      <Text type="secondary">CPU Load</Text>
                      <Text>{(mc.load1m ?? 0).toFixed(2)}</Text>
                    </div>
                    <Progress percent={Math.min(100, Math.round((mc.load1m ?? 0) * 50))} size="small" strokeColor={getStrokeColor(Math.min(100, Math.round((mc.load1m ?? 0) * 50)))} showInfo={false} />
                    <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                      <Text type="secondary">RAM ({mc.memUsedMB ?? 0}/{mc.memTotalMB ?? 0} MiB)</Text>
                      <Text>{Math.round(mc.memPercent ?? 0)}%</Text>
                    </div>
                    <Progress percent={Math.round(mc.memPercent ?? 0)} size="small" strokeColor={getStrokeColor(Math.round(mc.memPercent ?? 0))} showInfo={false} />
                    <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                      <Text type="secondary">Disk ({mc.diskUsed || '--'}/{mc.diskTotal || '--'})</Text>
                      <Text>{Math.round(mc.diskPctNum ?? 0)}%</Text>
                    </div>
                    <Progress percent={Math.round(mc.diskPctNum ?? 0)} size="small" strokeColor={getStrokeColor(Math.round(mc.diskPctNum ?? 0))} showInfo={false} />
                  </Space>
                ) : null}
                <div style={{ fontSize: 12, color: '#9ca3af' }}>
                  {mc.lastSeen
                    ? `Last heartbeat: ${new Date(mc.lastSeen).toLocaleString()}`
                    : 'Run the 1-line install script on this node to stream heartbeats.'}
                </div>
              </div>
            </Col>
          ))}
        </Row>
      </Card>}

      {adminMatrix?.summary && (
        <Card
          size="small"
          title={
            <Space>
              <TeamOutlined style={{ color: '#fbbf24' }} />
              <span>Admin Platform Matrix — All Users &amp; Machines</span>
              <Tag color="gold">{adminMatrix.summary.totalUsers} Users</Tag>
              <Tag color="blue">{adminMatrix.summary.totalMachines} Machines</Tag>
            </Space>
          }
          extra={
            <Button size="small" type="primary" onClick={() => onNavigate('admin')}>
              Full Admin Matrix →
            </Button>
          }
        >
          <Row gutter={[10, 10]}>
            {(adminMatrix.users || []).slice(0, 6).map((u) => (
              <Col xs={24} sm={12} md={8} key={u.id}>
                <div className="nv-matrix-tile" style={{ cursor: 'pointer' }} onClick={() => onNavigate('admin')}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4 }}>
                    <Text strong ellipsis style={{ maxWidth: '68%' }}>{u.email}</Text>
                    <Tag color={u.role === 'super-admin' ? 'gold' : 'cyan'}>{u.role}</Tag>
                  </div>
                  <Text type="secondary" style={{ fontSize: 11, display: 'block', marginBottom: 6 }}>
                    {u.workspaceName || u.tenantId}
                  </Text>
                  <Space size={6} wrap>
                    <Tag color="green">{u.liveProjects}/{u.projects} apps live</Tag>
                    <Tag color="blue">{u.connectedMachines}/{u.machines} machines</Tag>
                  </Space>
                </div>
              </Col>
            ))}
          </Row>
        </Card>
      )}

      {projects.length > 0 && (
        <Card
          size="small"
          title={
            <Space>
              <AppstoreOutlined style={{ color: '#34d399' }} />
              <span>Service Health Matrix</span>
            </Space>
          }
          extra={
            <Button size="small" type="link" onClick={() => onNavigate('projects')}>
              Manage &amp; Rollback →
            </Button>
          }
        >
          <Row gutter={[10, 10]}>
            {projects.map((p) => {
              const live = (p.serviceState === 'active' || p.stack === 'frontend-static') && p.httpCode === 200;
              return (
                <Col xs={12} sm={8} md={6} lg={4} key={p.id}>
                  <Tooltip title={`${p.name} (${p.stack || 'node'}) · Port ${p.port || '--'}`}>
                    <div className="nv-matrix-tile" style={{ padding: '10px 12px', cursor: 'pointer' }} onClick={() => onNavigate('projects')}>
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                        <Text strong ellipsis style={{ maxWidth: '80%', fontSize: 12 }}>
                          {p.name}
                        </Text>
                        <Badge status={live ? 'success' : 'error'} />
                      </div>
                      <Text type="secondary" style={{ fontSize: 11, display: 'block', marginTop: 4 }}>
                        {live ? `200 OK · ${p.latencyMs ?? 0}ms` : p.serviceState || 'down'}
                      </Text>
                    </div>
                  </Tooltip>
                </Col>
              );
            })}
          </Row>
        </Card>
      )}
      <Modal
        title={editingMachine ? `Machine Settings — ${editingMachine.name}` : 'Machine Settings'}
        open={Boolean(editingMachine)}
        onCancel={() => setEditingMachine(null)}
        footer={[
          editingMachine && (
            <Popconfirm
              key="delete"
              title={`Remove ${editingMachine.name}?`}
              description="Projects on this machine will lose their node assignment."
              okText="Remove"
              okButtonProps={{ danger: true }}
              onConfirm={async () => {
                try {
                  const res = await fetch(`/api/machines?id=${encodeURIComponent(editingMachine.id)}`, { method: 'DELETE' });
                  if (res.ok) {
                    message.success('Machine removed');
                    setEditingMachine(null);
                    onRefresh?.();
                  } else {
                    message.error('Failed to remove machine');
                  }
                } catch {
                  message.error('Failed to remove machine');
                }
              }}
            >
              <Button danger icon={<DeleteOutlined />} style={{ float: 'left' }}>
                Remove
              </Button>
            </Popconfirm>
          ),
          <Button key="cancel" onClick={() => setEditingMachine(null)}>
            Cancel
          </Button>,
          <Button
            key="save"
            type="primary"
            loading={savingMachine}
            onClick={() => machineForm.submit()}
          >
            Save Config
          </Button>,
        ]}
      >
        <Form
          form={machineForm}
          layout="vertical"
          onFinish={async (values) => {
            if (!editingMachine) return;
            setSavingMachine(true);
            try {
              const res = await fetch(`/api/machines?id=${encodeURIComponent(editingMachine.id)}`, {
                method: 'PATCH',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(values),
              });
              const data = await res.json().catch(() => ({}));
              if (res.ok) {
                message.success('Machine configuration updated');
                setEditingMachine(null);
                onRefresh?.();
              } else {
                message.error(data.error || 'Failed to update machine');
              }
            } catch {
              message.error('Failed to update machine');
            } finally {
              setSavingMachine(false);
            }
          }}
        >
          <Form.Item name="name" label="Machine Name" rules={[{ required: true, message: 'Name is required' }]}>
            <Input placeholder="oci-prod-1" />
          </Form.Item>
          <Form.Item name="provider" label="Provider">
            <Select
              options={[
                { value: 'local', label: 'Local Laptop' },
                { value: 'aws', label: 'AWS EC2 / Lightsail' },
                { value: 'oracle', label: 'Oracle Cloud (OCI)' },
                { value: 'vps', label: 'Any VPS / Bare Metal' },
              ]}
            />
          </Form.Item>
          <Form.Item
            name="ipOverride"
            label="Manual Public IP Override (for Domain / DNS routing)"
            extra="Leave blank to use the auto-detected IP from agent heartbeats."
          >
            <Input placeholder="e.g. 130.210.57.178" />
          </Form.Item>
        </Form>
      </Modal>
    </Space>
  );
};
