import React, { useEffect, useState } from 'react';
import { fetchWithCache, getCached, invalidateCache } from './cache';
import {
  Layout,
  Menu,
  Card,
  Row,
  Col,
  Statistic,
  Table,
  Tag,
  Button,
  Space,
  Modal,
  Form,
  Input,
  Typography,
  message,
  Progress,
  ConfigProvider,
  theme,
  Spin,
} from 'antd';
import {
  DashboardOutlined,
  ProjectOutlined,
  GlobalOutlined,
  RobotOutlined,
  SafetyOutlined,
  LogoutOutlined,
  PlusOutlined,
  RocketOutlined,
  ReloadOutlined,
  StopOutlined,
} from '@ant-design/icons';

const { Header, Sider, Content } = Layout;
const { Title, Text } = Typography;

interface Project {
  id: string;
  name: string;
  repo_url?: string;
  branch?: string;
  domain?: string;
  status?: string;
  port?: number;
}

interface Metrics {
  cpu_percent?: number;
  memory_percent?: number;
  disk_percent?: number;
  uptime?: string;
}

const App: React.FC = () => {
  const [authChecked, setAuthChecked] = useState(false);
  const [authenticated, setAuthenticated] = useState(false);
  const [activeKey, setActiveKey] = useState('overview');
  const [projects, setProjects] = useState<Project[]>([]);
  const [metrics, setMetrics] = useState<Metrics>({});
  const [loading, setLoading] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [aiPrompt, setAiPrompt] = useState('');
  const [aiReply, setAiReply] = useState('');
  const [aiLoading, setAiLoading] = useState(false);
  const [loginForm] = Form.useForm();
  const [createForm] = Form.useForm();

  const checkAuth = async () => {
    try {
      const res = await fetch('/api/auth/me');
      if (res.ok) {
        setAuthenticated(true);
        fetchDashboardData();
      } else {
        setAuthenticated(false);
      }
    } catch {
      setAuthenticated(false);
    } finally {
      setAuthChecked(true);
    }
  };

  const fetchDashboardData = async (force = false) => {
    const cachedProj = getCached<any>('projects');
    const cachedMet = getCached<any>('metrics');
    if (cachedProj) setProjects(Array.isArray(cachedProj) ? cachedProj : cachedProj.projects || []);
    if (cachedMet) setMetrics(cachedMet);
    if (!cachedProj && !cachedMet) setLoading(true);
    try {
      const ttl = force ? 0 : 15000;
      const [data, m] = await Promise.all([
        fetchWithCache<any>('projects', '/api/projects', ttl),
        fetchWithCache<any>('metrics', '/api/metrics', ttl),
      ]);
      setProjects(Array.isArray(data) ? data : data.projects || []);
      setMetrics(m);
    } catch {
      if (!cachedProj) message.error('Failed to load dashboard data');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    checkAuth();
  }, []);

  const handleLogin = async (values: { username: string; password: string }) => {
    try {
      const res = await fetch('/api/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(values),
      });
      if (res.ok) {
        message.success('Signed in');
        setAuthenticated(true);
        fetchDashboardData();
      } else {
        message.error('Invalid credentials');
      }
    } catch {
      message.error('Login request failed');
    }
  };

  const handleLogout = async () => {
    await fetch('/api/auth/logout', { method: 'POST' });
    invalidateCache();
    setAuthenticated(false);
  };

  const handleProjectAction = async (id: string, action: string) => {
    try {
      const res = await fetch('/api/projects/action', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id, action }),
      });
      if (res.ok) {
        message.success(`Action "${action}" triggered`);
        fetchDashboardData();
      } else {
        message.error(`Failed to ${action} project`);
      }
    } catch {
      message.error('Action request failed');
    }
  };

  const handleCreateProject = async (values: { name: string; repo_url: string; branch: string; domain: string }) => {
    try {
      const res = await fetch('/api/projects', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(values),
      });
      if (res.ok) {
        message.success('Project created');
        setCreateOpen(false);
        createForm.resetFields();
        fetchDashboardData();
      } else {
        message.error('Failed to create project');
      }
    } catch {
      message.error('Create project failed');
    }
  };

  const handleAiChat = async () => {
    if (!aiPrompt.trim()) return;
    setAiLoading(true);
    try {
      const res = await fetch('/api/ai/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: aiPrompt }),
      });
      const data = await res.json();
      setAiReply(data.reply || data.response || JSON.stringify(data));
    } catch {
      message.error('AI request failed');
    } finally {
      setAiLoading(false);
    }
  };

  if (!authChecked) {
    return (
      <div style={{ display: 'flex', justifyContent: 'center', alignItems: 'center', height: '100vh' }}>
        <Spin size="large" />
      </div>
    );
  }

  if (!authenticated) {
    return (
      <ConfigProvider theme={{ algorithm: theme.darkAlgorithm }}>
        <Layout style={{ minHeight: '100vh', justifyContent: 'center', alignItems: 'center' }}>
          <Card title="NanoVercel Sign In" style={{ width: 380 }}>
            <Form form={loginForm} layout="vertical" onFinish={handleLogin}>
              <Form.Item name="username" label="Username" rules={[{ required: true }]}>
                <Input placeholder="admin" />
              </Form.Item>
              <Form.Item name="password" label="Password" rules={[{ required: true }]}>
                <Input.Password placeholder="Password" />
              </Form.Item>
              <Button type="primary" htmlType="submit" block>
                Sign In
              </Button>
            </Form>
          </Card>
        </Layout>
      </ConfigProvider>
    );
  }

  const projectColumns = [
    { title: 'Name', dataIndex: 'name', key: 'name' },
    { title: 'Domain', dataIndex: 'domain', key: 'domain', render: (d: string) => d || '-' },
    { title: 'Branch', dataIndex: 'branch', key: 'branch', render: (b: string) => <Tag>{b || 'main'}</Tag> },
    {
      title: 'Status',
      dataIndex: 'status',
      key: 'status',
      render: (s: string) => (
        <Tag color={s === 'running' ? 'green' : s === 'failed' ? 'red' : 'blue'}>
          {s || 'unknown'}
        </Tag>
      ),
    },
    {
      title: 'Actions',
      key: 'actions',
      render: (_: unknown, record: Project) => (
        <Space>
          <Button size="small" icon={<RocketOutlined />} onClick={() => handleProjectAction(record.id, 'deploy')}>
            Deploy
          </Button>
          <Button size="small" icon={<ReloadOutlined />} onClick={() => handleProjectAction(record.id, 'restart')}>
            Restart
          </Button>
          <Button size="small" danger icon={<StopOutlined />} onClick={() => handleProjectAction(record.id, 'stop')}>
            Stop
          </Button>
        </Space>
      ),
    },
  ];

  return (
    <ConfigProvider theme={{ algorithm: theme.darkAlgorithm }}>
      <Layout style={{ minHeight: '100vh' }}>
        <Sider breakpoint="lg" collapsedWidth="0">
          <div style={{ padding: '16px', textAlign: 'center' }}>
            <Title level={4} style={{ color: '#fff', margin: 0 }}>
              NanoVercel
            </Title>
          </div>
          <Menu
            theme="dark"
            mode="inline"
            selectedKeys={[activeKey]}
            onClick={(e) => setActiveKey(e.key)}
            items={[
              { key: 'overview', icon: <DashboardOutlined />, label: 'Overview' },
              { key: 'projects', icon: <ProjectOutlined />, label: 'Projects' },
              { key: 'domains', icon: <GlobalOutlined />, label: 'Domains' },
              { key: 'ai', icon: <RobotOutlined />, label: 'AI Assistant' },
              { key: 'security', icon: <SafetyOutlined />, label: 'Security' },
            ]}
          />
        </Sider>
        <Layout>
          <Header style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '0 24px' }}>
            <Text strong style={{ fontSize: 16 }}>
              {activeKey.toUpperCase()}
            </Text>
            <Space>
              <Button icon={<ReloadOutlined />} onClick={fetchDashboardData} loading={loading}>
                Refresh
              </Button>
              <Button icon={<LogoutOutlined />} onClick={handleLogout}>
                Logout
              </Button>
            </Space>
          </Header>
          <Content style={{ margin: '24px' }}>
            {activeKey === 'overview' && (
              <Row gutter={[16, 16]}>
                <Col xs={24} sm={8}>
                  <Card>
                    <Statistic title="Projects" value={projects.length} />
                  </Card>
                </Col>
                <Col xs={24} sm={8}>
                  <Card>
                    <Statistic title="CPU Usage" value={metrics.cpu_percent ?? 0} suffix="%" />
                    <Progress percent={Math.round(metrics.cpu_percent ?? 0)} showInfo={false} />
                  </Card>
                </Col>
                <Col xs={24} sm={8}>
                  <Card>
                    <Statistic title="Memory Usage" value={metrics.memory_percent ?? 0} suffix="%" />
                    <Progress percent={Math.round(metrics.memory_percent ?? 0)} showInfo={false} />
                  </Card>
                </Col>
              </Row>
            )}

            {activeKey === 'projects' && (
              <Card
                title="Projects"
                extra={
                  <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}>
                    New Project
                  </Button>
                }
              >
                <Table rowKey="id" dataSource={projects} columns={projectColumns} loading={loading} />
              </Card>
            )}

            {activeKey === 'domains' && (
              <Card title="Domains & Cloudflare Tunnel">
                <Text type="secondary">Manage custom domains, auto-DNS, and Cloudflare Tunnels via /api/domains/*.</Text>
              </Card>
            )}

            {activeKey === 'ai' && (
              <Card title="NanoVercel AI Assistant">
                <Space.Compact style={{ width: '100%', marginBottom: 16 }}>
                  <Input
                    value={aiPrompt}
                    onChange={(e) => setAiPrompt(e.target.value)}
                    placeholder="Ask NanoVercel AI about deployments, logs, or troubleshooting..."
                    onPressEnter={handleAiChat}
                  />
                  <Button type="primary" onClick={handleAiChat} loading={aiLoading}>
                    Send
                  </Button>
                </Space.Compact>
                {aiReply && (
                  <Card size="small">
                    <pre style={{ whiteSpace: 'pre-wrap', margin: 0 }}>{aiReply}</pre>
                  </Card>
                )}
              </Card>
            )}

            {activeKey === 'security' && (
              <Card title="Security & Firewall">
                <Text type="secondary">Configure IP blocks, rate limits, and Cloudflare proxy settings via /api/security.</Text>
              </Card>
            )}
          </Content>
        </Layout>
      </Layout>

      <Modal
        title="Create Project"
        open={createOpen}
        onCancel={() => setCreateOpen(false)}
        onOk={() => createForm.submit()}
      >
        <Form form={createForm} layout="vertical" onFinish={handleCreateProject}>
          <Form.Item name="name" label="Project Name" rules={[{ required: true }]}>
            <Input placeholder="my-app" />
          </Form.Item>
          <Form.Item name="repo_url" label="Git Repository URL" rules={[{ required: true }]}>
            <Input placeholder="https://github.com/user/repo.git" />
          </Form.Item>
          <Form.Item name="branch" label="Branch" initialValue="main">
            <Input />
          </Form.Item>
          <Form.Item name="domain" label="Domain">
            <Input placeholder="app.example.com" />
          </Form.Item>
        </Form>
      </Modal>
    </ConfigProvider>
  );
};

export default App;
