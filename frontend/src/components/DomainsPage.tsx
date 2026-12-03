import React, { useState } from 'react';
import { Card, Space, Input, Button, Alert, message } from 'antd';
import { GlobalOutlined } from '@ant-design/icons';

export const DomainsPage: React.FC = () => {
  const [mainDomain, setMainDomain] = useState('');
  const [saving, setSaving] = useState(false);

  const handleSave = async () => {
    if (!mainDomain.trim()) {
      message.warning('Enter a domain name');
      return;
    }
    setSaving(true);
    try {
      const res = await fetch('/api/domains/main', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ domain: mainDomain.trim() }),
      });
      if (res.ok) {
        message.success('Main domain updated');
      } else {
        message.error('Failed to update main domain');
      }
    } catch {
      message.error('Domain update failed');
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card title={<><GlobalOutlined /> Primary Domain & SSL</>}>
      <Space direction="vertical" size="middle" style={{ width: '100%', maxWidth: 520 }}>
        <Alert
          type="info"
          showIcon
          message="Configure your server's main domain for automatic Caddy HTTPS routing."
        />
        <Space.Compact style={{ width: '100%' }}>
          <Input
            placeholder="deploy.example.com"
            value={mainDomain}
            onChange={(e) => setMainDomain(e.target.value)}
            onPressEnter={handleSave}
          />
          <Button type="primary" loading={saving} onClick={handleSave}>
            Save Domain
          </Button>
        </Space.Compact>
      </Space>
    </Card>
  );
};
