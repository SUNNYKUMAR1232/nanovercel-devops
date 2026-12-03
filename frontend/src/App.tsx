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
  Select,
  Typography,
  message,
  ConfigProvider,
  theme,
  type ThemeConfig,
  Spin,
  Drawer,
  Badge,
  Checkbox,
} from 'antd';
import {
  DashboardOutlined,
  ProjectOutlined,
  GlobalOutlined,
  RobotOutlined,
  SafetyOutlined,
  CodeOutlined,
  GithubOutlined,
  GoogleOutlined,
  CloudServerOutlined,
  LogoutOutlined,
  ReloadOutlined,
  ClusterOutlined,
  KeyOutlined,
  MenuUnfoldOutlined,
  PlusOutlined,
  MinusCircleOutlined,
} from '@ant-design/icons';
import type { AdminMatrixPayload, MachineRecord, MetricsPayload, Project } from './types';
import { OverviewPage } from './components/OverviewPage';
import { ProjectsPage } from './components/ProjectsPage';
import { DomainsPage } from './components/DomainsPage';
import { AiAssistantPage } from './components/AiAssistantPage';
import { SecurityPage } from './components/SecurityPage';
import { TerminalPage } from './components/TerminalPage';
import { AdminMatrixPage } from './components/AdminMatrixPage';
import { SecretManagerPage } from './components/SecretManagerPage';
import { DemoWorkspacePage } from './components/DemoWorkspacePage';
import { ConnectMachineModal } from './components/ConnectMachineModal';
import { FloatingAiChat } from './components/FloatingAiChat';
import { fetchWithCache, getCached, invalidateCache } from './cache';
import './index.css';

const { Header, Sider, Content } = Layout;
const { Title, Text } = Typography;

const useMediaQuery = (query: string) => {
  const [matches, setMatches] = useState(
    () => typeof window !== 'undefined' && window.matchMedia(query).matches,
  );

  useEffect(() => {
    const mediaQuery = window.matchMedia(query);
    const updateMatches = () => setMatches(mediaQuery.matches);
    mediaQuery.addEventListener('change', updateMatches);
    return () => mediaQuery.removeEventListener('change', updateMatches);
  }, [query]);

  return matches;
};

const darkTheme: ThemeConfig = {
  algorithm: theme.darkAlgorithm,
  token: {
    // L0 / L1 / L3 Surface Ladder
    colorBgBase: '#0a0a0f',
    colorBgContainer: '#11131a',
    colorBgElevated: '#141720',
    colorBorder: 'rgba(255, 255, 255, 0.08)',
    colorBorderSecondary: 'rgba(255, 255, 255, 0.05)',

    // Brand & Radii
    colorPrimary: '#6366f1',
    borderRadius: 10,
    borderRadiusLG: 14,
  },
  components: {
    Layout: {
      bodyBg: '#0a0a0f',
      headerBg: 'rgba(17, 19, 26, 0.78)',
      siderBg: 'rgba(17, 19, 26, 0.78)',
    },
    Card: {
      colorBgContainer: '#11131a',
      colorBorderSecondary: 'rgba(255, 255, 255, 0.06)',
    },
    Modal: {
      contentBg: 'rgba(20, 23, 32, 0.88)',
      headerBg: 'transparent',
    },
    Drawer: {
      colorBgElevated: 'rgba(20, 23, 32, 0.88)',
    },
    Dropdown: {
      colorBgElevated: 'rgba(20, 23, 32, 0.88)',
    },
    Button: {
      primaryShadow: '0 4px 16px rgba(99, 102, 241, 0.28)',
    },
  },
};

const pageTitles: Record<string, string> = {
  overview: 'System Overview',
  projects: 'Projects & Deployments',
  domains: 'Domains & Auto-DNS',
  terminal: 'EC2 Host Terminal',
  ai: 'AI DevOps Assistant',
  security: 'Security & Rate Limiter',
  admin: 'Admin Monitoring Matrix',
  secrets: 'Secret Manager',
};

