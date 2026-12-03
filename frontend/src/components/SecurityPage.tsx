import React, { useState } from 'react';
import { Card, Space, Input, Button, Alert, message } from 'antd';
import { SafetyOutlined } from '@ant-design/icons';

export const SecurityPage: React.FC = () => {
  const [blockIp, setBlockIp] = useState('');
  const [saving, setSaving] = useState(false);

  const handleBlock = async () => {
    if (!blockIp.trim()) {
      message.warning('Enter an IP address');
      return;
    }
    setSaving(true);
    try {
      const res = await fetch('/api/security/block', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ip: blockIp.trim() }),
      });
      if (res.ok) {
        message.success(`Blocked IP ${blockIp.trim()}`);
        setBlockIp('');
      } else {
        message.error('Failed to block IP');
      }
    } catch {
      message.error('Security request failed');
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card title={<><SafetyOutlined /> Firewall & IP Blocking</>}>
      <Space direction="vertical" size="middle" style={{ width: '100%', maxWidth: 520 }}>
        <Alert
          type="warning"
          showIcon
          message="Block abusive IP addresses from accessing your hosted services."
        />
        <Space.Compact style={{ width: '100%' }}>
          <Input
            placeholder="e.g. 192.168.1.50"
            value={blockIp}
            onChange={(e) => setBlockIp(e.target.value)}
            onPressEnter={handleBlock}
          />
          <Button danger type="primary" loading={saving} onClick={handleBlock}>
            Block IP
          </Button>
        </Space.Compact>
      </Space>
    </Card>
  );
};
