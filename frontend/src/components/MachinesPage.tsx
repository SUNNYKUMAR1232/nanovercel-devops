import React, { useEffect, useState } from 'react';
import {
  Card,
  Table,
  Tag,
  Button,
  Space,
  Modal,
  Input,
  Typography,
  message,
  Drawer,
  Descriptions,
  Alert,
  Empty,
} from 'antd';
import {
  CloudServerOutlined,
  SettingOutlined,
  DesktopOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { BeszelMonitoringPanel } from './BeszelMonitoringPanel';

const { Text } = Typography;

export interface Machine {
  id: string;
  name: string;
  status?: string;
  public_ip?: string;
  publicIp?: string;
  ip_override?: string;
  ipOverride?: string;
  last_heartbeat?: string;
  lastSeen?: string;
  os?: string;
  arch?: string;
}

export const MachinesPage: React.FC = () => {
  const [machines, setMachines] = useState<Machine[]>([]);
  const [loading, setLoading] = useState(false);

  const [settingsMachine, setSettingsMachine] = useState<Machine | null>(null);
  const [ipOverride, setIpOverride] = useState('');
  const [saving, setSaving] = useState(false);

  const [consoleMachine, setConsoleMachine] = useState<Machine | null>(null);

  const fetchMachines = async () => {
    setLoading(true);
    try {
      const res = await fetch('/api/machines');
      if (res.ok) {
        const data = await res.json();
        setMachines(Array.isArray(data) ? data : data.machines || []);
      }
    } catch {
      message.error('Failed to load machines');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchMachines();
  }, []);

  const openSettings = (m: Machine) => {
    setSettingsMachine(m);
    setIpOverride(m.ipOverride || m.ip_override || '');
  };

  const handleSaveSettings = async (clearOverride = false) => {
    if (!settingsMachine) return;
    setSaving(true);
    try {
      const res = await fetch('/api/machines/settings', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          machineId: settingsMachine.id,
          ipOverride: clearOverride ? '' : ipOverride.trim(),
        }),
      });
      if (res.ok) {
        message.success(clearOverride ? 'IP override cleared' : 'Machine settings updated');
        setSettingsMachine(null);
        fetchMachines();
      } else {
        const err = await res.json().catch(() => ({}));
        message.error(err.error || 'Failed to update machine settings');
      }
    } catch {
      message.error('Settings request failed');
    } finally {
      setSaving(false);
    }
  };

  const columns = [
    {
      title: 'Machine',
      dataIndex: 'name',
      key: 'name',
      render: (name: string) => <Text strong>{name}</Text>,
    },
    {
      title: 'Status',
      dataIndex: 'status',
      key: 'status',
      render: (s: string) => (
        <Tag color={s === 'online' ? 'green' : 'default'}>
          {(s || 'offline').toUpperCase()}
        </Tag>
      ),
    },
    {
      title: 'Public IP',
      key: 'ip',
      render: (_: unknown, m: Machine) => (
        <Space>
          <Text>{m.ipOverride || m.ip_override || m.publicIp || m.public_ip || '—'}</Text>
          {(m.ipOverride || m.ip_override) && <Tag color="blue">Override</Tag>}
        </Space>
      ),
    },
    {
      title: 'Actions',
      key: 'actions',
      render: (_: unknown, m: Machine) => (
        <Space>
          <Button size="small" icon={<DesktopOutlined />} onClick={() => setConsoleMachine(m)}>
            Console
          </Button>
          <Button size="small" icon={<SettingOutlined />} onClick={() => openSettings(m)}>
            Settings
          </Button>
        </Space>
      ),
    },
  ];

  return (
    <>
      <Card
        title={<><CloudServerOutlined /> Connected Machines</>}
        extra={
          <Button icon={<ReloadOutlined />} onClick={fetchMachines} loading={loading}>
            Refresh
          </Button>
        }
      >
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 16 }}
          message="Ensure inbound TCP ports 80 and 443 are open in your cloud security group / firewall for Caddy TLS."
        />
        {machines.length === 0 && !loading ? (
          <Empty description="No machines connected yet" />
        ) : (
          <Table rowKey="id" dataSource={machines} columns={columns} loading={loading} pagination={{ pageSize: 10 }} />
        )}
      </Card>
      <div style={{ marginTop: 16 }}>
        <BeszelMonitoringPanel />
      </div>

      <Modal
        title={settingsMachine ? `Machine Settings — ${settingsMachine.name}` : 'Machine Settings'}
        open={!!settingsMachine}
        onCancel={() => setSettingsMachine(null)}
        footer={[
          <Button key="clear" onClick={() => handleSaveSettings(true)} disabled={saving}>
            Clear Override
          </Button>,
          <Button key="cancel" onClick={() => setSettingsMachine(null)}>
            Cancel
          </Button>,
          <Button key="save" type="primary" loading={saving} onClick={() => handleSaveSettings(false)}>
            Save
          </Button>,
        ]}
      >
        <Space direction="vertical" style={{ width: '100%' }}>
          <Text type="secondary">Manual Public IP Override (leave empty to use heartbeat IP):</Text>
          <Input
            placeholder="e.g. 203.0.113.10"
            value={ipOverride}
            onChange={(e) => setIpOverride(e.target.value)}
          />
        </Space>
      </Modal>

      <Drawer
        title={consoleMachine ? `Managed Console — ${consoleMachine.name}` : 'Managed Console'}
        open={!!consoleMachine}
        onClose={() => setConsoleMachine(null)}
        width={520}
      >
        {consoleMachine && (
          <Descriptions column={1} bordered size="small">
            <Descriptions.Item label="Machine ID">{consoleMachine.id}</Descriptions.Item>
            <Descriptions.Item label="Status">
              <Tag color={consoleMachine.status === 'online' ? 'green' : 'default'}>
                {(consoleMachine.status || 'offline').toUpperCase()}
              </Tag>
            </Descriptions.Item>
            <Descriptions.Item label="Effective IP">
              {consoleMachine.ipOverride || consoleMachine.ip_override || consoleMachine.publicIp || consoleMachine.public_ip || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="OS / Arch">
              {consoleMachine.os || 'linux'} / {consoleMachine.arch || 'amd64'}
            </Descriptions.Item>
            <Descriptions.Item label="Last Heartbeat">
              {consoleMachine.lastSeen || consoleMachine.last_heartbeat || '—'}
            </Descriptions.Item>
          </Descriptions>
        )}
      </Drawer>
    </>
  );
};