const App: React.FC = () => {
  const [authChecked, setAuthChecked] = useState(false);
  const [authenticated, setAuthenticated] = useState(false);
  const [authMode, setAuthMode] = useState<'login' | 'register'>('login');
  const [workspaceName, setWorkspaceName] = useState('');
  const [userEmail, setUserEmail] = useState('');
  const [userRole, setUserRole] = useState('');
  const [activeKey, setActiveKey] = useState('overview');
  const [projects, setProjects] = useState<Project[]>([]);
  const [machines, setMachines] = useState<MachineRecord[]>([]);
  const [adminMatrix, setAdminMatrix] = useState<AdminMatrixPayload | null>(null);
  const [metricsPayload, setMetricsPayload] = useState<MetricsPayload>({});
  const [loading, setLoading] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [machineModalOpen, setMachineModalOpen] = useState(false);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [isFirstSignup, setIsFirstSignup] = useState(false);
  const isCompact = useMediaQuery('(max-width: 991px)');
  const isCompactHeader = useMediaQuery('(max-width: 1199px)');

  const [ghRepos, setGhRepos] = useState<Array<{ name: string; full_name: string; clone_url: string; default_branch: string; language: string }>>([]);

  const [logsOpen, setLogsOpen] = useState(false);
  const [logsProject, setLogsProject] = useState<Project | null>(null);
  const [logsContent, setLogsContent] = useState('');
  const [logsLoading, setLogsLoading] = useState(false);

  const [loginForm] = Form.useForm();
  const [createForm] = Form.useForm();

  const checkAuth = async () => {
    try {
      const res = await fetch('/api/auth/me');
      if (res.ok) {
        const data = await res.json();
        const isAuthed = Boolean(data.authenticated);
        setAuthenticated(isAuthed);
        const role = isAuthed ? data.user?.role || '' : '';
        setUserRole(role);
        if (isAuthed) {
          setWorkspaceName(data.workspaceName || 'Primary Workspace');
          setUserEmail(data.user?.email || 'admin');
          if (role !== 'demo') fetchDashboardData();
        }
      } else {
        setAuthenticated(false);
        setUserRole('');
      }
    } catch {
      setAuthenticated(false);
      setUserRole('');
    } finally {
      setAuthChecked(true);
    }
  };

  const fetchDashboardData = async (force = false) => {
    const cachedMet = getCached<MetricsPayload>('metrics');
    if (cachedMet?.projects) {
      setMetricsPayload(cachedMet);
      setProjects(cachedMet.projects);
    } else {
      setLoading(true);
    }
    try {
      const [m, machRes, adminRes] = await Promise.all([
        fetchWithCache<MetricsPayload>('metrics', '/api/metrics', force ? 0 : 10000),
        fetch('/api/machines').then((r) => (r.ok ? r.json() : { machines: [] })).catch(() => ({ machines: [] })),
        fetch('/api/admin/matrix').then((r) => (r.ok ? r.json() : null)).catch(() => null),
      ]);
      setMetricsPayload(m);
      setProjects(m.projects || []);
      setMachines(Array.isArray(machRes.machines) ? machRes.machines : []);
      setAdminMatrix(adminRes);
    } catch {
      if (!cachedMet) message.error('Failed to load dashboard data');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    checkAuth();
  }, []);

  const handleLogin = async (values: { email?: string; password: string; workspaceName?: string }) => {
    try {
      const endpoint = authMode === 'register' ? '/api/auth/register' : '/api/auth/login';
      const res = await fetch(endpoint, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(values),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        message.success(authMode === 'register' ? 'Workspace created & signed in' : 'Signed in to NanoVercel');
        setAuthenticated(true);
        const role = data.user?.role || '';
        setUserRole(role);
        setUserEmail(data.user?.email || values.email || 'admin');
        setWorkspaceName(data.workspace || 'Primary Workspace');
        if (authMode === 'register') {
          setIsFirstSignup(true);
          setMachineModalOpen(true);
        }
        if (role !== 'demo') fetchDashboardData(true);
      } else {
        message.error(data.error || 'Authentication failed');
      }
    } catch {
      message.error('Auth request failed');
    }
  };

  const handleLogout = async () => {
    await fetch('/api/auth/logout', { method: 'POST' });
    invalidateCache();
    setAuthenticated(false);
    setUserRole('');
    setWorkspaceName('');
    setUserEmail('');
  };

  const handleProjectAction = async (projectId: string, action: string, commit?: string) => {
    try {
      const res = await fetch('/api/projects/action', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ projectId, action, ...(commit ? { commit } : {}) }),
      });
      if (res.ok) {
        message.success(`Action "${action}" triggered`);
        invalidateCache('metrics');
        fetchDashboardData(true);
      } else {
        const err = await res.json().catch(() => ({}));
        message.error(err.error || `Failed to ${action} project`);
      }
    } catch {
      message.error('Action request failed');
    }
  };

  const handleUpdateProject = async (projectId: string, settings: Record<string, unknown>) => {
    try {
      const res = await fetch('/api/projects', {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ projectId, ...settings }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        message.error(data.error || 'Failed to update project settings');
        return false;
      }
      message.success(data.deployment ? 'Settings saved; deployment queued' : 'Project settings saved');
      invalidateCache('metrics');
      await fetchDashboardData(true);
      return true;
    } catch {
      message.error('Project settings request failed');
      return false;
    }
  };

  const openCreateModal = async () => {
    setCreateOpen(true);
    if (metricsPayload.github?.tokenSet && ghRepos.length === 0) {
      try {
        const res = await fetch('/api/github/repos');
        if (res.ok) {
          const data = await res.json();
          setGhRepos(data.repos || []);
        }
      } catch {
        // ignore
      }
    }
  };

  const handleCreateProject = async (values: {
    name: string;
    repoUrl: string;
    branch: string;
    stack: string;
    host?: string;
    autoDeploy?: boolean;
    envVars?: Array<{ key?: string; value?: string }>;
  }) => {
    const envVars: Record<string, string> = {};
    for (const entry of values.envVars || []) {
      const key = entry.key?.trim() || '';
      const value = entry.value || '';
      if (!key && !value) continue;
      if (!key || !value) {
        message.error('Enter both a name and value for each environment variable');
        return;
      }
      if (Object.prototype.hasOwnProperty.call(envVars, key)) {
        message.error(`Duplicate environment variable: ${key}`);
        return;
      }
      envVars[key] = value;
    }
    try {
      const res = await fetch('/api/projects', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...values, envVars }),
      });
      if (res.ok) {
        const data = await res.json().catch(() => ({}));
        message.success(data.deployment ? 'Project created; initial deployment queued' : 'Project created');
        setCreateOpen(false);
        createForm.resetFields();
        invalidateCache('metrics');
        fetchDashboardData(true);
      } else {
        const err = await res.json().catch(() => ({}));
        message.error(err.error || 'Failed to create project');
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
      const res = await fetch(`/api/projects/logs?projectId=${encodeURIComponent(project.id)}`);
      if (res.ok) {
        const data = await res.json();
        setLogsContent(data.logs || 'No logs available yet.');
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
      <div style={{ display: 'flex', justifyContent: 'center', alignItems: 'center', height: '100vh', background: 'var(--nv-bg-deep)' }}>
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
              <img src="/favicon.svg" alt="" width="52" height="52" style={{ display: 'block', margin: '0 auto 10px' }} />
              <Title level={3} style={{ margin: 0 }}>NanoVercel</Title>
              <Text type="secondary">
                {authMode === 'register' ? 'Create a new tenant workspace' : 'Sign in to manage your deployments'}
              </Text>
            </div>
            <Form form={loginForm} layout="vertical" onFinish={handleLogin}>
              <Form.Item
                name="email"
                label={authMode === 'register' ? 'Work Email' : 'Email (leave blank for root admin)'}
                rules={authMode === 'register' ? [{ required: true, type: 'email', message: 'Valid email is required' }] : []}
              >
                <Input placeholder="you@company.com (or blank for admin)" />
              </Form.Item>
              {authMode === 'register' && (
                <Form.Item name="workspaceName" label="Workspace / Tenant Name">
                  <Input placeholder="Acme Corp" />
                </Form.Item>
              )}
              <Form.Item name="password" label="Password" rules={[{ required: true, message: 'Password is required' }]}>
                <Input.Password placeholder="Password" autoFocus />
              </Form.Item>
              <Space direction="vertical" style={{ width: '100%' }}>
                <Button type="primary" htmlType="submit" block size="large">
                  {authMode === 'register' ? 'Create Workspace' : 'Unlock Control Plane'}
                </Button>
                <Button
                  block
                  size="large"
                  icon={<GoogleOutlined />}
                  onClick={() => {
                    window.location.href = '/api/auth/google';
                  }}
                >
                  {authMode === 'register' ? 'Sign up with Google' : 'Continue with Google'}
                </Button>
                <Button
                  block
                  size="large"
                  icon={<GithubOutlined />}
                  onClick={() => {
                    window.location.href = '/api/auth/github';
                  }}
                >
                  Continue with GitHub
                </Button>
                <Button
                  type="link"
                  block
                  onClick={() => setAuthMode((m) => (m === 'login' ? 'register' : 'login'))}
                >
                  {authMode === 'login' ? 'New here? Create a Workspace Account' : 'Already have an account? Sign In'}
                </Button>
              </Space>
            </Form>
          </Card>
        </Layout>
      </ConfigProvider>
    );
  }

  if (userRole === 'demo') {
    return (
      <ConfigProvider theme={darkTheme}>
        <DemoWorkspacePage email={userEmail} onLogout={() => void handleLogout()} />
      </ConfigProvider>
    );
  }

  const runningCount = projects.filter((p) => p.serviceState === 'active' || p.httpCode === 200).length;
  const navigationItems = [
    { key: 'overview', icon: <DashboardOutlined />, label: 'Overview' },
    { key: 'projects', icon: <ProjectOutlined />, label: `Projects (${projects.length})` },
    { key: 'domains', icon: <GlobalOutlined />, label: 'Domains & DNS' },
    { key: 'terminal', icon: <CodeOutlined />, label: 'Terminal' },
    { key: 'ai', icon: <RobotOutlined />, label: 'AI Assistant' },
    { key: 'security', icon: <SafetyOutlined />, label: 'Security' },
    ...(adminMatrix
      ? [
          { key: 'admin', icon: <ClusterOutlined />, label: 'Admin Matrix' },
          { key: 'secrets', icon: <KeyOutlined />, label: 'Secret Manager' },
        ]
      : []),
  ];
  const handleNavigation = (key: string) => {
    setActiveKey(key);
    setMobileNavOpen(false);
  };

  return (
    <ConfigProvider theme={darkTheme}>
      <Layout className="nv-app-layout">
        {!isCompact && (
          <Sider width={240} className="nv-sider" style={{ borderRight: '1px solid rgba(96, 165, 250, 0.1)' }}>
            <div style={{ padding: '20px 16px', textAlign: 'center' }}>
              <img src="/favicon.svg" alt="" width="36" height="36" style={{ display: 'block', margin: '0 auto 8px' }} />
              <Title level={4} style={{ color: '#fff', margin: 0 }}>NanoVercel</Title>
              <Text type="secondary" style={{ fontSize: 12 }}>DevOps Host Engine</Text>
            </div>
            <Menu
              theme="dark"
              mode="inline"
              selectedKeys={[activeKey]}
              onClick={(e) => handleNavigation(e.key)}
              items={navigationItems}
            />
          </Sider>
        )}
        <Layout className="nv-main-layout">
          <Header className={`nv-header${isCompactHeader ? ' nv-header-compact' : ''}`}>
            <div className="nv-header-heading">
              {isCompact && (
                <Button
                  className="nv-mobile-menu-button"
                  type="text"
                  icon={<MenuUnfoldOutlined />}
                  aria-label="Open navigation"
                  onClick={() => setMobileNavOpen(true)}
                />
              )}
              <div className="nv-header-title">
                <Title level={5} style={{ margin: 0, color: '#fff' }}>
                  {pageTitles[activeKey] || 'Dashboard'}
                </Title>
                <Badge status="processing" text={`${runningCount} live`} />
              </div>
            </div>
            {workspaceName && (
              <Text
                className="nv-header-workspace"
                type="secondary"
                title={`${workspaceName} (${userEmail})`}
              >
                {workspaceName} ({userEmail})
              </Text>
            )}
            <Space className="nv-header-actions" size={8}>
              <Button
                className="nv-header-action nv-btn-gradient"
                type="primary"
                icon={<CloudServerOutlined />}
                aria-label="Connect Machine"
                title="Connect Machine"
                onClick={() => {
                  setIsFirstSignup(false);
                  setMachineModalOpen(true);
                }}
              >
                {!isCompactHeader && 'Connect Machine'}
              </Button>
              <Button
                className="nv-header-action"
                icon={<ReloadOutlined />}
                aria-label="Refresh"
                title="Refresh"
                onClick={() => fetchDashboardData(true)}
                loading={loading}
              >
                {!isCompactHeader && 'Refresh'}
              </Button>
              <Button
                className="nv-header-action"
                icon={<LogoutOutlined />}
                aria-label="Sign out"
                title="Sign out"
                onClick={handleLogout}
              >
                {!isCompactHeader && 'Sign out'}
              </Button>
            </Space>
          </Header>

          <Content className="nv-content">
            <div key={activeKey} className="nv-page-container">
              {activeKey === 'overview' && (
                <OverviewPage
                  projects={projects}
                  machines={machines}
                  metricsPayload={metricsPayload}
                  adminMatrix={adminMatrix}
                  onRefresh={() => fetchDashboardData(true)}
                  onNavigate={setActiveKey}
                  onOpenCreate={openCreateModal}
                  onOpenConnectMachine={() => {
                    setIsFirstSignup(false);
                    setMachineModalOpen(true);
                  }}
                />
              )}
              {activeKey === 'projects' && (
                <ProjectsPage
                  projects={projects}
                  deployments={metricsPayload.deployments || []}
                  loading={loading}
                  onOpenCreate={openCreateModal}
                  onAction={handleProjectAction}
                  onUpdateProject={handleUpdateProject}
                  onOpenLogs={openProjectLogs}
                />
              )}
              {activeKey === 'domains' && (
                <DomainsPage metricsPayload={metricsPayload} onRefresh={() => fetchDashboardData(true)} />
              )}
              {activeKey === 'terminal' && <TerminalPage />}
              {activeKey === 'ai' && (
                <AiAssistantPage metricsPayload={metricsPayload} onRefresh={() => fetchDashboardData(true)} />
              )}
              {activeKey === 'security' && (
                <SecurityPage metricsPayload={metricsPayload} onRefresh={() => fetchDashboardData(true)} />
              )}
              {activeKey === 'admin' && adminMatrix && (
                <AdminMatrixPage matrix={adminMatrix} loading={loading} />
              )}
              {activeKey === 'secrets' && adminMatrix && <SecretManagerPage />}
            </div>
          </Content>
        </Layout>

        <Drawer
          className="nv-mobile-nav"
          title="NanoVercel"
          placement="left"
          width={280}
          open={mobileNavOpen}
          onClose={() => setMobileNavOpen(false)}
        >
          <Menu
            theme="dark"
            mode="inline"
            selectedKeys={[activeKey]}
            onClick={(event) => handleNavigation(event.key)}
            items={navigationItems}
          />
        </Drawer>

        <Modal
          title="Deploy New Project"
          open={createOpen}
          onCancel={() => setCreateOpen(false)}
          onOk={() => createForm.submit()}
          okText="Create Project"
        >
          <Form form={createForm} layout="vertical" onFinish={handleCreateProject} initialValues={{ branch: 'main', stack: 'nextjs-standalone', machineId: '', autoDeploy: true, envVars: [] }}>
            {ghRepos.length > 0 && (
              <Form.Item label="Pick from your GitHub Repositories">
                <Select
                  showSearch
                  placeholder="Select a GitHub repository..."
                  options={ghRepos.map((r, i) => ({ value: i, label: `${r.full_name} (${r.language || 'repo'})` }))}
                  onChange={(idx: number) => {
                    const r = ghRepos[idx];
                    if (!r) return;
                    const lang = (r.language || '').toLowerCase();
                    createForm.setFieldsValue({
                      name: r.name,
                      repoUrl: r.clone_url,
                      branch: r.default_branch || 'main',
                      stack: lang === 'go' ? 'custom' : lang === 'python' ? 'python' : 'nextjs-standalone',
                    });
                  }}
                />
              </Form.Item>
            )}
            <Form.Item name="name" label="Project Name" rules={[{ required: true, message: 'Name is required' }]}>
              <Input placeholder="my-app" />
            </Form.Item>
            <Form.Item name="repoUrl" label="Git Repository URL" rules={[{ required: true, message: 'Repo URL is required' }]}>
              <Input placeholder="https://github.com/user/repo" />
            </Form.Item>
            <Form.Item name="stack" label="Runtime Stack">
              <Select
                options={[
                  { value: 'nextjs-standalone', label: 'Next.js (Standalone)' },
                  { value: 'frontend-static', label: 'React / Vite Static (0 MB RAM)' },
                  { value: 'node', label: 'Node.js / Express' },
                  { value: 'python', label: 'Python FastAPI / Uvicorn' },
                  { value: 'custom', label: 'Go / Custom Binary' },
                ]}
              />
            </Form.Item>
            <Form.Item name="branch" label="Branch">
              <Input />
            </Form.Item>
            <Form.Item name="machineId" label="Target Machine (auto-configures domain &amp; Caddy)">
              <Select
                options={[
                  { value: '', label: 'Primary Control Plane (Default)' },
                  ...machines.map((mc) => ({
                    value: mc.id,
                    label: `${mc.name} (${mc.provider}${mc.publicIp ? ` · ${mc.publicIp}` : ''}) [${mc.status}]`,
                  })),
                ]}
              />
            </Form.Item>
            <Form.Item name="host" label="Custom Domain (optional)">
              <Input placeholder="Leave blank for <project>.yupy.run.place" />
            </Form.Item>
            <Form.Item name="autoDeploy" valuePropName="checked">
              <Checkbox>Automatically deploy on project and branch updates</Checkbox>
            </Form.Item>
            <Text type="secondary">Environment variables are stored as project secrets and written to the project’s .env file.</Text>
            <Form.List name="envVars">
              {(fields, { add, remove }) => (
                <Space direction="vertical" style={{ width: '100%', marginTop: 12 }}>
                  {fields.map((field) => (
                    <Space key={field.key} align="start" style={{ width: '100%' }}>
                      <Form.Item name={[field.name, 'key']} style={{ flex: 1, minWidth: 120 }}>
                        <Input placeholder="VARIABLE_NAME" autoComplete="off" />
                      </Form.Item>
                      <Form.Item name={[field.name, 'value']} style={{ flex: 1, minWidth: 120 }}>
                        <Input.Password placeholder="Value" autoComplete="new-password" />
                      </Form.Item>
                      <Button danger type="text" icon={<MinusCircleOutlined />} aria-label="Remove environment variable" onClick={() => remove(field.name)} />
                    </Space>
                  ))}
                  <Button type="dashed" icon={<PlusOutlined />} onClick={() => add()}>
                    Add environment variable
                  </Button>
                </Space>
              )}
            </Form.List>
          </Form>
        </Modal>

        <Drawer
          title={logsProject ? `Logs — ${logsProject.name}` : 'Project Logs'}
          open={logsOpen}
          onClose={() => setLogsOpen(false)}
          width={640}
        >
          {logsLoading ? <Spin /> : <pre className="nv-logs-pre">{logsContent}</pre>}
        </Drawer>

        <ConnectMachineModal
          open={machineModalOpen}
          isFirstTime={isFirstSignup}
          onClose={() => {
            setMachineModalOpen(false);
            fetchDashboardData(true);
          }}
        />

        <FloatingAiChat
          metricsPayload={metricsPayload}
          onRefresh={() => fetchDashboardData(true)}
          onOpenFullPage={() => setActiveKey('ai')}
        />
      </Layout>
    </ConfigProvider>
  );
};

export default App;
