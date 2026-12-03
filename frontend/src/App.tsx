import React, { useEffect, useState } from 'react';
import {
  Layout,
  Menu,
  Card,
  Button,
  Space,
  Modal,
  Form,
  Input,
  Typography,
  message,
  ConfigProvider,
  theme,
  Spin,
  Drawer,
  Badge,
} from 'antd';
import {
  DashboardOutlined,
  ProjectOutlined,
  GlobalOutlined,
  RobotOutlined,
  SafetyOutlined,
  LogoutOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import type { Metrics, Project } from './types';
import { OverviewPage } from './components/OverviewPage';
import { ProjectsPage } from './components/ProjectsPage';
import { DomainsPage } from './components/DomainsPage';
import { AiAssistantPage } from './components/AiAssistantPage';
import { SecurityPage } from './components/SecurityPage';
import './index.css';

const { Header, Sider, Content } = Layout;
const { Title, Text } = Typography;

const darkTheme = {
  algorithm: theme.darkAlgorithm,
  token: {
    colorBgBase: '#0a0a0f',
    colorBgContainer: '#11131a',
    colorBorderSecondary: '#1f222d',
    borderRadius: 10,
  },
};

const pageTitles: Record<string, string> = {
  overview: 'System Overview',
  projects: 'Projects & Deployments',
  domains: 'Domains & Routing',
  ai: 'AI DevOps Assistant',
  security: 'Security & Firewall',
};

const App: React.FC = () => {
  const [authChecked, setAuthChecked] = useState(false);
  const [authenticated, setAuthenticated] = useState(false);
  const [activeKey, setActiveKey] = useState('overview');
  const [projects, setProjects] = useState<Project[]>([]);
  const [metrics, setMetrics] = useState<Metrics>({});
  const [loading, setLoading] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);

  const [logsOpen, setLogsOpen] = useState(false);
  const [logsProject, setLogsProject] = useState<Project | null>(null);
  const [logsContent, setLogsContent] = useState('');
  const [logsLoading, setLogsLoading] = useState(false);

  const [loginForm] = Form.useForm();
  const [createForm] = Form.useForm();

  const fetchDashboardData = async () => {
    setLoading(true);
    try {
      const [projRes, metRes] = await Promise.all([
        fetch('/api/projects'),
        fetch('/api/metrics'),
      ]);
      if (projRes.ok) {
        const data = await projRes.json();
        setProjects(Array.isArray(data) ? data : data.projects || []);
      }
      if (metRes.ok) {
        setMetrics(await metRes.json());
      }
    } catch {
      message.error('Failed to load dashboard data');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    (async () => {
      try {
        const res = await fetch('/api/auth/me');
        if (res.ok) {
          setAuthenticated(true);
          fetchDashboardData();
        }
      } catch {
        setAuthenticated(false);
      } finally {
        setAuthChecked(true);
      }
    })();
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
        setLogsContent((await res.text()) || 'No logs available yet.');
      } else {
        setLogsContent('Failed to load logs.');
      }
    } catch {
      setLogsContent('Error fetching logs.');
    } finally {
      setLogsLoading(false);
    }
  };

  if (!authChecked) {
    return (
      <div style={{ display: 'flex', justifyContent: 'center', alignItems: 'center', height: '100vh', background: '#0a0a0f' }}>
        <Spin size="large" />
      </div>
    );
  }

  if (!authenticated) {
    return (
      <ConfigProvider theme={darkTheme}>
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

  const runningCount = projects.filter((p) => p.status === 'running').length;

  return (
    <ConfigProvider theme={darkTheme}>
      <Layout style={{ minHeight: '100vh' }}>
        <Sider breakpoint="lg" collapsedWidth="0" style={{ borderRight: '1px solid #1f222d' }}>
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
          <Header
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              padding: '0 24px',
              borderBottom: '1px solid #1f222d',
            }}
          >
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
              <OverviewPage
                projects={projects}
                metrics={metrics}
                onNavigate={setActiveKey}
                onOpenCreate={() => setCreateOpen(true)}
              />
            )}
            {activeKey === 'projects' && (
              <ProjectsPage
                projects={projects}
                loading={loading}
                onOpenCreate={() => setCreateOpen(true)}
                onAction={handleProjectAction}
                onOpenLogs={openProjectLogs}
              />
            )}
            {activeKey === 'domains' && <DomainsPage />}
            {activeKey === 'ai' && <AiAssistantPage />}
            {activeKey === 'security' && <SecurityPage />}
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
        width={680}
      >
        {logsLoading ? <Spin /> : <div className="nv-log-viewer">{logsContent}</div>}
      </Drawer>
    </ConfigProvider>
  );
};

export default App;
