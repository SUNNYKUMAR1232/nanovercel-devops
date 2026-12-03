import React, { useCallback, useEffect, useState } from 'react';
import { Modal, Card, Row, Col, Input, Button, Space, Tag, Typography, Alert, message } from 'antd';
import {
  LaptopOutlined,
  CloudServerOutlined,
  CloudOutlined,
  DesktopOutlined,
  CopyOutlined,
  DeleteOutlined,
  CheckCircleOutlined,
} from '@ant-design/icons';

const { Text } = Typography;

interface MachineItem {
  id: string;
  name: string;
  provider: string;
  status: string;
  publicIp?: string;
  installCmd?: string;
}

const PROVIDERS = [
  {
    id: 'local',
    title: 'Local Laptop',
    subtitle: 'Linux / WSL2 with systemd · Outbound HTTPS only',
    icon: <LaptopOutlined style={{ fontSize: 22, color: '#60a5fa' }} />,
    tip: 'Requires Linux with systemd. No inbound ports or router changes are needed.',
  },
  {
    id: 'aws',
    title: 'AWS EC2 / Lightsail',
    subtitle: 'Ubuntu / Debian · Outbound HTTPS machine agent',
    icon: <CloudOutlined style={{ fontSize: 22, color: '#fbbf24' }} />,
    tip: 'Allow outbound HTTPS (TCP 443). No inbound ports need to be opened.',
  },
  {
    id: 'oracle',
    title: 'Oracle Cloud (OCI)',
    subtitle: 'Free-Tier ARM / x86 Ubuntu · Outbound HTTPS machine agent',
    icon: <CloudServerOutlined style={{ fontSize: 22, color: '#fb7185' }} />,
    tip: 'Allow outbound HTTPS (TCP 443). The agent does not change OCI security lists or host firewall rules.',
  },
  {
    id: 'vps',
    title: 'Any VPS / Bare Metal',
    subtitle: 'DigitalOcean, Hetzner, Vultr, Linode',
    icon: <DesktopOutlined style={{ fontSize: 22, color: '#34d399' }} />,
    tip: 'Requires Linux with systemd and outbound HTTPS (TCP 443). No inbound ports need to be opened.',
  },
];

interface ConnectMachineModalProps {
  open: boolean;
  isFirstTime?: boolean;
  onClose: () => void;
}

export const ConnectMachineModal: React.FC<ConnectMachineModalProps> = ({ open, isFirstTime, onClose }) => {
  const [provider, setProvider] = useState('local');
  const [name, setName] = useState('');
  const [creating, setCreating] = useState(false);
  const [installCmd, setInstallCmd] = useState('');
  const [machines, setMachines] = useState<MachineItem[]>([]);

  const loadMachines = useCallback(async () => {
    try {
      const res = await fetch('/api/machines');
      if (res.ok) {
        const data = await res.json();
        setMachines(data.machines || []);
      }
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    if (!open) return undefined;
    void loadMachines();
    const timer = window.setInterval(() => void loadMachines(), 10000);
    return () => window.clearInterval(timer);
  }, [loadMachines, open]);

  const handleGenerate = async () => {
    setCreating(true);
    try {
      const res = await fetch('/api/machines', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider, name: name.trim() || `${provider}-node` }),
      });
      const data = await res.json();
      if (res.ok) {
        setInstallCmd(data.installCmd || '');
        setName('');
        message.success('Machine agent command generated!');
        loadMachines();
      } else {
        message.error(data.error || 'Failed to register machine');
      }
    } catch {
      message.error('Request failed');
    } finally {
      setCreating(false);
    }
  };

  const handleDelete = async (id: string) => {
    try {
      const res = await fetch(`/api/machines?id=${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (res.ok) {
        message.success('Machine removed');
        loadMachines();
      }
    } catch {
      // ignore
    }
  };

  const selectedMeta = PROVIDERS.find((p) => p.id === provider) || PROVIDERS[0];

  return (
    <Modal
      title={isFirstTime ? 'Welcome! Connect Your First Machine' : 'Connect a Machine (Local, Oracle, AWS, VPS)'}
      open={open}
      onCancel={onClose}
      footer={null}
      width={720}
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        {isFirstTime && (
          <Alert
            type="success"
            showIcon
            message="Workspace created! Register a Linux machine to view its online status in NanoVercel."
          />
        )}

        <Row gutter={[12, 12]}>
          {PROVIDERS.map((p) => {
            const active = provider === p.id;
            return (
              <Col xs={24} sm={12} key={p.id}>
                <Card
                  size="small"
                  hoverable
                  className={active ? 'nv-provider-card nv-provider-card-active' : 'nv-provider-card'}
                  onClick={() => setProvider(p.id)}
                >
                  <Space align="start">
                    {p.icon}
                    <div>
                      <Text strong>{p.title}</Text>
                      <div style={{ fontSize: 11, color: '#9ca3af' }}>{p.subtitle}</div>
                    </div>
                  </Space>
                </Card>
              </Col>
            );
          })}
        </Row>

        <Alert
          type="info"
          showIcon
          message={selectedMeta.tip}
          description="The agent sends a heartbeat and reports online status only. It does not install the control plane or run deployments."
        />

        <Space.Compact style={{ width: '100%' }}>
          <Input
            placeholder={`Machine name (e.g. ${provider}-prod)`}
            value={name}
            onChange={(e) => setName(e.target.value)}
            onPressEnter={handleGenerate}
          />
          <Button type="primary" loading={creating} onClick={handleGenerate}>
            Generate Agent Install Command
          </Button>
        </Space.Compact>

        {installCmd && (
          <Card size="small" title="Run once on your Linux machine">
            <Space direction="vertical" style={{ width: '100%' }}>
              <Text type="warning">
                This command contains a machine credential. Only run it on the intended server, and rotate the token if it is exposed.
              </Text>
              <pre className="nv-logs-pre" style={{ margin: 0, padding: 10 }}>
                {installCmd}
              </pre>
              <Button
                icon={<CopyOutlined />}
                onClick={() => {
                  navigator.clipboard.writeText(installCmd);
                  message.success('Copied install command!');
                }}
              >
                Copy Command
              </Button>
            </Space>
          </Card>
        )}

        {machines.length > 0 && (
          <Card size="small" title={`Registered Machines (${machines.length})`}>
            <Space direction="vertical" style={{ width: '100%' }}>
              {machines.map((m) => (
                <div
                  key={m.id}
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    gap: 8,
                    padding: '4px 0',
                  }}
                >
                  <Space>
                    <CheckCircleOutlined style={{ color: m.status === 'connected' ? '#34d399' : '#fbbf24' }} />
                    <Text strong>{m.name}</Text>
                    <Tag>{m.provider.toUpperCase()}</Tag>
                    <Tag color={m.status === 'connected' ? 'green' : 'gold'}>{m.status}</Tag>
                  </Space>
                  <Space>
                    {m.installCmd && (
                      <Button
                        size="small"
                        icon={<CopyOutlined />}
                        onClick={() => {
                          navigator.clipboard.writeText(m.installCmd || '');
                          message.success('Copied command');
                        }}
                      >
                        Copy
                      </Button>
                    )}
                    <Button size="small" danger icon={<DeleteOutlined />} onClick={() => handleDelete(m.id)} />
                  </Space>
                </div>
              ))}
            </Space>
          </Card>
        )}
      </Space>
    </Modal>
  );
};
