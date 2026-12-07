import React, { useEffect, useState } from 'react';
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
} from '@ant-design/icons';
import { Card, FloatButton, Grid, Popconfirm, Select, Tabs, Tag } from 'antd';
import type { DeploymentRecord, MetricsPayload, Project } from './types';
import { OverviewPage } from './components/OverviewPage';
import { ProjectsPage } from './components/ProjectsPage';
import { DomainsPage } from './components/DomainsPage';
import { AiAssistantPage } from './components/AiAssistantPage';
import { DataTable } from './components/DataTable';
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
  history: 'Deployment & Rollback History',
  trash: 'Trash',
  terminal: 'VM Terminal',
  settings: 'Settings',
  ai: 'AI Deploy Assistant',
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
  const [activeKey, setActiveKey] = useState('overview');
  const [projects, setProjects] = useState<Project[]>([]);
  const [deployments, setDeployments] = useState<DeploymentRecord[]>([]);
  const [metricsPayload, setMetricsPayload] = useState<MetricsPayload>({} as MetricsPayload);
  const [loading, setLoading] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [githubOpen, setGithubOpen] = useState(false);
  const [aiOpen, setAiOpen] = useState(false);

  const [termCmd, setTermCmd] = useState('');
  const [termRunning, setTermRunning] = useState(false);
  const [termHistory, setTermHistory] = useState<string[]>([]);
  const [termHistIdx, setTermHistIdx] = useState(-1);
  const [termLog, setTermLog] = useState<string[]>([
    'NanoVercel VM Terminal — connected to host shell (/api/terminal/exec)',
  ]);

  const [logsOpen, setLogsOpen] = useState(false);
  const [logsProject, setLogsProject] = useState<Project | null>(null);
  const [logsContent, setLogsContent] = useState('');
  const [logsLoading, setLogsLoading] = useState(false);

  const [createForm] = Form.useForm();
  const [githubForm] = Form.useForm();

  const fetchDashboardData = async () => {
    setLoading(true);
    try {
      const metRes = await fetch('/api/metrics');
      if (metRes.ok) {
        const m: MetricsPayload = await metRes.json();
        setMetricsPayload(m);
        if (Array.isArray(m.projects)) {
          setProjects(m.projects);
        }
        if (Array.isArray(m.deployments)) {
          setDeployments(m.deployments);
        }
      }
    } catch {
      message.error('Failed to load dashboard data');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (!isMobile) {
      setMobileNavOpen(false);
    }
  }, [isMobile]);

  useEffect(() => {
    fetchDashboardData();
    const timer = setInterval(async () => {
      try {
        const res = await fetch('/api/metrics');
        if (!res.ok) return;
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
        if (Array.isArray(m.projects)) setProjects(m.projects);
        if (Array.isArray(m.deployments)) setDeployments(m.deployments);
      } catch {
        // silent background poll
      }
    }, 1000);
    return () => clearInterval(timer);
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

  const handleConnectGithub = async (values: { token: string }) => {
    try {
      const res = await fetch('/api/github/config', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(values),
      });
      if (res.ok) {
        message.success('GitHub connected');
        setGithubOpen(false);
        githubForm.resetFields();
      } else {
        message.error('Failed to connect GitHub');
      }
    } catch {
      message.error('GitHub connection failed');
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

  const activeProjects = projects.filter((p) => !p.deletedAt);
  const trashedProjects = projects.filter((p) => !!p.deletedAt);

  const runTerminalCmd = async (override?: string) => {
    const cmd = (override ?? termCmd).trim();
    if (!cmd) return;
    if (cmd === 'clear') {
      setTermLog([]);
      if (!override) setTermCmd('');
      return;
    }
    setTermHistory((prev) => [cmd, ...prev.slice(0, 49)]);
    setTermHistIdx(-1);
    setTermLog((prev) => [...prev, `> ${cmd}`]);
    if (!override) setTermCmd('');
    setTermRunning(true);
    try {
      const res = await fetch('/api/terminal/exec', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ cmd }),
      });
      const data = await res.json().catch(() => ({}));
      const out = data.output || data.stdout || data.error || JSON.stringify(data);
      if (out) {
        setTermLog((prev) => [...prev, String(out).trimEnd()]);
      }
    } catch {
      setTermLog((prev) => [...prev, 'Error: failed to execute command']);
    } finally {
      setTermRunning(false);
    }
  };

  const navItems = [
    { key: 'overview', icon: <DashboardOutlined />, label: 'Overview' },
    { key: 'projects', icon: <ProjectOutlined />, label: 'Projects' },
    { key: 'history', icon: <HistoryOutlined />, label: 'History' },
    { key: 'trash', icon: <DeleteOutlined />, label: `Trash (${trashedProjects.length})` },
    { key: 'terminal', icon: <CodeOutlined />, label: 'Terminal' },
    { key: 'settings', icon: <SettingOutlined />, label: 'Settings' },
  ];

  return (
    <ConfigProvider theme={isDark ? darkTheme : lightTheme}>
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
            <div style={{ padding: '20px 16px', textAlign: 'center' }}>
              <Title level={4} style={{ margin: 0 }}>
                NanoVercel
              </Title>
              <Text type="secondary" style={{ fontSize: 12 }}>
                Open Self-Hosted Deploy
              </Text>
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
                title="Connect GitHub"
              >
                {!isMobile && 'Connect GitHub'}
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
            {activeKey === 'terminal' && (
              <div
                style={{
                  background: '#1e222a',
                  border: '1px solid #2c313c',
                  borderRadius: 10,
                  overflow: 'hidden',
                  fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
                }}
              >
                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    flexWrap: 'wrap',
                    gap: 8,
                    padding: '6px 12px',
                    background: '#161920',
                    borderBottom: '1px solid #2c313c',
                    fontSize: 12,
                  }}
                >
                  <Space size={0}>
                    <span style={{ background: '#3b82f6', color: '#fff', padding: '2px 10px', borderRadius: '4px 0 0 4px', fontWeight: 600 }}>
                      ~/nanovercel
                    </span>
                    <span style={{ background: '#d97706', color: '#fff', padding: '2px 10px', borderRadius: '0 4px 4px 0', fontWeight: 600 }}>
                      on main
                    </span>
                  </Space>
                  <Space size={8}>
                    <span style={{ color: '#22c55e' }}>✓</span>
                    <span style={{ background: '#e2e8f0', color: '#0f172a', padding: '2px 8px', borderRadius: 4, fontWeight: 600 }}>
                      at {new Date().toLocaleTimeString()}
                    </span>
                    <Button size="small" onClick={() => setTermLog([])}>
                      Clear
                    </Button>
                  </Space>
                </div>

                <div style={{ padding: '10px 14px', minHeight: 340, maxHeight: 480, overflowY: 'auto', color: '#e5e7eb', fontSize: 13, lineHeight: 1.6 }}>
                  {termLog.map((line, i) => (
                    <div key={i} style={{ display: 'flex', gap: 12, whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
                      <span style={{ color: '#6b7280', minWidth: 28, textAlign: 'right', userSelect: 'none' }}>{i + 1}</span>
                      <span style={{ color: line.startsWith('>') ? '#f8fafc' : '#cbd5e1', fontWeight: line.startsWith('>') ? 600 : 400 }}>
                        {line}
                      </span>
                    </div>
                  ))}
                </div>

                <div style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '8px 14px', borderTop: '1px solid #2c313c', background: '#161920' }}>
                  <span style={{ color: '#22c55e', fontWeight: 700 }}>&gt;</span>
                  <Input
                    variant="borderless"
                    style={{ color: '#f8fafc', fontFamily: 'inherit', padding: 0 }}
                    value={termCmd}
                    onChange={(e) => setTermCmd(e.target.value)}
                    onPressEnter={() => runTerminalCmd()}
                    onKeyDown={(e) => {
                      if (e.key === 'ArrowUp' && termHistory.length > 0) {
                        e.preventDefault();
                        const nextIdx = Math.min(termHistIdx + 1, termHistory.length - 1);
                        setTermHistIdx(nextIdx);
                        setTermCmd(termHistory[nextIdx]);
                      } else if (e.key === 'ArrowDown') {
                        e.preventDefault();
                        const nextIdx = termHistIdx - 1;
                        if (nextIdx < 0) {
                          setTermHistIdx(-1);
                          setTermCmd('');
                        } else {
                          setTermHistIdx(nextIdx);
                          setTermCmd(termHistory[nextIdx]);
                        }
                      }
                    }}
                    placeholder="Type command and press Enter (Up/Down for history)..."
                    disabled={termRunning}
                  />
                  <Button type="primary" size="small" loading={termRunning} onClick={() => runTerminalCmd()}>
                    Run
                  </Button>
                </div>
              </div>
            )}
            {activeKey === 'settings' && (
              <Tabs
                items={[
                  {
                    key: 'domains',
                    label: (
                      <span>
                        <GlobalOutlined /> Domains &amp; Caddy
                      </span>
                    ),
                    children: <DomainsPage metricsPayload={metricsPayload} onRefresh={fetchDashboardData} />,
                  },
                  {
                    key: 'keys',
                    label: (
                      <span>
                        <KeyOutlined /> Secrets &amp; Keys
                      </span>
                    ),
                    children: (
                      <Space direction="vertical" size="large" style={{ width: '100%', maxWidth: 600 }}>
                        <Card title="AI Provider & API Key">
                          <Form
                            layout="vertical"
                            initialValues={{ provider: 'groq', model: 'llama-3.3-70b-versatile', apiKey: '' }}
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
                                options={[
                                  { value: 'groq', label: 'Groq (Free Tier)' },
                                  { value: 'opencode', label: 'OpenCode' },
                                  { value: 'openai', label: 'OpenAI' },
                                  { value: 'anthropic', label: 'Anthropic' },
                                ]}
                              />
                            </Form.Item>
                            <Form.Item name="model" label="Model">
                              <Input placeholder="llama-3.3-70b-versatile" />
                            </Form.Item>
                            <Form.Item name="apiKey" label="API Key">
                              <Input.Password placeholder="gsk_... or sk_..." />
                            </Form.Item>
                            <Button type="primary" htmlType="submit">Save AI Key</Button>
                          </Form>
                        </Card>
                        <Card title="GitHub Personal Access Token">
                          <Form layout="vertical" onFinish={handleConnectGithub}>
                            <Form.Item name="token" label="GitHub Token" rules={[{ required: true }]}>
                              <Input.Password placeholder="ghp_..." />
                            </Form.Item>
                            <Button type="primary" htmlType="submit">Save GitHub Token</Button>
                          </Form>
                        </Card>
                      </Space>
                    ),
                  },
                  {
                    key: 'trash-retention',
                    label: (
                      <span>
                        <DeleteOutlined /> Trash Retention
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
        title="Connect GitHub"
        open={githubOpen}
        onCancel={() => setGithubOpen(false)}
        onOk={() => githubForm.submit()}
        okText="Save Token"
      >
        <Form form={githubForm} layout="vertical" onFinish={handleConnectGithub}>
          <Form.Item
            name="token"
            label="GitHub Personal Access Token"
            rules={[{ required: true, message: 'GitHub token is required' }]}
          >
            <Input.Password placeholder="ghp_..." />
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

      <Drawer
        title="AI Deploy Assistant"
        open={aiOpen}
        onClose={() => setAiOpen(false)}
        width={isMobile ? '100%' : 560}
      >
        <AiAssistantPage metricsPayload={metricsPayload} onRefresh={fetchDashboardData} />
      </Drawer>

      <FloatButton
        type="primary"
        icon={<RobotOutlined />}
        tooltip="AI Deploy Assistant"
        onClick={() => setAiOpen(true)}
        style={{ right: 24, bottom: 24 }}
      />
    </ConfigProvider>
  );
};

export default App;
