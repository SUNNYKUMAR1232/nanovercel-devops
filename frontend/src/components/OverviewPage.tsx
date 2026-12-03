import React from 'react';
import { Card, Row, Col, Statistic, Progress, Space, Button, Typography } from 'antd';
import { PlusOutlined, ProjectOutlined, RobotOutlined, CheckCircleOutlined } from '@ant-design/icons';
import type { Metrics, Project } from '../types';

const { Text, Title } = Typography;

interface OverviewPageProps {
  projects: Project[];
  metrics: Metrics;
  onNavigate: (key: string) => void;
  onOpenCreate: () => void;
}

const getStrokeColor = (val: number) => {
  if (val >= 90) return '#ff4d4f';
  if (val >= 70) return '#faad14';
  return '#52c41a';
};

export const OverviewPage: React.FC<OverviewPageProps> = ({
  projects,
  metrics,
  onNavigate,
  onOpenCreate,
}) => {
  const runningCount = projects.filter((p) => p.status === 'running').length;
  const cpu = Math.round(metrics.cpu_percent ?? 0);
  const mem = Math.round(metrics.memory_percent ?? 0);
  const disk = Math.round(metrics.disk_percent ?? 0);

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card>
        <Row align="middle" justify="space-between" gutter={[16, 16]}>
          <Col>
            <Space direction="vertical" size={2}>
              <Title level={4} style={{ margin: 0 }}>
                <CheckCircleOutlined style={{ color: '#52c41a', marginRight: 8 }} />
                System Healthy
              </Title>
              <Text type="secondary">
                {runningCount} of {projects.length} services running
                {metrics.uptime ? ` · Uptime ${metrics.uptime}` : ''}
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
            <Statistic title="Active Services" value={runningCount} suffix={`/ ${projects.length}`} />
            <Text type="secondary">Managed deployments</Text>
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic title="CPU Load" value={cpu} suffix="%" />
            <Progress percent={cpu} strokeColor={getStrokeColor(cpu)} showInfo={false} />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic title="Memory" value={mem} suffix="%" />
            <Progress percent={mem} strokeColor={getStrokeColor(mem)} showInfo={false} />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Statistic title="Disk" value={disk} suffix="%" />
            <Progress percent={disk} strokeColor={getStrokeColor(disk)} showInfo={false} />
          </Card>
        </Col>
      </Row>
    </Space>
  );
};
