import React, { useCallback, useEffect, useState } from 'react';
import {
  Layout,
  Menu,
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
} from 'antd';
import {
  DashboardOutlined,
  ProjectOutlined,
  GlobalOutlined,
  RobotOutlined,
  ReloadOutlined,
  GithubOutlined,
  DeleteOutlined,
  UndoOutlined,
  PlusOutlined,
  KeyOutlined,
  SunOutlined,
  MoonOutlined,
  MenuOutlined,
  SettingOutlined,
  CodeOutlined,
  HistoryOutlined,
  CloseOutlined,
  SafetyCertificateOutlined,
  DatabaseOutlined,
} from '@ant-design/icons';
import { Card, FloatButton, Grid, Popconfirm, Select, Tabs, Tag } from 'antd';
import type { DeploymentRecord, MetricsPayload, Project } from './types';
import { OverviewPage } from './components/OverviewPage';
import { ProjectsPage } from './components/ProjectsPage';
import { DomainsPage } from './components/DomainsPage';
import { AiAssistantPage } from './components/AiAssistantPage';
import { DataTable } from './components/DataTable';
import { TerminalConsole } from './components/TerminalConsole';
import { SecretManagerPage } from './components/SecretManagerPage';
import './index.css';

const { Header, Sider, Content } = Layout;
const { Title, Text } = Typography;

const darkTheme = {
  algorithm: theme.darkAlgorithm,
  token: {
    colorBgBase: '#0a0a0f',
    colorBgContainer: '#11131a',
    colorBgElevated: '#11131a',
    colorBorderSecondary: '#1f222d',
    borderRadius: 10,
  },
  components: {
    Layout: {
      headerBg: '#11131a',
      siderBg: '#11131a',
      bodyBg: '#0a0a0f',
    },
    Menu: {
      darkItemBg: '#11131a',
      itemBg: '#11131a',
    },
  },
};

const lightTheme = {
  algorithm: theme.defaultAlgorithm,
  token: {
    colorBgBase: '#f8fafc',
    colorBgContainer: '#ffffff',
    colorBgElevated: '#ffffff',
    colorBorderSecondary: '#e2e8f0',
    borderRadius: 10,
  },
  components: {
    Layout: {
      headerBg: '#ffffff',
      siderBg: '#ffffff',
      bodyBg: '#f8fafc',
    },
    Menu: {
      itemBg: '#ffffff',
    },
  },
};

const pageTitles: Record<string, string> = {
  overview: 'System Overview',
  projects: 'Projects',
  resources: 'Machine Resources',
  history: 'Deployment History',
  trash: 'Trash',
  terminal: 'Terminal',
  settings: 'Settings',
  ai: 'AI Deploy Assistant',
};

type GitHubRepository = {
  full_name: string;
  clone_url: string;
  default_branch: string;
  private: boolean;
};

const VALID_TABS = new Set(['overview', 'projects', 'resources', 'history', 'trash', 'terminal', 'settings']);

