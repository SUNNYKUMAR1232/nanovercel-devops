import React, { useEffect, useState } from 'react';
import { Alert, Badge, Button, Card, Col, Progress, Row, Space, Table, Tag, Typography } from 'antd';
import { CloudServerOutlined, ReloadOutlined } from '@ant-design/icons';
import type { BeszelContainer, BeszelOverviewResponse, BeszelSystem } from '../types';

const { Text } = Typography;

const numVal = (info: Record<string, number | string | boolean> | undefined, key: string): number => {
  if (!info) return 0;
  const v = info[key];
  return typeof v === 'number' ? Math.round(v * 10) / 10 : 0;
};

const statusColor = (val: number) => {
  if (val >= 95) return '#ff4d4f';
  if (val >= 85) return '#faad14';
  return '#52c41a';
};

export const BeszelMonitoringPanel: React.FC = () => {
  const [data, setData] = useState<BeszelOverviewResponse | null>(null);
  const [loading, setLoading] = useState(false);

  const load = async () => {
    setLoading(true);
    try {
      const res = await fetch('/api/monitoring/beszel/overview');
      if (res.ok) {
        const json: BeszelOverviewResponse = await res.json();
        setData(json);
      }
    } catch {
      // Ignore network errors; fallback UI handles it
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
    const id = setInterval(load, 15000);
    return () => clearInterval(id);
  }, []);

  if (!data) {
    return null;
  }

  const systemNameMap = new Map<string, string>();
  data.systems.forEach((s) => systemNameMap.set(s.id, s.name));

  return (
    <Card
      size="small"
      title={
        <Space>
          <CloudServerOutlined />
          <span>Beszel Infrastructure Monitoring</span>
          {data.configured ? (
            data.reachable ? (
              <Tag color="success">Connected</Tag>
            ) : (
              <Tag color="error">Unreachable</Tag>
            )
          ) : (
            <Tag color="default">Not Configured (Using /proc fallback)</Tag>
          )}
        </Space>
      }
      extra={
        <Button size="small" icon={<ReloadOutlined />} loading={loading} onClick={load}>
          Refresh
        </Button>
      }
    >
      {!data.configured && (
        <Alert
          type="info"
          showIcon
          message="Self-hosted Beszel Hub not running"
          description="Start the local beszel/ hub (e.g. BESZEL_URL=http://127.0.0.1:8090) to stream multi-server and container metrics."
        />
      )}

      {data.configured && !data.reachable && (
        <Alert
          type="warning"
          showIcon
          message="Beszel Hub unreachable"
          description={data.error || 'Falling back to local /proc metrics.'}
        />
      )}

      {data.reachable && data.systems.length === 0 && (
        <Alert
          type="info"
          showIcon
          message="Connected to Beszel Hub — no servers registered yet"
          description="Add your servers (e.g. aws-edge on 127.0.0.1:45876) in Beszel Hub to stream live CPU, RAM, Disk, and container metrics here."
        />
      )}

      {data.reachable && data.systems.length > 0 && (
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Row gutter={[12, 12]}>
            {data.systems.map((sys: BeszelSystem) => {
              const cpu = numVal(sys.info, 'cpu');
              const mem = numVal(sys.info, 'mp');
              const disk = numVal(sys.info, 'dp');
              const isUp = sys.status === 'up';
              return (
                <Col xs={24} md={12} key={sys.id}>
                  <Card size="small" type="inner" title={
                    <Space>
                      <Badge status={isUp ? 'success' : 'error'} />
                      <Text strong>{sys.name}</Text>
                      <Text type="secondary" style={{ fontSize: 12 }}>{sys.host}</Text>
                    </Space>
                  }>
                    <Row gutter={12}>
                      <Col span={8}>
                        <Text type="secondary" style={{ fontSize: 12 }}>CPU</Text>
                        <Progress percent={cpu} size="small" strokeColor={statusColor(cpu)} />
                      </Col>
                      <Col span={8}>
                        <Text type="secondary" style={{ fontSize: 12 }}>RAM</Text>
                        <Progress percent={mem} size="small" strokeColor={statusColor(mem)} />
                      </Col>
                      <Col span={8}>
                        <Text type="secondary" style={{ fontSize: 12 }}>Disk</Text>
                        <Progress percent={disk} size="small" strokeColor={statusColor(disk)} />
                      </Col>
                    </Row>
                  </Card>
                </Col>
              );
            })}
          </Row>

          {data.containers.length > 0 && (
            <Table<BeszelContainer>
              size="small"
              rowKey={(r) => `${r.system}-${r.name}`}
              dataSource={data.containers}
              pagination={{ pageSize: 8, hideOnSinglePage: true }}
              columns={[
                { title: 'Container', dataIndex: 'name', key: 'name', render: (v: string) => <Text strong>{v}</Text> },
                {
                  title: 'Server',
                  dataIndex: 'system',
                  key: 'system',
                  render: (id: string) => <Tag>{systemNameMap.get(id) || id}</Tag>,
                },
                {
                  title: 'CPU %',
                  dataIndex: 'cpu',
                  key: 'cpu',
                  render: (v: number) => `${(v ?? 0).toFixed(1)}%`,
                },
                {
                  title: 'RAM (MB)',
                  dataIndex: 'mem',
                  key: 'mem',
                  render: (v: number) => `${Math.round(v ?? 0)} MB`,
                },
              ]}
            />
          )}
        </Space>
      )}
    </Card>
  );
};
