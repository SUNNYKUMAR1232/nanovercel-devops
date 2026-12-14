import React, { useEffect, useState } from 'react';
import { Card, Space, Input, Button, Alert, Switch, Select, message, Typography } from 'antd';
import { GlobalOutlined, CloudSyncOutlined } from '@ant-design/icons';
import type { MetricsPayload } from '../../types';

const { Text } = Typography;

interface DomainsPageProps {
  metricsPayload: MetricsPayload;
  onRefresh: () => void;
}

export const DomainsPage: React.FC<DomainsPageProps> = ({ metricsPayload, onRefresh }) => {
  const [mainDomain, setMainDomain] = useState(metricsPayload.mainDomain || '');
  const [ssl, setSsl] = useState(metricsPayload.mainDomainSsl ?? true);
  const [saving, setSaving] = useState(false);

  const [autoEnabled, setAutoEnabled] = useState(!!metricsPayload.dnsAuto?.enabled);
  const [provider, setProvider] = useState(metricsPayload.dnsAuto?.provider || 'dnsexit');
  const [apiToken, setApiToken] = useState('');
  const [syncingDns, setSyncingDns] = useState(false);

  useEffect(() => {
    if (metricsPayload.mainDomain) setMainDomain(metricsPayload.mainDomain);
    if (typeof metricsPayload.mainDomainSsl === 'boolean') setSsl(metricsPayload.mainDomainSsl);
    if (metricsPayload.dnsAuto) {
      setAutoEnabled(!!metricsPayload.dnsAuto.enabled);
      if (metricsPayload.dnsAuto.provider) setProvider(metricsPayload.dnsAuto.provider);
    }
  }, [metricsPayload.mainDomain, metricsPayload.mainDomainSsl, metricsPayload.dnsAuto?.enabled, metricsPayload.dnsAuto?.provider]);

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
        body: JSON.stringify({ domain: mainDomain.trim(), ssl }),
      });
      if (res.ok) {
        message.success('Main root domain updated');
        onRefresh();
      } else {
        const err = await res.json().catch(() => ({}));
        message.error(err.error || 'Failed to update main domain');
      }
    } catch {
      message.error('Domain update failed');
    } finally {
      setSaving(false);
    }
  };

  const handleSaveAutoDNS = async () => {
    setSyncingDns(true);
    try {
      const res = await fetch('/api/domains/auto-dns', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          enabled: autoEnabled,
          provider,
          apiToken: apiToken.trim(),
          createWildcard: true,
          autoSyncApps: true,
          syncNow: true,
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setApiToken('');
        message.success(`Auto-DNS synced (${data.synced || 0} records)`);
        onRefresh();
      } else {
        message.error(data.error || 'Auto-DNS sync failed');
      }
    } catch {
      message.error('Auto-DNS request failed');
    } finally {
      setSyncingDns(false);
    }
  };

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card title={<><GlobalOutlined /> Main Root Domain &amp; Auto-Subdomains</>}>
        <Space direction="vertical" size="middle" style={{ width: '100%', maxWidth: 560 }}>
          <Alert
            type="info"
            showIcon
            message="Serves NanoVercel at https://<domain>/ and automatically routes every project as <project>.<domain>."
          />
          <Space.Compact style={{ width: '100%' }}>
            <Input
              placeholder="yupy.run.place"
              value={mainDomain}
              onChange={(e) => setMainDomain(e.target.value)}
              onPressEnter={handleSave}
            />
            <Button type="primary" loading={saving} onClick={handleSave}>
              Save Main Domain
            </Button>
          </Space.Compact>
          <Space>
            <Switch checked={ssl} onChange={setSsl} />
            <Text>Enable Auto-HTTPS (Let&apos;s Encrypt via Caddy)</Text>
          </Space>
        </Space>
      </Card>

      {metricsPayload.dnsAuto && <Card title={<><CloudSyncOutlined /> Auto-DNS Subdomain Provisioning</>}>
        <Space direction="vertical" size="middle" style={{ width: '100%', maxWidth: 560 }}>
          <Space>
            <Switch checked={autoEnabled} onChange={setAutoEnabled} />
            <Text>Automatically create * wildcard &amp; per-project A records</Text>
          </Space>
          <Space wrap style={{ width: '100%' }}>
            <Select
              value={provider}
              onChange={setProvider}
              style={{ width: 200 }}
              options={[
                { value: 'dnsexit', label: 'DNSExit API (run.place)' },
                { value: 'cloudflare', label: 'Cloudflare DNS API' },
              ]}
            />
            <Input.Password
              placeholder={metricsPayload.dnsAuto?.tokenSet ? 'API Key saved (leave blank to keep)' : 'DNS API Key / Token'}
              value={apiToken}
              onChange={(e) => setApiToken(e.target.value)}
              style={{ width: 260 }}
            />
          </Space>
          {metricsPayload.dnsAuto?.lastSyncStatus && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              Last sync: {metricsPayload.dnsAuto.lastSyncStatus}
            </Text>
          )}
          <Button type="primary" loading={syncingDns} onClick={handleSaveAutoDNS}>
            Save &amp; Sync DNS Now
          </Button>
        </Space>
      </Card>}
    </Space>
  );
};
