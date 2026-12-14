import React, { useEffect, useState } from 'react';
import { Alert, Button, Card, Modal, Space, Tag, Typography, message, Input } from 'antd';
import { CopyOutlined, KeyOutlined, ReloadOutlined } from '@ant-design/icons';

const { Text } = Typography;

interface DemoAccountStatus {
  enabled: boolean;
  email: string;
  projectCount: number;
  projectLimit: number;
  messagesUsed: number;
  dailyChatLimit: number;
  chatbotAvailable: boolean;
}

interface DemoCredentials {
  email: string;
  password: string;
}

const readError = async (response: Response) => {
  const data = await response.json().catch(() => ({}));
  return new Error(data.error || 'Demo account request failed');
};

export const DemoAccountManager: React.FC = () => {
  const [status, setStatus] = useState<DemoAccountStatus | null>(null);
  const [loading, setLoading] = useState(false);
  const [statusLoading, setStatusLoading] = useState(true);
  const [credentials, setCredentials] = useState<DemoCredentials | null>(null);

  useEffect(() => {
    let active = true;
    fetch('/api/admin/demo-account')
      .then(async (response) => {
        if (!response.ok) throw await readError(response);
        return response.json();
      })
      .then((data) => {
        if (active) setStatus(data);
      })
      .catch((error: unknown) => {
        if (active) message.error(error instanceof Error ? error.message : 'Could not load demo account status');
      })
      .finally(() => {
        if (active) setStatusLoading(false);
      });
    return () => {
      active = false;
    };
  }, []);

  const loadStatus = async () => {
    setStatusLoading(true);
    try {
      const response = await fetch('/api/admin/demo-account');
      if (!response.ok) throw await readError(response);
      setStatus(await response.json());
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not load demo account status');
    } finally {
      setStatusLoading(false);
    }
  };

  const createOrRotate = async () => {
    setLoading(true);
    try {
      const response = await fetch('/api/admin/demo-account', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({}),
      });
      if (!response.ok) throw await readError(response);
      const data = await response.json();
      setCredentials({ email: data.email, password: data.password });
      await loadStatus();
      message.success(status?.enabled ? 'Demo password rotated' : 'Demo account created');
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not create demo account');
    } finally {
      setLoading(false);
    }
  };

  const confirmCreateOrRotate = () => {
    Modal.confirm({
      title: status?.enabled ? 'Rotate the shared demo password?' : 'Create the shared demo account?',
      content: status?.enabled
        ? 'The old password stops working. Existing demo sessions will be revoked. The new password will be shown once.'
        : 'A new shared login will be created. Copy the generated password immediately; it cannot be retrieved later.',
      okText: status?.enabled ? 'Rotate password' : 'Create account',
      onOk: createOrRotate,
    });
  };

  const copyPassword = async () => {
    if (!credentials) return;
    try {
      await navigator.clipboard.writeText(credentials.password);
      message.success('Demo password copied');
    } catch {
      message.error('Could not access clipboard; copy the password manually');
    }
  };

  return (
    <>
      <Card
        title={<Space><KeyOutlined /><span>Shared Demo Account</span></Space>}
        extra={<Button icon={<ReloadOutlined />} loading={statusLoading} onClick={() => void loadStatus()}>Refresh</Button>}
      >
        <Space direction="vertical" style={{ width: '100%' }}>
          <Alert
            type="warning"
            showIcon
            message="Demo users share one login and one daily chatbot quota."
            description="They see synthetic demo data only. Project entries are not deployed, the machine is simulated, and real terminal, machine, secrets, and admin controls are blocked."
          />
          <Space wrap>
            <Tag color={status?.enabled ? 'green' : 'default'}>{status?.enabled ? 'Enabled' : 'Not created'}</Tag>
            <Text>{status?.email || 'demo@demo.invalid'}</Text>
            <Text type="secondary">
              Projects: {status?.projectCount ?? 0}/{status?.projectLimit ?? 2}
            </Text>
            <Text type="secondary">
              Chat: {status?.messagesUsed ?? 0}/{status?.dailyChatLimit ?? 10} today
            </Text>
          </Space>
          {status && !status.chatbotAvailable && (
            <Alert type="error" showIcon message="The chatbot has no configured provider key. Configure it in Secret Manager before sharing this account." />
          )}
          <Button type="primary" loading={loading} disabled={!status || statusLoading} onClick={confirmCreateOrRotate}>
            {status?.enabled ? 'Rotate shared password' : 'Create demo account'}
          </Button>
        </Space>
      </Card>

      <Modal
        title="Demo login credentials"
        open={Boolean(credentials)}
        onCancel={() => setCredentials(null)}
        footer={[
          <Button key="copy" type="primary" icon={<CopyOutlined />} onClick={() => void copyPassword()}>
            Copy password
          </Button>,
          <Button key="close" onClick={() => setCredentials(null)}>Close</Button>,
        ]}
      >
        <Alert
          type="warning"
          showIcon
          message="The password is displayed only once."
          description="Anyone with this shared password can use the demo account. Do not reuse it for another service."
        />
        <Space direction="vertical" style={{ width: '100%', marginTop: 16 }}>
          <Text>Email</Text>
          <Input readOnly value={credentials?.email || ''} />
          <Text>Password</Text>
          <Input.Password readOnly autoComplete="off" value={credentials?.password || ''} visibilityToggle />
          <Text type="secondary">The demo is limited to 2 sample project records and 10 chatbot messages per UTC day.</Text>
        </Space>
      </Modal>
    </>
  );
};
