import React, { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Col,
  Empty,
  Form,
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
  KeyOutlined,
  PlusOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SyncOutlined,
} from '@ant-design/icons';
import type {
  AdminSecretIntegration,
  AdminSecretMachine,
  AdminSecretProject,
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
  const [loadFailed, setLoadFailed] = useState(false);
  const [busy, setBusy] = useState('');
  const [projectValues, setProjectValues] = useState<Record<string, string>>({});
  const [integrationValues, setIntegrationValues] = useState<Record<string, string>>({});
  const [addingProject, setAddingProject] = useState<AdminSecretProject | null>(null);
  const [oneTimeToken, setOneTimeToken] = useState('');
  const [oneTimeMachineName, setOneTimeMachineName] = useState('');
  const [form] = Form.useForm<{ key: string; value: string }>();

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

  const saveProjectSecret = async (projectId: string, key: string, value: string): Promise<boolean> => {
    const requestId = `project:${projectId}:${key}`;
    setBusy(requestId);
    try {
      const response = await fetch('/api/admin/secrets/project-env', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ projectId, key, value }),
      });
      if (!response.ok) throw await errorFromResponse(response, 'Could not save project secret');
      message.success(`${key} saved`);
      setProjectValues((current) => ({ ...current, [requestId]: '' }));
      await loadCatalog();
      return true;
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not save project secret');
      return false;
    } finally {
      setBusy('');
    }
  };

  const deleteProjectSecret = async (projectId: string, key: string) => {
    const requestId = `project:${projectId}:${key}`;
    setBusy(requestId);
    try {
      const response = await fetch('/api/admin/secrets/project-env', {
        method: 'DELETE',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ projectId, key }),
      });
      if (!response.ok) throw await errorFromResponse(response, 'Could not delete project secret');
      message.success(`${key} deleted`);
      setProjectValues((current) => {
        const next = { ...current };
        delete next[requestId];
        return next;
      });
      await loadCatalog();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not delete project secret');
    } finally {
      setBusy('');
    }
  };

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

  const addProjectSecret = async (values: { key: string; value: string }) => {
    if (!addingProject) return;
    const saved = await saveProjectSecret(addingProject.id, values.key, values.value);
    if (saved) {
      setAddingProject(null);
      form.resetFields();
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

  const projects = catalog?.projects || [];
  const integrations = catalog?.integrations || [];
  const machines = catalog?.machines || [];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Alert
        type="warning"
        showIcon
        message="Existing secret values are never returned or displayed."
        description="Replace or delete stored values here. Host/systemd environment secrets are managed on the server and are intentionally not editable in this dashboard."
      />

      <Card
        title={
          <Space>
            <KeyOutlined style={{ color: '#a78bfa' }} />
            <span>Project Environment Secrets</span>
            <Tag>{projects.reduce((count, project) => count + project.keys.length, 0)}</Tag>
          </Space>
        }
        extra={
          <Button icon={<ReloadOutlined />} onClick={() => void loadCatalog()}>
            Refresh
          </Button>
        }
      >
        {projects.length === 0 ? (
          <Empty description="No projects found" />
        ) : (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {projects.map((project) => (
              <Card
                key={project.id}
                size="small"
                title={
                  <Space wrap>
                    <Text strong>{project.name}</Text>
                    <Text type="secondary">{project.id}</Text>
                    <Tag color="purple">{project.workspaceName}</Tag>
                  </Space>
                }
              >
                {project.keys.length === 0 ? (
                  <Text type="secondary">No environment secrets stored.</Text>
                ) : (
                  <Space direction="vertical" style={{ width: '100%' }}>
                    {project.keys.map((key) => {
                      const requestId = `project:${project.id}:${key}`;
                      return (
                        <Row key={key} gutter={[8, 8]} align="middle">
                          <Col xs={24} md={6}>
                            <Text code>{key}</Text>
                          </Col>
                          <Col xs={24} md={12}>
                            <Input.Password
                              autoComplete="new-password"
                              placeholder="Stored value is hidden; enter a replacement"
                              value={projectValues[requestId] || ''}
                              onChange={(event) =>
                                setProjectValues((current) => ({ ...current, [requestId]: event.target.value }))
                              }
                            />
                          </Col>
                          <Col xs={24} md={6}>
                            <Space>
                              <Button
                                type="primary"
                                disabled={!projectValues[requestId]}
                                loading={busy === requestId}
                                onClick={() => void saveProjectSecret(project.id, key, projectValues[requestId])}
                              >
                                Replace
                              </Button>
                              <Popconfirm
                                title={`Delete ${key}?`}
                                description="The variable will be removed and the project service restarted."
                                onConfirm={() => void deleteProjectSecret(project.id, key)}
                              >
                                <Button danger icon={<DeleteOutlined />} loading={busy === requestId} />
                              </Popconfirm>
                            </Space>
                          </Col>
                        </Row>
                      );
                    })}
                  </Space>
                )}
                <Button
                  type="dashed"
                  icon={<PlusOutlined />}
                  style={{ marginTop: 12 }}
                  onClick={() => {
                    form.resetFields();
                    setAddingProject(project);
                  }}
                >
                  Add secret
                </Button>
              </Card>
            ))}
          </Space>
        )}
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

      <Modal
        title={`Add secret to ${addingProject?.name || 'project'}`}
        open={Boolean(addingProject)}
        onCancel={() => {
          setAddingProject(null);
          form.resetFields();
        }}
        onOk={() => form.submit()}
        confirmLoading={Boolean(busy)}
      >
        <Form form={form} layout="vertical" onFinish={addProjectSecret}>
          <Form.Item
            name="key"
            label="Environment variable name"
            rules={[
              { required: true, message: 'Enter a variable name' },
              { pattern: /^[A-Za-z_][A-Za-z0-9_]*$/, message: 'Use letters, digits, and underscores; do not start with a digit' },
              {
                validator: (_, value: string | undefined) =>
                  value && addingProject?.keys.includes(value.trim())
                    ? Promise.reject(new Error('This variable already exists; replace it in the list instead'))
                    : Promise.resolve(),
              },
            ]}
          >
            <Input placeholder="DATABASE_URL" autoComplete="off" />
          </Form.Item>
          <Form.Item name="value" label="Value" rules={[{ required: true, message: 'Enter a secret value' }]}>
            <Input.Password autoComplete="new-password" />
          </Form.Item>
        </Form>
      </Modal>
    </Space>
  );
};
