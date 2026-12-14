import React, { useState } from 'react';
import { Card, Space, Input, Button, Alert, Tag, Row, Col, Statistic, message } from 'antd';
import { SafetyOutlined } from '@ant-design/icons';
import type { MetricsPayload } from '../../types';

interface SecurityPageProps {
  metricsPayload: MetricsPayload;
  onRefresh: () => void;
}

export const SecurityPage: React.FC<SecurityPageProps> = ({ metricsPayload, onRefresh }) => {
  const [blockIp, setBlockIp] = useState('');
  const [saving, setSaving] = useState(false);

  const sec = metricsPayload.security || {};
  const cfg = sec.config || {};
  const blockedIps = cfg.blockedIps || [];

  const handleBlock = async (action: 'block' | 'unblock', targetIp?: string) => {
    const ip = (targetIp ?? blockIp).trim();
    if (!ip) {
      message.warning('Enter an IP address');
      return;
    }
    setSaving(true);
    try {
      const res = await fetch('/api/security/block', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action, ip }),
      });
      if (res.ok) {
        message.success(action === 'block' ? `Blocked ${ip}` : `Unblocked ${ip}`);
        if (action === 'block') setBlockIp('');
        onRefresh();
      } else {
        const err = await res.json().catch(() => ({}));
        message.error(err.error || 'Security action failed');
      }
    } catch {
      message.error('Security request failed');
    } finally {
      setSaving(false);
    }
  };

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Row gutter={[16, 16]}>
        <Col xs={24} sm={8}>
          <Card>
            <Statistic title="Allowed Requests" value={sec.totalAllowed ?? 0} />
          </Card>
        </Col>
        <Col xs={24} sm={8}>
          <Card>
            <Statistic title="Blocked (429 / 403)" value={sec.totalBlocked ?? 0} />
          </Card>
        </Col>
        <Col xs={24} sm={8}>
          <Card>
            <Statistic
              title="Rate Limit"
              value={cfg.rateLimitEnabled !== false ? `${cfg.requestsPerMin || 120}/min` : 'OFF'}
            />
          </Card>
        </Col>
      </Row>

      <Card title={<><SafetyOutlined /> Firewall &amp; IP Blocklist</>}>
        <Space direction="vertical" size="middle" style={{ width: '100%', maxWidth: 560 }}>
          <Alert
            type="info"
            showIcon
            message="Security Headers (CSP, HSTS, X-Frame-Options, nosniff), CSRF Origin Guard, and Per-IP Rate Limiter are active."
          />
          <Space.Compact style={{ width: '100%' }}>
            <Input
              placeholder="IP or CIDR (e.g. 192.168.1.50)"
              value={blockIp}
              onChange={(e) => setBlockIp(e.target.value)}
              onPressEnter={() => handleBlock('block')}
            />
            <Button danger type="primary" loading={saving} onClick={() => handleBlock('block')}>
              Block IP
            </Button>
          </Space.Compact>
          <Space wrap>
            {blockedIps.length === 0 ? (
              <Tag>No blocked IPs</Tag>
            ) : (
              blockedIps.map((ip) => (
                <Tag key={ip} color="red" closable onClose={() => handleBlock('unblock', ip)}>
                  {ip}
                </Tag>
              ))
            )}
          </Space>
        </Space>
      </Card>
    </Space>
  );
};