const getTabFromHash = (): string => {
  if (typeof window === 'undefined') return 'overview';
  const raw = window.location.hash.replace(/^#\/?/, '').trim();
  return VALID_TABS.has(raw) ? raw : 'overview';
};

const App: React.FC = () => {
  const screens = Grid.useBreakpoint();
  const isMobile = !screens.lg;
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [isDark, setIsDark] = useState<boolean>(() => {
    if (typeof window !== 'undefined') {
      return localStorage.getItem('nv-theme') !== 'light';
    }
    return true;
  });
  const [trashRetentionDays, setTrashRetentionDays] = useState<number>(() => {
    if (typeof window !== 'undefined') {
      return Number(localStorage.getItem('nv-trash-retention') || '3');
    }
    return 3;
  });
  const [activeKey, setActiveKey] = useState<string>(getTabFromHash);
  const [projects, setProjects] = useState<Project[]>([]);
  const [deployments, setDeployments] = useState<DeploymentRecord[]>([]);
  const [metricsPayload, setMetricsPayload] = useState<MetricsPayload>({} as MetricsPayload);
  const [metricsLoaded, setMetricsLoaded] = useState(false);
  const [metricsError, setMetricsError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [githubOpen, setGithubOpen] = useState(false);
  const [githubConnected, setGithubConnected] = useState<boolean | null>(null);
  const [githubStatusError, setGithubStatusError] = useState<string | null>(null);
  const [githubRepos, setGithubRepos] = useState<GitHubRepository[]>([]);
  const [githubReposLoading, setGithubReposLoading] = useState(false);
  const [githubReposError, setGithubReposError] = useState<string | null>(null);
  const [aiOpen, setAiOpen] = useState(false);

  const [logsOpen, setLogsOpen] = useState(false);
  const [logsProject, setLogsProject] = useState<Project | null>(null);
  const [logsContent, setLogsContent] = useState('');
  const [logsLoading, setLogsLoading] = useState(false);

  const [createForm] = Form.useForm();
  const [githubForm] = Form.useForm();
  const [aiKeyForm] = Form.useForm();

  const [aiModels, setAiModels] = useState<string[]>(['openai/gpt-oss-120b', 'openai/gpt-oss-20b', 'qwen/qwen3.8-27b']);
  const [aiModelsLoading, setAiModelsLoading] = useState(false);

  const loadAiModels = async (providerVal?: string, keyVal?: string) => {
    const provider = providerVal || aiKeyForm.getFieldValue('provider') || 'groq';
    const apiKey = keyVal !== undefined ? keyVal : aiKeyForm.getFieldValue('apiKey') || '';
    setAiModelsLoading(true);
    try {
      const res = await fetch('/api/ai/models', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider, apiKey }),
      });
      if (res.ok) {
        const data = await res.json();
        const list = Array.isArray(data.models) ? data.models : [];
        if (list.length > 0) {
          setAiModels(list);
          const cur = aiKeyForm.getFieldValue('model');
          if (!cur || !list.includes(cur)) {
            aiKeyForm.setFieldValue('model', list[0]);
          }
        }
      }
    } catch {
      // ignore
    } finally {
      setAiModelsLoading(false);
    }
  };

  const fetchDashboardData = async () => {
    setLoading(true);
    try {
      const metRes = await fetch('/api/metrics');
      if (!metRes.ok) {
        const errorMessage = metRes.status === 429
          ? 'Dashboard refresh is rate-limited. Try again shortly.'
          : `Dashboard data is unavailable (HTTP ${metRes.status}).`;
        setMetricsError(errorMessage);
        message.error(
          metRes.status === 429 ? 'Dashboard refresh rate-limited. Try again shortly.' : errorMessage,
        );
        return;
      }

      const m: MetricsPayload = await metRes.json();
      setMetricsPayload(m);
      setMetricsLoaded(true);
      setMetricsError(null);
      if (Array.isArray(m.projects)) {
        setProjects(m.projects);
      }
      if (Array.isArray(m.deployments)) {
        setDeployments(m.deployments);
      }
    } catch (error) {
      console.error('Failed to load dashboard data', error);
      setMetricsError('Dashboard data could not be reached. Try again shortly.');
      message.error('Failed to load dashboard data');
    } finally {
      setLoading(false);
    }
  };

  const loadGitHubStatus = useCallback(async (): Promise<boolean> => {
    const response = await fetch('/api/github/config');
    const data = await response.json() as {
      error?: string;
      github?: { tokenSet?: boolean };
    };
    if (!response.ok) {
      throw new Error(data.error || `GitHub status request failed (HTTP ${response.status})`);
    }
    if (!data.github) {
      throw new Error('GitHub status response was invalid');
    }
    const connected = Boolean(data.github?.tokenSet);
    setGithubConnected(connected);
    setGithubStatusError(null);
    return connected;
  }, []);

  const loadGitHubRepos = useCallback(async (): Promise<GitHubRepository[] | null> => {
    setGithubReposLoading(true);
    setGithubReposError(null);
    try {
      const response = await fetch('/api/github/repos');
      const data = await response.json() as {
        error?: string;
        repos?: GitHubRepository[];
      };
      if (!response.ok) {
        if (response.status === 401) {
          setGithubConnected(false);
          setGithubStatusError(data.error || 'GitHub rejected the saved token. Connect again.');
        }
        throw new Error(data.error || `GitHub repository request failed (HTTP ${response.status})`);
      }
      if (!Array.isArray(data.repos)) {
        throw new Error('GitHub returned an invalid repository response');
      }
      const repositories = data.repos;
      setGithubRepos(repositories);
      return repositories;
    } catch (error) {
      const errorMessage = error instanceof Error ? error.message : 'Could not load GitHub repositories';
      setGithubReposError(errorMessage);
      message.error(errorMessage);
      return null;
    } finally {
      setGithubReposLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadGitHubStatus()
      .then((connected) => connected ? loadGitHubRepos() : null)
      .catch((error) => {
        const errorMessage = error instanceof Error ? error.message : 'Could not load GitHub connection status';
        setGithubStatusError(errorMessage);
      });
  }, [loadGitHubRepos, loadGitHubStatus]);

  useEffect(() => {
    if (typeof window !== 'undefined') {
      const targetHash = `#/${activeKey}`;
      if (window.location.hash !== targetHash) {
        window.history.replaceState(null, '', targetHash);
      }
    }
  }, [activeKey]);

  useEffect(() => {
    const onHashChange = () => setActiveKey(getTabFromHash());
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

  useEffect(() => {
    if (!isMobile) {
      setMobileNavOpen(false);
    }
  }, [isMobile]);

  useEffect(() => {
    fetchDashboardData();
    const pollIntervalMs = 10_000;
    const maxPollIntervalMs = 60_000;
    const maxRetryAfterMs = 30 * 60_000;
    let nextPollIntervalMs = pollIntervalMs;
    let timer: ReturnType<typeof setTimeout>;
    let disposed = false;

    const poll = async () => {
      try {
        const res = await fetch('/api/metrics');
        if (!res.ok) {
          if (res.status === 429) {
            const retryAfterSeconds = Number(res.headers.get('Retry-After'));
            const retryAfterMs = Number.isFinite(retryAfterSeconds) && retryAfterSeconds > 0
              ? retryAfterSeconds * 1000
              : pollIntervalMs;
            const backoffMs = Math.min(maxPollIntervalMs, nextPollIntervalMs * 2);
            nextPollIntervalMs = Math.max(
              pollIntervalMs,
              backoffMs,
              Math.min(maxRetryAfterMs, retryAfterMs),
            );
            setMetricsError('Dashboard updates are rate-limited. Retrying automatically.');
            console.warn(`Dashboard metrics polling rate-limited; retrying in ${nextPollIntervalMs}ms`);
          } else {
            setMetricsError(`Dashboard updates failed (HTTP ${res.status}). Retrying automatically.`);
            console.error(`Dashboard metrics polling failed with HTTP ${res.status}`);
            nextPollIntervalMs = Math.min(maxPollIntervalMs, nextPollIntervalMs * 2);
          }
          return;
        }

        const m: MetricsPayload = await res.json();
        setMetricsPayload((prev) => {
          const prevHist = Array.isArray(prev?.history) ? prev.history : [];
          const serverHist = Array.isArray(m.history) && m.history.length > 0 ? m.history : prevHist;
          const nowSample = {
            t: new Date().toLocaleTimeString(),
            mem: m.metrics?.memPercent ?? 0,
            load: m.metrics?.load1m ?? 0,
          };
          const nextHist =
            Array.isArray(m.history) && m.history.length > 1
              ? m.history
              : [...serverHist.slice(-59), nowSample];
          return { ...m, history: nextHist };
        });
        setMetricsLoaded(true);
        setMetricsError(null);
        if (Array.isArray(m.projects)) setProjects(m.projects);
        if (Array.isArray(m.deployments)) setDeployments(m.deployments);
        nextPollIntervalMs = pollIntervalMs;
      } catch (error) {
        setMetricsError('Dashboard updates could not reach the server. Retrying automatically.');
        console.error('Dashboard metrics polling failed', error);
        nextPollIntervalMs = Math.min(maxPollIntervalMs, nextPollIntervalMs * 2);
      } finally {
        if (!disposed) {
          timer = window.setTimeout(poll, nextPollIntervalMs);
        }
      }
    };

    timer = window.setTimeout(poll, pollIntervalMs);
    return () => {
      disposed = true;
      window.clearTimeout(timer);
    };
  }, []);

  useEffect(() => {
    localStorage.setItem('nv-theme', isDark ? 'dark' : 'light');
    document.body.style.backgroundColor = isDark ? '#0a0a0f' : '#f8fafc';
    document.documentElement.setAttribute('data-theme', isDark ? 'dark' : 'light');
  }, [isDark]);

  const handleProjectAction = async (id: string, action: string) => {
    try {
      const res = await fetch('/api/projects/action', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ projectId: id, action }),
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

  const handleUpdateProject = async (id: string, settings: Record<string, unknown>): Promise<boolean> => {
    try {
      const res = await fetch('/api/projects', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id, ...settings }),
      });
      if (res.ok) {
        message.success('Project updated');
        fetchDashboardData();
        return true;
      } else {
        message.error('Failed to update project');
        return false;
      }
    } catch {
      message.error('Update request failed');
      return false;
    }
  };

  const handleCreateProject = async (values: { name: string; repo_url: string; branch: string; domain: string }) => {
    try {
      const res = await fetch('/api/projects', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: values.name,
          repoUrl: values.repo_url,
          branch: values.branch,
          host: values.domain,
        }),
      });
      if (!res.ok) {
        const data = await res.json().catch(() => null) as { error?: string } | null;
        throw new Error(data?.error || `Failed to create project (HTTP ${res.status})`);
      }
      message.success('Project created');
      setCreateOpen(false);
      createForm.resetFields();
      fetchDashboardData();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Create project failed');
    }
  };

  const handleConnectGithub = async (values: { token?: string }) => {
    try {
      const res = await fetch('/api/github/config', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(values),
      });
      const data = await res.json() as {
        error?: string;
        github?: { tokenSet?: boolean };
      };
      if (!res.ok) {
        throw new Error(data.error || `GitHub connection failed (HTTP ${res.status})`);
      }
      if (!data.github?.tokenSet) {
        throw new Error('GitHub did not confirm a saved token');
      }
      setGithubConnected(true);
      setGithubStatusError(null);
      setGithubOpen(false);
      githubForm.resetFields();
      message.success('GitHub connected');
      setCreateOpen(true);
      await loadGitHubRepos();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'GitHub connection failed');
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
        const data = await res.json().catch(() => null);
        setLogsContent((data && data.logs) || 'No logs available yet.');
      } else {
        setLogsContent('Failed to load logs.');
      }
    } catch {
      setLogsContent('Error fetching logs.');
    } finally {
      setLogsLoading(false);
    }
  };

  const activeProjects = projects.filter((p) => !p.deletedAt);
  const trashedProjects = projects.filter((p) => !!p.deletedAt);

  const navItems = [
    { key: 'overview', icon: <DashboardOutlined />, label: 'Overview' },
    { key: 'projects', icon: <ProjectOutlined />, label: 'Projects' },
    { key: 'resources', icon: <DatabaseOutlined />, label: 'Resources' },
    { key: 'history', icon: <HistoryOutlined />, label: 'History' },
    { key: 'trash', icon: <DeleteOutlined />, label: `Trash (${trashedProjects.length})` },
    { key: 'terminal', icon: <CodeOutlined />, label: 'Terminal' },
    { key: 'settings', icon: <SettingOutlined />, label: 'Settings' },
  ];

  return (
    <ConfigProvider theme={isDark ? darkTheme : lightTheme}>
      {loading && (
        <div className="nv-top-loader" aria-label="Loading">
          <div className="nv-top-loader-bar" />
        </div>
      )}
      <Layout style={{ minHeight: '100vh' }}>
        {!isMobile && (
          <Sider
            theme={isDark ? 'dark' : 'light'}
            width={220}
            style={{
              background: isDark ? '#11131a' : '#ffffff',
              borderRight: `1px solid ${isDark ? '#1f222d' : '#e2e8f0'}`,
            }}
          >
            <div style={{ padding: '20px 16px', display: 'flex', alignItems: 'center', gap: 10 }}>
              <img
                src="/favicon.svg"
                alt="NanoVercel"
                style={{
                  width: 32,
                  height: 32,
                  borderRadius: 8,
                  flexShrink: 0,
                  boxShadow: '0 4px 12px rgba(37, 99, 235, 0.25)',
                }}
              />
              <div style={{ textAlign: 'left', lineHeight: 1.2 }}>
                <Title level={5} style={{ margin: 0 }}>
                  NanoVercel
                </Title>
                <Text type="secondary" style={{ fontSize: 11 }}>
                  Open Self-Hosted Deploy
                </Text>
              </div>
            </div>
            <Menu
              theme={isDark ? 'dark' : 'light'}
              mode="inline"
              selectedKeys={[activeKey]}
              onClick={(e) => setActiveKey(e.key)}
              items={navItems}
            />
          </Sider>
        )}
        <Drawer
          title="NanoVercel"
          placement="left"
          open={isMobile && mobileNavOpen}
          onClose={() => setMobileNavOpen(false)}
          width={240}
          styles={{
            body: { padding: 0, background: isDark ? '#11131a' : '#ffffff' },
            header: { background: isDark ? '#11131a' : '#ffffff', borderBottom: `1px solid ${isDark ? '#1f222d' : '#e2e8f0'}` },
          }}
        >
          <Menu
            theme={isDark ? 'dark' : 'light'}
            mode="inline"
            selectedKeys={[activeKey]}
            onClick={(e) => {
              setActiveKey(e.key);
              setMobileNavOpen(false);
            }}
            items={navItems}
          />
        </Drawer>
        <Layout>
          <Header
            style={{
              display: 'flex',
              flexWrap: 'wrap',
              gap: 8,
              justifyContent: 'space-between',
              alignItems: 'center',
              padding: '10px 16px',
              height: 'auto',
              minHeight: 64,
              background: isDark ? '#11131a' : '#ffffff',
              borderBottom: `1px solid ${isDark ? '#1f222d' : '#e2e8f0'}`,
            }}
          >
            <Space>
              {isMobile && (
                <Button icon={<MenuOutlined />} onClick={() => setMobileNavOpen(true)} />
              )}
              <Text strong style={{ fontSize: 16 }}>
                {pageTitles[activeKey] || 'Dashboard'}
              </Text>
            </Space>
            <Space size={isMobile ? 4 : 'small'}>
              <Button
                icon={isDark ? <SunOutlined /> : <MoonOutlined />}
                onClick={() => setIsDark((d) => !d)}
                title={isDark ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
              />
              <Button
                type="primary"
                icon={<PlusOutlined />}
                onClick={() => setCreateOpen(true)}
                title="Deploy Project"
              >
                {!isMobile && 'Deploy Project'}
              </Button>
              <Button
                icon={<GithubOutlined />}
                onClick={() => setGithubOpen(true)}
                title={githubConnected ? 'GitHub Connected' : 'Connect GitHub'}
              >
                {!isMobile && (githubConnected ? 'GitHub Connected' : 'Connect GitHub')}
              </Button>
              <Button
                icon={<ReloadOutlined />}
                onClick={fetchDashboardData}
                loading={loading}
                title="Refresh"
              >
                {!isMobile && 'Refresh'}
              </Button>
            </Space>
          </Header>
          <Content style={{ margin: '24px' }}>
            {activeKey === 'overview' && (
              <OverviewPage
                projects={activeProjects}
                machines={[]}
                metricsPayload={metricsPayload}
                metricsAvailable={metricsLoaded}
                metricsError={metricsError}
                onRefresh={fetchDashboardData}
                onNavigate={(key) => {
                  if (key === 'ai') setAiOpen(true);
                  else setActiveKey(key);
                }}
                onOpenCreate={() => setCreateOpen(true)}
                onOpenConnectMachine={() => setActiveKey('settings')}
              />
            )}
            {activeKey === 'projects' && (
              <ProjectsPage
                projects={activeProjects}
                deployments={deployments}
                loading={loading}
                onOpenCreate={() => setCreateOpen(true)}
                onAction={handleProjectAction}
                onOpenLogs={openProjectLogs}
                onUpdateProject={handleUpdateProject}
                mode="projects"
              />
            )}
            {activeKey === 'resources' && (
              <Space direction="vertical" size="large" style={{ width: '100%' }}>
                <Card
                  title="Databases & Core Services"
                  extra={
                    <Button size="small" icon={<SafetyCertificateOutlined />} onClick={() => setActiveKey('settings')}>
                      Manage Secrets
                    </Button>
                  }
                >
                  <Space direction="vertical" size="small" style={{ width: '100%' }}>
                    <Space wrap>
                      <Tag color={metricsPayload.metrics?.postgresUp !== false ? 'green' : 'red'}>
                        PostgreSQL {metricsPayload.metrics?.postgresUp !== false ? 'UP' : 'DOWN'}
                      </Tag>
                      <Tag color={metricsPayload.metrics?.caddyUp !== false ? 'green' : 'red'}>
                        Caddy {metricsPayload.metrics?.caddyUp !== false ? 'UP' : 'DOWN'}
                      </Tag>
                      <Tag color="blue">Control Plane UP</Tag>
                    </Space>
                    <Text>
                      <strong>PostgreSQL URL:</strong>{' '}
                      <Text copyable>postgresql://postgres@127.0.0.1:5432/postgres</Text>
                    </Text>
                  </Space>
                </Card>
                <Card title="Hosted Projects & Services">
                  <Space direction="vertical" size="small" style={{ width: '100%' }}>
                    {activeProjects.length === 0 ? (
                      <Text type="secondary">No active projects running.</Text>
                    ) : (
                      activeProjects.map((p) => (
                        <div
                          key={p.id}
                          style={{
                            display: 'flex',
                            justifyContent: 'space-between',
                            alignItems: 'center',
                            padding: '6px 0',
                            borderBottom: `1px solid ${isDark ? '#1f222d' : '#f1f5f9'}`,
                          }}
                        >
                          <Space>
                            <Text strong>{p.name}</Text>
                            <Tag>{p.stack || 'app'}</Tag>
                            {p.port ? <Tag color="blue">:{p.port}</Tag> : null}
                          </Space>
                          <Tag color={p.serviceState === 'active' ? 'green' : 'orange'}>
                            {(p.serviceState || 'inactive').toUpperCase()}
                          </Tag>
                        </div>
                      ))
                    )}
                  </Space>
                </Card>
              </Space>
            )}
            {activeKey === 'history' && (
              <ProjectsPage
                projects={activeProjects}
                deployments={deployments}
                loading={loading}
                onOpenCreate={() => setCreateOpen(true)}
                onAction={handleProjectAction}
                onOpenLogs={openProjectLogs}
                onUpdateProject={handleUpdateProject}
                mode="history"
              />
            )}
            {activeKey === 'trash' && (
              <DataTable<Project>
                rowKey="id"
                dataSource={trashedProjects}
                loading={loading}
                searchPlaceholder="Search trash..."
                filterFn={(p, q) =>
                  p.name.toLowerCase().includes(q) || (p.host || '').toLowerCase().includes(q)
                }
                emptyText="Trash is empty"
                columns={[
                  { title: 'Project', dataIndex: 'name', key: 'name', render: (n: string) => <Text strong>{n}</Text> },
                  { title: 'Domain', dataIndex: 'host', key: 'host', render: (h: string) => h || '—' },
                  {
                    title: 'Deleted At',
                    dataIndex: 'deletedAt',
                    key: 'deletedAt',
                    render: (d: string) => (d ? new Date(d).toLocaleString() : '—'),
                  },
                  {
                    title: 'Status',
                    key: 'status',
                    render: () => <Tag color="orange">TRASHED</Tag>,
                  },
                  {
                    title: 'Actions',
                    key: 'actions',
                    render: (_: unknown, record: Project) => (
                      <Space>
                        <Button size="small" icon={<UndoOutlined />} onClick={() => handleProjectAction(record.id, 'restore')}>
                          Restore
                        </Button>
                        <Popconfirm
                          title={`Permanently delete ${record.name}?`}
                          description="This will remove all project files, systemd service, and Caddy config from the VM."
                          onConfirm={() => handleProjectAction(record.id, 'purge')}
                          okText="Delete Permanently"
                          okButtonProps={{ danger: true }}
                        >
                          <Button size="small" danger icon={<DeleteOutlined />}>
                            Delete Permanently
                          </Button>
                        </Popconfirm>
                      </Space>
                    ),
                  },
                ]}
              />
            )}
            {activeKey === 'terminal' && <TerminalConsole />}
            {activeKey === 'settings' && (
              <Tabs
                items={[
                  {
                    key: 'domains',
                    label: (
                      <span>
                        <GlobalOutlined /> Domains
                      </span>
                    ),
                    children: <DomainsPage metricsPayload={metricsPayload} onRefresh={fetchDashboardData} />,
                  },
                  {
                    key: 'keys',
                    label: (
                      <span>
                        <KeyOutlined /> API Keys
                      </span>
                    ),
                    children: (
                      <Space direction="vertical" size="large" style={{ width: '100%', maxWidth: 600 }}>
                        <Card title="AI Settings">
                          <Form
                            form={aiKeyForm}
                            layout="vertical"
                            initialValues={{ provider: 'groq', model: 'openai/gpt-oss-120b', apiKey: '' }}
                            onFinish={async (vals) => {
                              const res = await fetch('/api/ai/config', {
                                method: 'POST',
                                headers: { 'Content-Type': 'application/json' },
                                body: JSON.stringify(vals),
                              });
                              if (res.ok) message.success('AI key & config saved');
                              else message.error('Failed to save AI config');
                            }}
                          >
                            <Form.Item name="provider" label="Provider">
                              <Select
                                onChange={(val) => loadAiModels(val)}
                                options={[
                                  { value: 'groq', label: 'Groq (Free Tier)' },
                                  { value: 'apinex', label: 'APInex (Free Models)' },
                                  { value: 'opencode', label: 'OpenCode' },
                                  { value: 'openai', label: 'OpenAI' },
                                  { value: 'anthropic', label: 'Anthropic' },
                                ]}
                              />
                            </Form.Item>
                            <Form.Item name="apiKey" label="API Key">
                              <Input.Password
                                placeholder="gsk_... or sk_..."
                                onBlur={(e) => loadAiModels(undefined, e.target.value)}
                              />
                            </Form.Item>
                            <Form.Item name="model" label="Active Model">
                              <Select
                                showSearch
                                loading={aiModelsLoading}
                                placeholder="Select active model"
                                options={aiModels.map((m) => ({ value: m, label: m }))}
                              />
                            </Form.Item>
                            <Space>
                              <Button onClick={() => loadAiModels()} loading={aiModelsLoading}>
                                Refresh Models
                              </Button>
                              <Button type="primary" htmlType="submit">Save AI Key</Button>
                            </Space>
                          </Form>
                        </Card>
                        <Card
                          title={
                            <Space>
                              <span>GitHub Personal Access Token</span>
                              {githubConnected && <Tag color="success">Connected</Tag>}
                            </Space>
                          }
                        >
                          {githubStatusError && (
                            <Text type="danger" style={{ display: 'block', marginBottom: 12 }}>
                              {githubStatusError}
                            </Text>
                          )}
                          {githubConnected && (
                            <Text type="secondary" style={{ display: 'block', marginBottom: 12 }}>
                              Repositories are fetched automatically when you connect.
                            </Text>
                          )}
                          <Form layout="vertical" onFinish={handleConnectGithub}>
                            <Form.Item
                              name="token"
                              label="GitHub Token"
                              rules={githubConnected ? [] : [{ required: true, message: 'GitHub token is required' }]}
                            >
                              <Input.Password placeholder={githubConnected ? 'Leave blank to keep the current token' : 'github_pat_...'} />
                            </Form.Item>
                            <Button type="primary" htmlType="submit">
                              {githubConnected ? 'Update GitHub Token' : 'Save GitHub Token'}
                            </Button>
                          </Form>
                        </Card>
                      </Space>
                    ),
                  },
                  {
                    key: 'secrets',
                    label: (
                      <span>
                        <SafetyCertificateOutlined /> Secret Manager
                      </span>
                    ),
                    children: <SecretManagerPage />,
                  },
                  {
                    key: 'trash-retention',
                    label: (
                      <span>
                        <DeleteOutlined /> Auto-Cleanup
                      </span>
                    ),
                    children: (
                      <Card title="Trash Retention Policy" style={{ maxWidth: 480 }}>
                        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
                          <Text type="secondary">
                            Automatically purge trashed projects after:
                          </Text>
                          <Select
                            value={trashRetentionDays}
                            style={{ width: 220 }}
                            onChange={(val) => {
                              setTrashRetentionDays(val);
                              localStorage.setItem('nv-trash-retention', String(val));
                              message.success(`Trash retention set to ${val} day(s)`);
                            }}
                            options={[
                              { value: 1, label: '1 day' },
                              { value: 3, label: '3 days' },
                              { value: 7, label: '7 days' },
                              { value: 30, label: '30 days' },
                            ]}
                          />
                        </Space>
                      </Card>
                    ),
                  },
                ]}
              />
            )}
            {activeKey === 'ai' && (
              <AiAssistantPage metricsPayload={metricsPayload} onRefresh={fetchDashboardData} />
            )}
          </Content>
        </Layout>
      </Layout>

      <Modal
        title="Import or Create Project"
        open={createOpen}
        onCancel={() => setCreateOpen(false)}
        onOk={() => createForm.submit()}
        okText="Create & Deploy"
      >
        <Form form={createForm} layout="vertical" onFinish={handleCreateProject}>
          <Form.Item name="name" label="Project Name" rules={[{ required: true, message: 'Project name is required' }]}>
            <Input placeholder="my-app" />
          </Form.Item>
          {githubConnected && (
            <Space direction="vertical" size="small" style={{ display: 'flex', marginBottom: 16 }}>
              <Text strong>Choose a repository from your GitHub account</Text>
              <Select
                showSearch
                allowClear
                loading={githubReposLoading}
                placeholder="Select a GitHub repository"
                optionFilterProp="label"
                options={githubRepos.map((repo) => ({
                  value: repo.clone_url,
                  label: `${repo.full_name}${repo.private ? ' (private)' : ''}`,
                }))}
                onChange={(repoUrl) => {
                  const repository = githubRepos.find((repo) => repo.clone_url === repoUrl);
                  if (repository) {
                    createForm.setFieldsValue({
                      name: repository.full_name.split('/').pop() || repository.full_name,
                      repo_url: repository.clone_url,
                      branch: repository.default_branch || 'main',
                    });
                  } else {
                    createForm.setFieldValue('repo_url', undefined);
                  }
                }}
              />
              <Space>
                <Button
                  icon={<ReloadOutlined />}
                  onClick={() => void loadGitHubRepos()}
                  loading={githubReposLoading}
                >
                  Refresh repositories
                </Button>
                {githubReposError && <Text type="danger">{githubReposError}</Text>}
                {!githubReposLoading && !githubReposError && githubRepos.length === 0 && (
                  <Text type="secondary">No repositories found for this token.</Text>
                )}
              </Space>
            </Space>
          )}
          <Form.Item name="repo_url" label="GitHub / Git Repository URL" rules={[{ required: true, message: 'Repository URL is required' }]}>
            <Input placeholder="https://github.com/user/repo.git" />
          </Form.Item>
          <Form.Item name="branch" label="Branch" initialValue="main">
            <Input />
          </Form.Item>
          <Form.Item name="domain" label="Domain (optional, for Caddy HTTPS)">
            <Input placeholder="app.example.com" />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={githubConnected ? 'GitHub Connected' : 'Connect GitHub'}
        open={githubOpen}
        onCancel={() => setGithubOpen(false)}
        onOk={() => githubForm.submit()}
        okText={githubConnected ? 'Update Token' : 'Save Token'}
      >
        {githubConnected && !githubReposError && (
          <Text type="success" style={{ display: 'block', marginBottom: 16 }}>
            {githubReposLoading
              ? 'Connected. Loading repositories...'
              : `Connected. ${githubRepos.length} repositories loaded and ready to select.`}
          </Text>
        )}
        {githubReposError && <Text type="danger">{githubReposError}</Text>}
        {githubStatusError && <Text type="danger">{githubStatusError}</Text>}
        <Form form={githubForm} layout="vertical" onFinish={handleConnectGithub}>
          <Form.Item
            name="token"
            label="GitHub Personal Access Token"
            rules={githubConnected ? [] : [{ required: true, message: 'GitHub token is required' }]}
          >
            <Input.Password placeholder={githubConnected ? 'Leave blank to keep the current token' : 'github_pat_...'} />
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

      {aiOpen && (
        <div
          style={{
            position: 'fixed',
            right: isMobile ? 12 : 24,
            bottom: isMobile ? 76 : 84,
            width: isMobile ? 'calc(100vw - 24px)' : 420,
            height: 540,
            maxHeight: '78vh',
            zIndex: 1001,
            borderRadius: 16,
            overflow: 'hidden',
            boxShadow: '0 24px 60px rgba(0, 0, 0, 0.45)',
          }}
        >
          <AiAssistantPage
            metricsPayload={metricsPayload}
            onRefresh={fetchDashboardData}
            onClose={() => setAiOpen(false)}
          />
        </div>
      )}

      <FloatButton
        type="primary"
        icon={aiOpen ? <CloseOutlined /> : <RobotOutlined />}
        tooltip="AI Deploy Assistant"
        onClick={() => setAiOpen((v) => !v)}
        style={{ right: 24, bottom: 24, zIndex: 1000 }}
      />
    </ConfigProvider>
  );
};

export default App;
