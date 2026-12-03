import React from 'react';
import { Card, Row, Col, Statistic, Progress, Space, Button, Typography } from 'antd';
import { PlusOutlined, ProjectOutlined, RobotOutlined, CheckCircleOutlined, CodeOutlined } from '@ant-design/icons';
import type { MetricsPayload, Project } from '../types';

const { Text, Title } = Typography;

interface OverviewPageProps {
  projects: Project[];
  metricsPayload: MetricsPayload;
  onNavigate: (key: string) => void;
  onOpenCreate: () => void;
}

const getStrokeColor = (val: number) => {
  if (val >= 90) return '#ff4d4f';
  if (val >= 70) return '#faad44';
  return '#52c41a';
};

export const OverviewPage: React.FC<OverviewPageProps> = ({
  projects,
  metricsPayload,
  onNavigate,
  onOpenCreate,
}) => {
  const m = metricsPayload.metrics || {};
  const runningCount = projects.filter((p) => p.serviceState === 'active' || p.httpCode === 200).length;
  const cpu = Math.min(100, Math.round((m.cpuLoad1 ?? 0) * 50));
  const mem = Math.round(m.memPercent ?? 0);
  const disk = Math.round(m.diskPctNum ?? 0);

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card>
        <Row align="middle" justify="space-between" gutter={[16, 16]}>
          <Col>
            <Space direction="vertical" size={2}>
              <Title level={4} style={{ margin: 0 }}>
                <CheckCircleOutlined style={{ color: '#52c41a', marginRight: 8 }} />
                {m.hostname || 'EC2 Host'} — System Healthy
              </Title>
              <Text type="secondary">
                {runningCount} of {projects.length} services live
                {metricsPayload.mainDomain ? ` · Main Domain: ${metricsPayload.mainDomain}` : ''}
                {m.uptime ? ` · Uptime ${m.uptime}` : ''}
              </Text>
            </Space>
          </Col>
          <Col>
            <Space wrap>
              <Button type="primary" icon={<PlusOutlined />} onClick={onOpenCreate}>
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
      </Card>

      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic title="Live Services" value={runningCount} suffix={`/ ${projects.length}`} />
            <Text type="secondary">Auto-main-sync active</Text>
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic title="CPU Load (1m)" value={m.cpuLoad1 ?? 0} precision={2} />
            <Progress percent={cpu} strokeColor={getStrokeColor(cpu)} showInfo={false} />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic title="Memory" value={mem} suffix="%" />
            <Text type="secondary">{m.memUsedMB ?? 0} / {m.memTotalMB ?? 0} MiB</Text>
            <Progress percent={mem} strokeColor={getStrokeColor(mem)} showInfo={false} />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic title="Disk" value={disk} suffix="%" />
            <Text type="secondary">{m.diskUsed || '--'} / {m.diskTotal || '--'}</Text>
            <Progress percent={disk} strokeColor={getStrokeColor(disk)} showInfo={false} />
          </Card>
        </Col>
      </Row>
    </Space>
  );
};
