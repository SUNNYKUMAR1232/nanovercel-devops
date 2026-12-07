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
  Badge,
} from 'antd';
import {
  DashboardOutlined,
  ProjectOutlined,
  GlobalOutlined,
  RobotOutlined,
  ReloadOutlined,
  GithubOutlined,
  CloudServerOutlined,
  DeleteOutlined,
  UndoOutlined,
} from '@ant-design/icons';
import { Card, Popconfirm, Table, Tag } from 'antd';
import type { DeploymentRecord, MachineRecord, MetricsPayload, Project } from './types';
import { OverviewPage } from './components/OverviewPage';
import { ProjectsPage } from './components/ProjectsPage';
import { MachinesPage } from './components/MachinesPage';
import { DomainsPage } from './components/DomainsPage';
import { AiAssistantPage } from './components/AiAssistantPage';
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
  trash: 'Trash (Auto-purged after 3 days)',
  machines: 'Connected Machines',
  domains: 'Domains & Caddy SSL',
  ai: 'AI Deploy Assistant',
};

const App: React.FC = () => {
  const [activeKey, setActiveKey] = useState('overview');
  const [projects, setProjects] = useState<Project[]>([]);
  const [machines, setMachines] = useState<MachineRecord[]>([]);
  const [deployments, setDeployments] = useState<DeploymentRecord[]>([]);
  const [metricsPayload, setMetricsPayload] = useState<MetricsPayload>({} as MetricsPayload);
  const [loading, setLoading] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [githubOpen, setGithubOpen] = useState(false);

  const [logsOpen, setLogsOpen] = useState(false);
  const [logsProject, setLogsProject] = useState<Project | null>(null);
  const [logsContent, setLogsContent] = useState('');
  const [logsLoading, setLogsLoading] = useState(false);

  const [createForm] = Form.useForm();
  const [githubForm] = Form.useForm();

  const fetchDashboardData = async () => {
    setLoading(true);
    try {
      const [metRes, machRes] = await Promise.all([
        fetch('/api/metrics'),
        fetch('/api/machines'),
      ]);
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
      if (machRes.ok) {
        const machData = await machRes.json();
        setMachines(Array.isArray(machData) ? machData : machData.machines || []);
      }
    } catch {
      message.error('Failed to load dashboard data');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchDashboardData();
  }, []);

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
  const runningCount = activeProjects.filter((p) => p.serviceState === 'running' || p.serviceState === 'active').length;

  return (
    <ConfigProvider theme={darkTheme}>
      <Layout style={{ minHeight: '100vh' }}>
        <Sider breakpoint="lg" collapsedWidth="0" style={{ borderRight: '1px solid #1f222d' }}>
          <div style={{ padding: '20px 16px', textAlign: 'center' }}>
            <Title level={4} style={{ color: '#fff', margin: 0 }}>
              NanoVercel
            </Title>
            <Text type="secondary" style={{ fontSize: 12 }}>
              Open Self-Hosted Deploy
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
              { key: 'trash', icon: <DeleteOutlined />, label: `Trash (${trashedProjects.length})` },
              { key: 'machines', icon: <CloudServerOutlined />, label: 'Machines' },
              { key: 'domains', icon: <GlobalOutlined />, label: 'Domains & Caddy' },
              { key: 'ai', icon: <RobotOutlined />, label: 'AI Assistant' },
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
              <Badge status="processing" text={`${runningCount}/${activeProjects.length} running`} />
            </Space>
            <Space>
              <Button icon={<GithubOutlined />} onClick={() => setGithubOpen(true)}>
                Connect GitHub
              </Button>
              <Button icon={<ReloadOutlined />} onClick={fetchDashboardData} loading={loading}>
                Refresh
              </Button>
            </Space>
          </Header>
          <Content style={{ margin: '24px' }}>
            {activeKey === 'overview' && (
              <OverviewPage
                projects={activeProjects}
                machines={machines}
                metricsPayload={metricsPayload}
                onNavigate={setActiveKey}
                onOpenCreate={() => setCreateOpen(true)}
                onOpenConnectMachine={() => setActiveKey('domains')}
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
              />
            )}
            {activeKey === 'trash' && (
              <Card title="Trashed Projects (Auto-deleted after 3 days)">
                <Table
                  rowKey="id"
                  dataSource={trashedProjects}
                  loading={loading}
                  locale={{ emptyText: 'Trash is empty' }}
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
              </Card>
            )}
            {activeKey === 'machines' && <MachinesPage />}
            {activeKey === 'domains' && (
              <DomainsPage metricsPayload={metricsPayload} onRefresh={fetchDashboardData} />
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
    </ConfigProvider>
  );
};

export default App;
