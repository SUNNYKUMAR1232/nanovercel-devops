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
  Empty,
  Popconfirm,
  Drawer,
  Alert,
  Badge,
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
  FileTextOutlined,
  SearchOutlined,
  SendOutlined,
  LinkOutlined,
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

interface ChatMessage {
  role: 'user' | 'assistant';
  text: string;
}

const QUICK_PROMPTS = [
  'Check server health and resource usage',
  'Why might a deployment fail?',
  'How do I connect a custom domain?',
];

const App: React.FC = () => {
  const [authChecked, setAuthChecked] = useState(false);
  const [authenticated, setAuthenticated] = useState(false);
  const [activeKey, setActiveKey] = useState('overview');
  const [projects, setProjects] = useState<Project[]>([]);
  const [metrics, setMetrics] = useState<Metrics>({});
  const [loading, setLoading] = useState(false);
  const [searchText, setSearchText] = useState('');
  const [createOpen, setCreateOpen] = useState(false);

  // Logs drawer
  const [logsOpen, setLogsOpen] = useState(false);
  const [logsProject, setLogsProject] = useState<Project | null>(null);
  const [logsContent, setLogsContent] = useState('');
  const [logsLoading, setLogsLoading] = useState(false);

  // AI Assistant
  const [aiPrompt, setAiPrompt] = useState('');
  const [aiMessages, setAiMessages] = useState<ChatMessage[]>([]);
  const [aiLoading, setAiLoading] = useState(false);

  // Domains & Security
  const [mainDomain, setMainDomain] = useState('');
  const [domainSaving, setDomainSaving] = useState(false);
  const [blockIp, setBlockIp] = useState('');
  const [securitySaving, setSecuritySaving] = useState(false);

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

  const openProjectLogs = async (project: Project) => {
    setLogsProject(project);
    setLogsOpen(true);
    setLogsLoading(true);
    setLogsContent('');
    try {
      const res = await fetch(`/api/projects/logs?id=${encodeURIComponent(project.id)}`);
      if (res.ok) {
        const text = await res.text();
        setLogsContent(text || 'No logs available yet.');
      } else {
        setLogsContent('Failed to load logs.');
      }
    } catch {
      setLogsContent('Error fetching logs.');
    } finally {
      setLogsLoading(false);
    }
  };

  const handleAiChat = async (promptOverride?: string) => {
    const text = (promptOverride ?? aiPrompt).trim();
    if (!text) return;
    setAiMessages((prev) => [...prev, { role: 'user', text }]);
    if (!promptOverride) setAiPrompt('');
    setAiLoading(true);
    try {
      const res = await fetch('/api/ai/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: text }),
      });
      const data = await res.json();
      const reply = data.reply || data.response || JSON.stringify(data);
      setAiMessages((prev) => [...prev, { role: 'assistant', text: reply }]);
    } catch {
      message.error('AI request failed');
    } finally {
      setAiLoading(false);
    }
  };

  const handleSaveMainDomain = async () => {
    if (!mainDomain.trim()) {
      message.warning('Enter a domain name');
      return;
    }
    setDomainSaving(true);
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
      setDomainSaving(false);
    }
  };

  const handleBlockIp = async () => {
    if (!blockIp.trim()) {
      message.warning('Enter an IP address');
      return;
    }
    setSecuritySaving(true);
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
      setSecuritySaving(false);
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
        <Layout style={{ minHeight: '100vh', justifyContent: 'center', alignItems: 'center', padding: 16 }}>
          <Card style={{ width: '100%', maxWidth: 380 }}>
            <div style={{ textAlign: 'center', marginBottom: 20 }}>
              <Title level={3} style={{ margin: 0 }}>NanoVercel</Title>
              <Text type="secondary">Sign in to manage your deployments</Text>
            </div>
            <Form form={loginForm} layout="vertical" onFinish={handleLogin}>
              <Form.Item name="username" label="Username" rules={[{ required: true, message: 'Username is required' }]}>
                <Input placeholder="admin" autoFocus />
              </Form.Item>
              <Form.Item name="password" label="Password" rules={[{ required: true, message: 'Password is required' }]}>
                <Input.Password placeholder="Password" />
              </Form.Item>
              <Button type="primary" htmlType="submit" block size="large">
                Sign In
              </Button>
            </Form>
          </Card>
        </Layout>
      </ConfigProvider>
    );
  }

  const filteredProjects = projects.filter(
    (p) =>
      p.name.toLowerCase().includes(searchText.toLowerCase()) ||
      (p.domain || '').toLowerCase().includes(searchText.toLowerCase())
  );

  const runningCount = projects.filter((p) => p.status === 'running').length;

  const projectColumns = [
    {
      title: 'Project',
      dataIndex: 'name',
      key: 'name',
      render: (name: string) => <Text strong>{name}</Text>,
    },
    {
      title: 'Domain',
      dataIndex: 'domain',
      key: 'domain',
      render: (d: string) =>
        d ? (
          <a href={`https://${d}`} target="_blank" rel="noreferrer">
            <LinkOutlined /> {d}
          </a>
        ) : (
          <Text type="secondary">—</Text>
        ),
    },
    {
      title: 'Branch',
      dataIndex: 'branch',
      key: 'branch',
      render: (b: string) => <Tag>{b || 'main'}</Tag>,
    },
    {
      title: 'Status',
      dataIndex: 'status',
      key: 'status',
      render: (s: string) => {
        const color = s === 'running' ? 'green' : s === 'failed' ? 'red' : 'blue';
        return <Tag color={color}>{(s || 'unknown').toUpperCase()}</Tag>;
      },
    },
    {
      title: 'Actions',
      key: 'actions',
      render: (_: unknown, record: Project) => (
        <Space wrap>
          <Button size="small" type="primary" icon={<RocketOutlined />} onClick={() => handleProjectAction(record.id, 'deploy')}>
            Deploy
          </Button>
          <Button size="small" icon={<ReloadOutlined />} onClick={() => handleProjectAction(record.id, 'restart')}>
            Restart
          </Button>
          <Button size="small" icon={<FileTextOutlined />} onClick={() => openProjectLogs(record)}>
            Logs
          </Button>
          <Popconfirm
            title={`Stop ${record.name}?`}
            description="This will stop the running service."
            onConfirm={() => handleProjectAction(record.id, 'stop')}
            okText="Stop"
            cancelText="Cancel"
          >
            <Button size="small" danger icon={<StopOutlined />}>
              Stop
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  const pageTitles: Record<string, string> = {
    overview: 'System Overview',
    projects: 'Projects & Deployments',
    domains: 'Domains & Routing',
    ai: 'AI DevOps Assistant',
    security: 'Security & Firewall',
  };

  return (
    <ConfigProvider theme={{ algorithm: theme.darkAlgorithm }}>
      <Layout style={{ minHeight: '100vh' }}>
        <Sider breakpoint="lg" collapsedWidth="0">
          <div style={{ padding: '20px 16px', textAlign: 'center' }}>
            <Title level={4} style={{ color: '#fff', margin: 0 }}>
              NanoVercel
            </Title>
            <Text type="secondary" style={{ fontSize: 12 }}>
              DevOps Host Engine
            </Text>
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
            <Space>
              <Text strong style={{ fontSize: 16 }}>
                {pageTitles[activeKey] || 'Dashboard'}
              </Text>
              <Badge status="processing" text={`${runningCount}/${projects.length} running`} />
            </Space>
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
              <Space direction="vertical" size="large" style={{ width: '100%' }}>
                <Row gutter={[16, 16]}>
                  <Col xs={24} sm={12} lg={6}>
                    <Card>
                      <Statistic title="Total Projects" value={projects.length} />
                      <Text type="secondary">{runningCount} active</Text>
                    </Card>
                  </Col>
                  <Col xs={24} sm={12} lg={6}>
                    <Card>
                      <Statistic title="CPU Usage" value={metrics.cpu_percent ?? 0} suffix="%" />
                      <Progress percent={Math.round(metrics.cpu_percent ?? 0)} showInfo={false} />
                    </Card>
                  </Col>
                  <Col xs={24} sm={12} lg={6}>
                    <Card>
                      <Statistic title="Memory Usage" value={metrics.memory_percent ?? 0} suffix="%" />
                      <Progress percent={Math.round(metrics.memory_percent ?? 0)} showInfo={false} />
                    </Card>
                  </Col>
                  <Col xs={24} sm={12} lg={6}>
                    <Card>
                      <Statistic title="Disk Usage" value={metrics.disk_percent ?? 0} suffix="%" />
                      <Progress percent={Math.round(metrics.disk_percent ?? 0)} showInfo={false} />
                    </Card>
                  </Col>
                </Row>

                <Card title="Quick Actions">
                  <Space wrap>
                    <Button type="primary" icon={<PlusOutlined />} onClick={() => { setActiveKey('projects'); setCreateOpen(true); }}>
                      New Project
                    </Button>
                    <Button icon={<ProjectOutlined />} onClick={() => setActiveKey('projects')}>
                      Manage Projects
                    </Button>
                    <Button icon={<RobotOutlined />} onClick={() => setActiveKey('ai')}>
                      Ask AI Assistant
                    </Button>
                  </Space>
                </Card>
              </Space>
            )}

            {activeKey === 'projects' && (
              <Card
                title="Projects"
                extra={
                  <Space>
                    <Input
                      placeholder="Search projects..."
                      prefix={<SearchOutlined />}
                      value={searchText}
                      onChange={(e) => setSearchText(e.target.value)}
                      allowClear
                      style={{ width: 220 }}
                    />
                    <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}>
                      New Project
                    </Button>
                  </Space>
                }
              >
                {filteredProjects.length === 0 && !loading ? (
                  <Empty description="No projects found">
                    <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}>
                      Create your first project
                    </Button>
                  </Empty>
                ) : (
                  <Table
                    rowKey="id"
                    dataSource={filteredProjects}
                    columns={projectColumns}
                    loading={loading}
                    pagination={{ pageSize: 10 }}
                  />
                )}
              </Card>
            )}

            {activeKey === 'domains' && (
              <Card title="Primary Domain & SSL">
                <Space direction="vertical" size="middle" style={{ width: '100%', maxWidth: 480 }}>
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
                    />
                    <Button type="primary" loading={domainSaving} onClick={handleSaveMainDomain}>
                      Save Domain
                    </Button>
                  </Space.Compact>
                </Space>
              </Card>
            )}

            {activeKey === 'ai' && (
              <Card title="NanoVercel AI Assistant">
                <Space direction="vertical" size="middle" style={{ width: '100%' }}>
                  <Space wrap>
                    {QUICK_PROMPTS.map((q) => (
                      <Button key={q} size="small" onClick={() => handleAiChat(q)}>
                        {q}
                      </Button>
                    ))}
                  </Space>
                  <div style={{ maxHeight: 360, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 12 }}>
                    {aiMessages.length === 0 && (
                      <Text type="secondary">Ask anything about your deployments, logs, or server health.</Text>
                    )}
                    {aiMessages.map((m, idx) => (
                      <Card
                        key={idx}
                        size="small"
                        style={{
                          alignSelf: m.role === 'user' ? 'flex-end' : 'flex-start',
                          maxWidth: '85%',
                        }}
                      >
                        <Text strong>{m.role === 'user' ? 'You' : 'NanoVercel AI'}: </Text>
                        <pre style={{ whiteSpace: 'pre-wrap', margin: '4px 0 0' }}>{m.text}</pre>
                      </Card>
                    ))}
                  </div>
                  <Space.Compact style={{ width: '100%' }}>
                    <Input
                      value={aiPrompt}
                      onChange={(e) => setAiPrompt(e.target.value)}
                      placeholder="Ask NanoVercel AI..."
                      onPressEnter={() => handleAiChat()}
                    />
                    <Button type="primary" icon={<SendOutlined />} onClick={() => handleAiChat()} loading={aiLoading}>
                      Send
                    </Button>
                  </Space.Compact>
                </Space>
              </Card>
            )}

            {activeKey === 'security' && (
              <Card title="Firewall & IP Blocking">
                <Space direction="vertical" size="middle" style={{ width: '100%', maxWidth: 480 }}>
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
                    />
                    <Button danger type="primary" loading={securitySaving} onClick={handleBlockIp}>
                      Block IP
                    </Button>
                  </Space.Compact>
                </Space>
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
        okText="Create"
      >
        <Form form={createForm} layout="vertical" onFinish={handleCreateProject}>
          <Form.Item name="name" label="Project Name" rules={[{ required: true, message: 'Project name is required' }]}>
            <Input placeholder="my-app" />
          </Form.Item>
          <Form.Item name="repo_url" label="Git Repository URL" rules={[{ required: true, message: 'Repository URL is required' }]}>
            <Input placeholder="https://github.com/user/repo.git" />
          </Form.Item>
          <Form.Item name="branch" label="Branch" initialValue="main">
            <Input />
          </Form.Item>
          <Form.Item name="domain" label="Domain (optional)">
            <Input placeholder="app.example.com" />
          </Form.Item>
        </Form>
      </Modal>

      <Drawer
        title={logsProject ? `Logs — ${logsProject.name}` : 'Logs'}
        open={logsOpen}
        onClose={() => setLogsOpen(false)}
        width={640}
      >
        {logsLoading ? (
          <Spin />
        ) : (
          <pre style={{ whiteSpace: 'pre-wrap', fontSize: 12, margin: 0 }}>{logsContent}</pre>
        )}
      </Drawer>
    </ConfigProvider>
  );
};

export default App;
