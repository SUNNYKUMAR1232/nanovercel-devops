import React, { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Col,
  Empty,
  Input,
  Modal,
  Popconfirm,
  Row,
  Space,
  Spin,
  Tag,
  Typography,
  message,
} from 'antd';
import {
  CopyOutlined,
  DeleteOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SyncOutlined,
} from '@ant-design/icons';
import type {
  AdminSecretIntegration,
  AdminSecretMachine,
  AdminSecretsPayload,
} from '../types';

const { Text } = Typography;

const errorFromResponse = async (response: Response, fallback: string) => {
  const data = await response.json().catch(() => ({}));
  return new Error(data.error || fallback);
};

const fetchSecretCatalog = async (): Promise<AdminSecretsPayload> => {
  const response = await fetch('/api/admin/secrets');
  if (!response.ok) throw await errorFromResponse(response, 'Could not load secrets');
  return response.json();
};

export const SecretManagerPage: React.FC = () => {
  const [catalog, setCatalog] = useState<AdminSecretsPayload | null>(null);
  const [centralKey, setCentralKey] = useState('');
  const [unlocked, setUnlocked] = useState(false);
  const [revealedSecrets, setRevealedSecrets] = useState<Record<string, string>>({});
  const [loadFailed, setLoadFailed] = useState(false);
  const [busy, setBusy] = useState('');
  const [integrationValues, setIntegrationValues] = useState<Record<string, string>>({});
  const [oneTimeToken, setOneTimeToken] = useState('');
  const [oneTimeMachineName, setOneTimeMachineName] = useState('');

  const loadCatalog = useCallback(async () => {
    try {
      setCatalog(await fetchSecretCatalog());
      setLoadFailed(false);
    } catch (error) {
      setLoadFailed(true);
      message.error(error instanceof Error ? error.message : 'Could not load secrets');
    }
  }, []);

  useEffect(() => {
    let active = true;
    void fetchSecretCatalog()
      .then((data) => {
        if (active) {
          setCatalog(data);
          setLoadFailed(false);
        }
      })
      .catch((error: unknown) => {
        if (active) {
          setLoadFailed(true);
          message.error(error instanceof Error ? error.message : 'Could not load secrets');
        }
      });
    return () => {
      active = false;
    };
  }, []);

  const saveIntegrationSecret = async (integration: AdminSecretIntegration) => {
    const value = integrationValues[integration.id] || '';
    setBusy(`integration:${integration.id}`);
    try {
      const response = await fetch('/api/admin/secrets/integration', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: integration.id, value }),
      });
      if (!response.ok) throw await errorFromResponse(response, 'Could not save integration secret');
      message.success(`${integration.label} saved`);
      setIntegrationValues((current) => ({ ...current, [integration.id]: '' }));
      await loadCatalog();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not save integration secret');
    } finally {
      setBusy('');
    }
  };

  const deleteIntegrationSecret = async (integration: AdminSecretIntegration) => {
    setBusy(`integration:${integration.id}`);
    try {
      const response = await fetch(
        `/api/admin/secrets/integration?id=${encodeURIComponent(integration.id)}`,
        { method: 'DELETE' },
      );
      if (!response.ok) throw await errorFromResponse(response, 'Could not delete integration secret');
      message.success(`${integration.label} deleted`);
      setIntegrationValues((current) => {
        const next = { ...current };
        delete next[integration.id];
        return next;
      });
      await loadCatalog();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not delete integration secret');
    } finally {
      setBusy('');
    }
  };

  const rotateMachineToken = async (machine: AdminSecretMachine) => {
    setBusy(`machine:${machine.id}`);
    try {
      const response = await fetch('/api/admin/secrets/machine/rotate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ machineId: machine.id }),
      });
      if (!response.ok) throw await errorFromResponse(response, 'Could not rotate machine token');
      const result = await response.json();
      setOneTimeMachineName(result.machine || machine.name);
      setOneTimeToken(result.token || '');
      await loadCatalog();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not rotate machine token');
    } finally {
      setBusy('');
    }
  };

  const copyOneTimeToken = async () => {
    try {
      await navigator.clipboard.writeText(oneTimeToken);
      message.success('New token copied');
    } catch {
      message.error('Could not access clipboard; reveal and copy the token manually');
    }
  };

  const closeOneTimeModal = () => {
    setOneTimeToken('');
    setOneTimeMachineName('');
  };

  if (!catalog && loadFailed) {
    return (
      <Alert
        type="error"
        showIcon
        message="Could not load the Secret Manager."
        action={<Button onClick={() => void loadCatalog()}>Retry</Button>}
      />
    );
  }

  if (!catalog) {
    return <Spin size="large" />;
  }

  const integrations = catalog?.integrations || [];
  const machines = catalog?.machines || [];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Alert
        type="warning"
        showIcon
        message="Existing secret values are never returned or displayed."
        description="Project environment secrets are managed in project settings and are not listed here. Replace or delete platform integration values here; host/systemd environment secrets must be changed on the server."
        action={
          <Button icon={<ReloadOutlined />} onClick={() => void loadCatalog()}>
            Refresh
          </Button>
        }
      />

      <Card size="small" title="Central Secret Key">
        <Space wrap>
          <Input.Password
            placeholder="Enter central secret key to view all secrets"
            value={centralKey}
            onChange={(e) => setCentralKey(e.target.value)}
            style={{ width: 280 }}
          />
          <Button
            type="primary"
            onClick={async () => {
              if (unlocked) {
                setUnlocked(false);
                setRevealedSecrets({});
                message.success('Secrets locked');
                return;
              }
              if (!centralKey.trim()) {
                message.warning('Enter a central secret key');
                return;
              }
              try {
                const res = await fetch('/api/admin/secrets/unlock', {
                  method: 'POST',
                  headers: { 'Content-Type': 'application/json' },
                  body: JSON.stringify({ key: centralKey.trim() }),
                });
                const data = await res.json().catch(() => ({}));
                if (res.ok && data.unlocked) {
                  setUnlocked(true);
                  setRevealedSecrets(data.secrets || {});
                  message.success('Secrets unlocked');
                } else {
                  message.error(data.error || 'Invalid central secret key');
                }
              } catch {
                message.error('Failed to unlock secrets');
              }
            }}
          >
            {unlocked ? 'Lock Secrets' : 'Unlock & Show All'}
          </Button>
        </Space>
        {unlocked && (
          <Space direction="vertical" size={4} style={{ width: '100%', marginTop: 12 }}>
            {Object.entries(revealedSecrets).map(([k, v]) => (
              <Text key={k}>
                <strong>{k}:</strong> <Text copyable>{v || '(empty)'}</Text>
              </Text>
            ))}
          </Space>
        )}
      </Card>

      <Card
        title="PostgreSQL Local Connection"
        extra={
          <Button
            size="small"
            type="primary"
            onClick={() => {
              navigator.clipboard?.writeText('postgresql://postgres@127.0.0.1:5432/postgres');
              message.success('PostgreSQL URL copied');
            }}
          >
            Copy URL
          </Button>
        }
      >
        <Space direction="vertical" size={4} style={{ width: '100%' }}>
          <Text><strong>Host:</strong> <code>127.0.0.1</code> · <strong>Port:</strong> <code>5432</code> · <strong>Username:</strong> <code>postgres</code></Text>
          <Text><strong>Connection URL:</strong> <code>postgresql://postgres@127.0.0.1:5432/postgres</code></Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            Set <code>DATABASE_URL</code> in any project&apos;s Settings to connect to this database.
          </Text>
        </Space>
      </Card>

      <Card
        title={
          <Space>
            <SafetyCertificateOutlined style={{ color: '#60a5fa' }} />
            <span>Platform Integrations</span>
          </Space>
        }
      >
        <Row gutter={[16, 16]}>
          {integrations.map((integration) => (
            <Col xs={24} lg={12} key={integration.id}>
              <Card size="small" title={integration.label}>
                <Space direction="vertical" style={{ width: '100%' }}>
                  <Tag color={integration.configured ? 'green' : 'default'}>
                    {integration.configured ? 'Configured' : 'Not configured'}
                  </Tag>
                  {integration.managedExternally ? (
                    <Text type="secondary">This value is managed by the host environment and is read-only here.</Text>
                  ) : (
                    <>
                      <Input.Password
                        autoComplete="new-password"
                        placeholder={
                          integration.configured
                            ? 'Stored value is hidden; enter a replacement'
                            : 'Enter a value'
                        }
                        value={integrationValues[integration.id] || ''}
                        onChange={(event) =>
                          setIntegrationValues((current) => ({
                            ...current,
                            [integration.id]: event.target.value,
                          }))
                        }
                      />
                      <Space>
                        <Button
                          type="primary"
                          disabled={!integrationValues[integration.id]}
                          loading={busy === `integration:${integration.id}`}
                          onClick={() => void saveIntegrationSecret(integration)}
                        >
                          {integration.configured ? 'Replace' : 'Save'}
                        </Button>
                        {integration.configured && (
                          <Popconfirm
                            title={`Delete ${integration.label}?`}
                            onConfirm={() => void deleteIntegrationSecret(integration)}
                          >
                            <Button
                              danger
                              icon={<DeleteOutlined />}
                              loading={busy === `integration:${integration.id}`}
                            >
                              Delete
                            </Button>
                          </Popconfirm>
                        )}
                      </Space>
                    </>
                  )}
                </Space>
              </Card>
            </Col>
          ))}
        </Row>
      </Card>

      <Card
        title={
          <Space>
            <SyncOutlined style={{ color: '#fbbf24' }} />
            <span>Machine Agent Tokens</span>
            <Tag>{machines.length}</Tag>
          </Space>
        }
      >
        {machines.length === 0 ? (
          <Empty description="No machines registered" />
        ) : (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {machines.map((machine) => (
              <Row key={machine.id} gutter={[8, 8]} align="middle">
                <Col xs={24} md={14}>
                  <Space wrap>
                    <Text strong>{machine.name}</Text>
                    <Text type="secondary">{machine.workspaceName}</Text>
                    <Tag>{machine.provider.toUpperCase()}</Tag>
                    <Tag color={machine.status === 'connected' ? 'green' : 'gold'}>{machine.status}</Tag>
                    <Tag color={machine.tokenSet ? 'blue' : 'default'}>
                      {machine.tokenSet ? 'Token set' : 'No token'}
                    </Tag>
                  </Space>
                </Col>
                <Col xs={24} md={10}>
                  <Button
                    danger={machine.tokenSet}
                    icon={<SyncOutlined />}
                    loading={busy === `machine:${machine.id}`}
                    onClick={() =>
                      Modal.confirm({
                        title: `${machine.tokenSet ? 'Rotate' : 'Generate'} token for ${machine.name}?`,
                        content: 'The current agent token will stop working. The new token is shown once.',
                        okText: machine.tokenSet ? 'Rotate token' : 'Generate token',
                        okButtonProps: { danger: machine.tokenSet },
                        onOk: () => rotateMachineToken(machine),
                      })
                    }
                  >
                    {machine.tokenSet ? 'Rotate token' : 'Generate token'}
                  </Button>
                </Col>
              </Row>
            ))}
          </Space>
        )}
      </Card>

      <Modal
        title={`New token for ${oneTimeMachineName}`}
        open={Boolean(oneTimeToken)}
        onCancel={closeOneTimeModal}
        footer={[
          <Button key="copy" type="primary" icon={<CopyOutlined />} onClick={() => void copyOneTimeToken()}>
            Copy token
          </Button>,
          <Button key="close" onClick={closeOneTimeModal}>
            Close
          </Button>,
        ]}
      >
        <Alert
          type="warning"
          showIcon
          message="The previous token is now invalid."
          description="The new token is only shown once. Save it securely. NanoVercel does not currently provide a safe machine-agent installer; do not run the control-plane installer on this machine."
        />
        <Input.Password
          readOnly
          autoComplete="off"
          value={oneTimeToken}
          style={{ marginTop: 16 }}
          visibilityToggle
        />
      </Modal>

    </Space>
  );
};
