import React, { useEffect, useState } from 'react';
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
    subtitle: 'macOS / Linux / WSL2 · Zero port-forwarding (Cloudflare Tunnel)',
    icon: <LaptopOutlined style={{ fontSize: 22, color: '#a78bfa' }} />,
    tip: 'Uses Cloudflare Tunnel outbound-only connection. No router port forwarding or public IP needed.',
  },
  {
    id: 'aws',
    title: 'AWS EC2 / Lightsail',
    subtitle: 'Ubuntu · Direct Auto-HTTPS via Caddy',
    icon: <CloudOutlined style={{ fontSize: 22, color: '#fbbf24' }} />,
    tip: 'Ensure AWS Security Group allows inbound TCP 80 & 443 (and 22 for SSH if needed).',
  },
  {
    id: 'oracle',
    title: 'Oracle Cloud (OCI)',
    subtitle: 'Free-Tier ARM / x86 Ubuntu · Auto-iptables + Caddy',
    icon: <CloudServerOutlined style={{ fontSize: 22, color: '#fb7185' }} />,
    tip: 'In OCI VCN Security List, allow Ingress TCP 80 & 443. The installer also opens Ubuntu iptables automatically.',
  },
  {
    id: 'vps',
    title: 'Any VPS / Bare Metal',
    subtitle: 'DigitalOcean, Hetzner, Vultr, Linode',
    icon: <DesktopOutlined style={{ fontSize: 22, color: '#34d399' }} />,
    tip: 'Works on any Ubuntu 22.04+ / Debian 12+ server with sudo access.',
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

  const loadMachines = async () => {
    try {
      const res = await fetch('/api/machines');
      if (res.ok) {
        const data = await res.json();
        setMachines(data.machines || []);
      }
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    if (open) loadMachines();
  }, [open]);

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
        message.success('Connect command generated!');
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
            message="Workspace created! Choose where you want to host your apps — your local laptop, Oracle Cloud, AWS EC2, or any VPS."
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
                  onClick={() => setProvider(p.id)}
                  style={{
                    borderColor: active ? '#7c3aed' : undefined,
                    background: active ? 'rgba(124, 58, 237, 0.14)' : undefined,
                  }}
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

        <Alert type="info" showIcon message={selectedMeta.tip} />

        <Space.Compact style={{ width: '100%' }}>
          <Input
            placeholder={`Machine name (e.g. ${provider}-prod)`}
            value={name}
            onChange={(e) => setName(e.target.value)}
            onPressEnter={handleGenerate}
          />
          <Button type="primary" loading={creating} onClick={handleGenerate}>
            Generate 1-Line Connect Command
          </Button>
        </Space.Compact>

        {installCmd && (
          <Card size="small" title="Run this command on your machine">
            <Space direction="vertical" style={{ width: '100%' }}>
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
          <Card size="small" title={`Connected Machines (${machines.length})`}>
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
