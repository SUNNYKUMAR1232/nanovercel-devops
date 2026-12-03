import React, { useEffect, useState } from 'react';
import { Alert, Button, Card, Col, Empty, Form, Input, Layout, Modal, Row, Select, Space, Spin, Tag, Typography, message } from 'antd';
import { DeleteOutlined, LogoutOutlined, PlusOutlined, RobotOutlined } from '@ant-design/icons';

const { Header, Content } = Layout;
const { Text, Title } = Typography;

interface DemoProject {
  id: string;
  name: string;
  stack: string;
  createdAt: string;
}

interface DemoOverview {
  projects: DemoProject[];
  machine: {
    name: string;
    provider: string;
    status: string;
    description: string;
  };
  chatbot: {
    messagesUsed: number;
    dailyLimit: number;
    resetsAt: string;
    available: boolean;
  };
}

interface DemoWorkspacePageProps {
  email: string;
  onLogout: () => void;
}

export const DemoWorkspacePage: React.FC<DemoWorkspacePageProps> = ({ email, onLogout }) => {
  const [overview, setOverview] = useState<DemoOverview | null>(null);
  const [loadError, setLoadError] = useState(false);
  const [loading, setLoading] = useState(true);
  const [projectModalOpen, setProjectModalOpen] = useState(false);
  const [savingProject, setSavingProject] = useState(false);
  const [prompt, setPrompt] = useState('');
  const [sending, setSending] = useState(false);
  const [messages, setMessages] = useState<Array<{ role: 'user' | 'assistant'; content: string }>>([]);
  const [form] = Form.useForm<{ name: string; stack: string }>();

  const loadOverview = async () => {
    setLoading(true);
    try {
      const response = await fetch('/api/demo/overview');
      const data = await response.json();
      if (!response.ok) throw new Error(data.error || 'Could not load demo workspace');
      setOverview(data);
      setLoadError(false);
    } catch (error) {
      setLoadError(true);
      message.error(error instanceof Error ? error.message : 'Could not load demo workspace');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    let active = true;
    fetch('/api/demo/overview')
      .then(async (response) => {
        const data = await response.json();
        if (!response.ok) throw new Error(data.error || 'Could not load demo workspace');
        return data as DemoOverview;
      })
      .then((data) => {
        if (active) {
          setOverview(data);
          setLoadError(false);
        }
      })
      .catch((error: unknown) => {
        if (active) {
          setLoadError(true);
          message.error(error instanceof Error ? error.message : 'Could not load demo workspace');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, []);

  const createProject = async (values: { name: string; stack: string }) => {
    setSavingProject(true);
    try {
      const response = await fetch('/api/demo/projects', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(values),
      });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error || 'Could not add demo project');
      message.success('Demo project record added; no code was deployed');
      setProjectModalOpen(false);
      form.resetFields();
      await loadOverview();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not add demo project');
    } finally {
      setSavingProject(false);
    }
  };

  const deleteProject = async (project: DemoProject) => {
    try {
      const response = await fetch(`/api/demo/projects?id=${encodeURIComponent(project.id)}`, { method: 'DELETE' });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error || 'Could not remove demo project');
      message.success('Demo project record removed');
      await loadOverview();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Could not remove demo project');
    }
  };

  const sendMessage = async () => {
    const text = prompt.trim();
    if (!text || sending) return;
    setMessages((current) => [...current, { role: 'user', content: text }]);
    setPrompt('');
    setSending(true);
    try {
      const response = await fetch('/api/demo/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt: text }),
      });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error || 'Demo chatbot request failed');
      setMessages((current) => [...current, { role: 'assistant', content: data.answer || '' }]);
      await loadOverview();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Demo chatbot request failed');
      await loadOverview();
    } finally {
      setSending(false);
    }
  };

  if (!overview && loading) return <div style={{ minHeight: '100vh', display: 'grid', placeItems: 'center' }}><Spin size="large" /></div>;
  if (!overview && loadError) {
    return (
      <div style={{ maxWidth: 620, margin: '100px auto', padding: 16 }}>
        <Alert type="error" showIcon message="Could not load demo workspace" action={<Button onClick={() => void loadOverview()}>Retry</Button>} />
      </div>
    );
  }
  if (!overview) return null;

  const chatAtLimit = overview.chatbot.messagesUsed >= overview.chatbot.dailyLimit;
  return (
    <Layout style={{ minHeight: '100vh', background: 'var(--nv-bg-deep)' }}>
      <Header style={{ background: 'var(--nv-glass)', borderBottom: '1px solid var(--nv-glass-border)', display: 'flex', justifyContent: 'space-between', alignItems: 'center', paddingInline: 24 }}>
        <Space>
          <Title level={4} style={{ color: '#fff', margin: 0 }}>NanoVercel Demo</Title>
          <Tag color="blue">Shared limited account</Tag>
        </Space>
        <Space>
          <Text type="secondary">{email}</Text>
          <Button icon={<LogoutOutlined />} onClick={onLogout}>Sign out</Button>
        </Space>
      </Header>
      <Content style={{ width: '100%', maxWidth: 1120, margin: '0 auto', padding: 24 }}>
        <Space direction="vertical" size="large" style={{ width: '100%' }}>
          <Alert
            type="warning"
            showIcon
            message="This is a simulated demo workspace."
            description="Projects are sample records only. No code is built or deployed, and the sample machine is not connected to any server. All demo users share the same 10-message daily chatbot quota. Chat prompts go to the configured AI provider; do not enter personal or confidential information."
          />
          <Row gutter={[16, 16]}>
            <Col xs={24} lg={14}>
              <Card
                title={<Space><span>Demo Projects</span><Tag>{overview.projects.length} / 2</Tag></Space>}
                extra={
                  <Button
                    type="primary"
                    icon={<PlusOutlined />}
                    disabled={overview.projects.length >= 2}
                    onClick={() => setProjectModalOpen(true)}
                  >
                    Add project
                  </Button>
                }
              >
                {overview.projects.length === 0 ? (
                  <Empty description="No demo project records yet" />
                ) : (
                  <Space direction="vertical" style={{ width: '100%' }}>
                    {overview.projects.map((project) => (
                      <Card key={project.id} size="small">
                        <Row align="middle" justify="space-between" gutter={[8, 8]}>
                          <Col>
                            <Space direction="vertical" size={0}>
                              <Text strong>{project.name}</Text>
                              <Text type="secondary">{project.stack} · sample record only</Text>
                            </Space>
                          </Col>
                          <Col>
                            <Button danger icon={<DeleteOutlined />} onClick={() => void deleteProject(project)}>Remove</Button>
                          </Col>
                        </Row>
                      </Card>
                    ))}
                  </Space>
                )}
              </Card>
            </Col>
            <Col xs={24} lg={10}>
              <Card title="Demo Machine">
                <Space direction="vertical">
                  <Space>
                    <Text strong>{overview.machine.name}</Text>
                    <Tag color="gold">{overview.machine.status}</Tag>
                  </Space>
                  <Text type="secondary">{overview.machine.description}</Text>
                </Space>
              </Card>
            </Col>
          </Row>
          <Card
            title={<Space><RobotOutlined /><span>Demo Chatbot</span><Tag color={chatAtLimit ? 'red' : 'blue'}>{overview.chatbot.messagesUsed} / {overview.chatbot.dailyLimit} today</Tag></Space>}
            extra={<Text type="secondary">Resets {new Date(overview.chatbot.resetsAt).toLocaleString()}</Text>}
          >
            <Space direction="vertical" style={{ width: '100%' }}>
              <div style={{ minHeight: 140, maxHeight: 320, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 8 }}>
                {messages.length === 0 ? (
                  <Text type="secondary">Ask a general question about the NanoVercel demo. The assistant cannot inspect or operate live services.</Text>
                ) : messages.map((entry, index) => (
                  <Card key={`${entry.role}-${index}`} size="small" style={{ alignSelf: entry.role === 'user' ? 'flex-end' : 'flex-start', maxWidth: '90%' }}>
                    <Text strong>{entry.role === 'user' ? 'You' : 'Demo Assistant'}: </Text>
                    <Text>{entry.content}</Text>
                  </Card>
                ))}
              </div>
              {!overview.chatbot.available && (
                <Alert type="warning" showIcon message="The demo chatbot is temporarily unavailable." />
              )}
              <Input.TextArea
                value={prompt}
                onChange={(event) => setPrompt(event.target.value)}
                placeholder={chatAtLimit ? 'Daily demo limit reached' : 'Ask a question (up to 2,000 characters)'}
                maxLength={2000}
                autoSize={{ minRows: 2, maxRows: 5 }}
                disabled={!overview.chatbot.available || chatAtLimit || sending}
                onPressEnter={(event) => {
                  if (!event.shiftKey) {
                    event.preventDefault();
                    void sendMessage();
                  }
                }}
              />
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <Text type="secondary">{prompt.length} / 2,000</Text>
                <Button type="primary" loading={sending} disabled={!overview.chatbot.available || !prompt.trim() || chatAtLimit} onClick={() => void sendMessage()}>Send</Button>
              </div>
            </Space>
          </Card>
        </Space>
      </Content>
      <Modal
        title="Add a demo project record"
        open={projectModalOpen}
        confirmLoading={savingProject}
        onCancel={() => {
          setProjectModalOpen(false);
          form.resetFields();
        }}
        onOk={() => form.submit()}
      >
        <Alert type="info" showIcon message="This creates a sample record only; it will not clone a repository or run code." style={{ marginBottom: 16 }} />
        <Form form={form} layout="vertical" onFinish={createProject} initialValues={{ stack: 'node' }}>
          <Form.Item name="name" label="Project name" rules={[{ required: true, whitespace: true, max: 80 }]}>
            <Input maxLength={80} autoComplete="off" />
          </Form.Item>
          <Form.Item name="stack" label="Example stack" rules={[{ required: true }]}>
            <Select options={[
              { value: 'nextjs-standalone', label: 'Next.js' },
              { value: 'node', label: 'Node.js' },
              { value: 'python', label: 'Python' },
              { value: 'go', label: 'Go' },
              { value: 'frontend-static', label: 'Static frontend' },
            ]} />
          </Form.Item>
        </Form>
      </Modal>
    </Layout>
  );
};
