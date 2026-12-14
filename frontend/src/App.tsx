import { applicationNames, createApplications, type Application } from './projectBatch';
import { publishedPort } from './deploymentMode';
import { RepositoryPreview } from './components/projects/RepositoryPreview';
import { AssistantMark } from './components/assistant/AssistantMark';
import { PageLoader } from './components/shared/PageLoader'
import { openRouterModel } from './assistantStream'
import { AdminUsers, EmailPreferences } from './components/admin/AdminUsers';
import { animateHeading, animatePage } from './pageMotion';
import { DeploymentMachine } from './components/projects/DeploymentMachine';
import { ProjectAlerts } from './components/projects/ProjectAlerts';
import { useFleet } from './useFleet';
import { MachinesPage } from './components/machines/MachinesPage';
import { ConnectMachineModal } from './components/machines/ConnectMachineModal';
import { DeleteProject } from './components/projects/DeleteProject';
import './components/machines/machines.css';
import './components/projects/createProject.css';
import { controlPlane, projectList } from './projectList';
import React, { useCallback, useEffect, useState } from 'react';
import {
  Layout,
  Checkbox,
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
  Drawer,
} from 'antd';
import {
  LogoutOutlined,
  BarChartOutlined,
  DashboardOutlined,
  ApartmentOutlined,
  ProjectOutlined,
  GlobalOutlined,
  DownOutlined,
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
  SafetyCertificateOutlined,
  DatabaseOutlined,
  CloudDownloadOutlined,
} from '@ant-design/icons';
import { Avatar, Card, Dropdown, Grid, Popconfirm, Select, Tabs, Tag } from 'antd';
import type { DeploymentRecord, MetricsPayload, Project } from './types';
import { ProjectsPage } from './components/projects/ProjectsPage';
import { DomainsPage } from './components/domains/DomainsPage';
import { AiAssistantPage } from './components/assistant/AiAssistantPage';
import { DataTable } from './components/shared/DataTable';
import { TerminalConsole } from './components/terminal/TerminalConsole';
import { githubAuthError } from './githubAuthError';
import { SecretManagerPage } from './components/secrets/SecretManagerPage';
import { BackupManagerPage } from './components/backups/BackupManagerPage';
import { EnvFileUpload } from './components/projects/EnvFileUpload';
import './index.css';
import './shell.css';

const OverviewPage = React.lazy(() => import('./components/overview/OverviewPage'));
const AnalyticsView = React.lazy(() =>
  import('./pages/AnalyticsView').then(({ AnalyticsView }) => ({ default: AnalyticsView })),
);


const { Header, Sider, Content } = Layout;
const { Text } = Typography;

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
  overview: 'Overview',
  analytics: 'Web Analytics',
  projects: 'Projects',
  resources: 'Machine Resources',
  history: 'Deployment History',
  trash: 'Trash',
  terminal: 'Terminal',
  backups: 'Project Backups',
  settings: 'Settings',
  ai: 'AI Deploy Assistant',
};

type GitHubRepository = {
  full_name: string;
  clone_url: string;
  default_branch: string;
  private: boolean;
};

const VALID_TABS = new Set(['overview', 'analytics', 'projects', 'resources', 'history', 'trash', 'terminal', 'backups', 'settings']);

const getTabFromHash = (): string => {
  if (typeof window === 'undefined') return 'overview';
  const raw = window.location.hash.replace(/^#\/?/, '').trim();
  return VALID_TABS.has(raw) ? raw : 'overview';
};

type AppProps = {
  account: string; email?: string; role?: string; workspace?: string;
  admin: boolean; emailPreferences: boolean; isDark: boolean; toggleTheme: () => void;
};
const App: React.FC<AppProps> = ({ isDark, toggleTheme, admin, emailPreferences, account, email, role, workspace }) => {
  const screens = Grid.useBreakpoint();
  const isMobile = !screens.lg;
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [trashRetentionDays, setTrashRetentionDays] = useState<number>(() => {
    if (typeof window !== 'undefined') {
      return Number(localStorage.getItem('nv-trash-retention') || '3');
    }
    return 3;
  });
  const [analyticsProject, setAnalyticsProject] = useState('');
  const openAnalytics = (project: Project) => {
    setAnalyticsProject(project.id);
    setActiveKey('analytics');
  };
  const [activeKey, setActiveKey] = useState<string>(getTabFromHash);
  const [addingMachine, setAddingMachine] = useState(false);

  const [projects, setProjects] = useState<Project[]>([]);
  const [deployments, setDeployments] = useState<DeploymentRecord[]>([]);
  const [metricsPayload, setMetricsPayload] = useState<MetricsPayload>({} as MetricsPayload);
  const [metricsLoaded, setMetricsLoaded] = useState(false);
  const [metricsError, setMetricsError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [creating, setCreating] = useState(false);
  const [createOpen, setCreateOpen] = useState(() => new URLSearchParams(location.search).get('deploy') === '1');
  const fleet = useFleet(createOpen || ['projects', 'history', 'terminal', 'resources', 'overview'].includes(activeKey));
  const [githubOAuth, setGithubOAuth] = useState(false);
  const [githubLogin, setGithubLogin] = useState('');
  const [profileLogin, setProfileLogin] = useState('');
  const [autoWebhook, setAutoWebhook] = useState(false);
  const [githubTab] = useState(() => new URLSearchParams(location.search).has('github'));
  const repoVersion = React.useRef(0);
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
  const [deployOnCreate, setDeployOnCreate] = useState(true);
  const [hookChoice, setHookChoice] = useState<boolean>();
  const [domainChoice, setDomainChoice] = useState<boolean>();
  const creatingCompose = Form.useWatch("deploymentMode", createForm) === "compose";
  const repoInput = Form.useWatch('repo_url', createForm) as string | undefined;
  const nameInput = Form.useWatch('name', createForm) as string | undefined;
  const applications = (Form.useWatch('applications', createForm) as Application[] | undefined) || [];
  const batchNames = applicationNames(nameInput || 'my-app', applications);
  const batch = applications.length > 1;
  const projectSlug = (nameInput || '').trim().toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '');
  const rootDomain = metricsPayload.mainDomain?.trim();
  const useSubdomain = !!rootDomain && (domainChoice ?? true);
  const canInstallHook = !!githubConnected && /^(https:\/\/github\.com\/|git@github\.com:)[\w.-]+\/[\w.-]+\/?$/.test(repoInput?.trim() || '');
  const installHook = canInstallHook && (hookChoice ?? autoWebhook);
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
      github?: { tokenSet?: boolean; autoWebhook?: boolean };
      login?: string;
      profileLogin?: string;
      oauthEnabled?: boolean;
    };
    if (!response.ok) {
      throw new Error(data.error || `GitHub status request failed (HTTP ${response.status})`);
    }
    if (!data.github) {
      throw new Error('GitHub status response was invalid');
    }
    const connected = Boolean(data.github?.tokenSet);
    setGithubConnected(connected);
    setGithubOAuth(!!data.oauthEnabled);
    setGithubLogin(data.login || '');
    setProfileLogin(data.profileLogin ?? data.login ?? '');
    setAutoWebhook(!!data.github.autoWebhook);
    setGithubStatusError(null);
    return connected;
  }, []);

  const loadGitHubRepos = useCallback(async (): Promise<GitHubRepository[] | null> => {
    const version = ++repoVersion.current;
    setGithubReposLoading(true);
    setGithubReposError(null);
    try {
      const response = await fetch('/api/github/repos');
      const data = await response.json() as {
        error?: string;
        repos?: GitHubRepository[];
      };
      if (version !== repoVersion.current) return null;
      if (!response.ok) {
        if (response.status === 401) {
          setGithubConnected(false);
          setGithubRepos([]);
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
      if (version !== repoVersion.current) return null;
      const errorMessage = error instanceof Error ? error.message : 'Could not load GitHub repositories';
      setGithubReposError(errorMessage);
      message.error(errorMessage);
      return null;
    } finally {
      if (version === repoVersion.current) setGithubReposLoading(false);
    }
  }, []);

  useEffect(() => {
    const params = new URLSearchParams(location.search);
    const authError = githubAuthError(params);
    if (authError) message.error(authError, 10);
    if (params.has('login') || params.has('github') || params.has('deploy')) {
      history.replaceState(null, '', location.pathname + location.hash);
    }
    const timer = window.setTimeout(() => void loadGitHubStatus()
      .catch((error) => {
        const errorMessage = error instanceof Error ? error.message : 'Could not load GitHub connection status';
        setGithubStatusError(errorMessage);
      }), 0);
    return () => window.clearTimeout(timer);
  }, [loadGitHubStatus]);

  useEffect(() => {
    if (!createOpen || !githubConnected) return;
    const timer = window.setTimeout(() => void loadGitHubRepos(), 0);
    return () => window.clearTimeout(timer);
  }, [createOpen, githubConnected, loadGitHubRepos]);

  useEffect(() => {
    if (typeof window !== 'undefined') {
      const targetHash = `#/${activeKey}`;
      if (window.location.hash !== targetHash) {
        window.history.replaceState(null, '', targetHash);
      }
    }
  }, [activeKey]);

  useEffect(() => {
    if (!admin || (navigator as Navigator & { globalPrivacyControl?: boolean }).globalPrivacyControl) return;
    let pulseTimer: number | undefined;
    let pulse: (() => void) | undefined;
    // A cancelled render or StrictMode remount should not count as a visit.
    const timer = window.setTimeout(() => {
      let visitor = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('');
      try {
        visitor = localStorage.getItem('nv-dashboard-visitor') || visitor;
        localStorage.setItem('nv-dashboard-visitor', visitor);
      } catch { /* Use a temporary identifier when storage is unavailable. */ }
      const send = (heartbeat: boolean) => fetch('/api/analytics/event?project=' + controlPlane.id, {
        method: 'POST', keepalive: true, headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ visitor, heartbeat, hidden: document.hidden, path: '/' + activeKey, referrer: document.referrer ? new URL(document.referrer).origin : '' }),
      }).then(response => {
        if (!heartbeat && response.ok) window.dispatchEvent(new Event('nv-control-plane-view'));
      }).catch(() => {});
      void send(false);
      pulse = () => { if (!document.hidden) void send(true); };
      pulseTimer = window.setInterval(pulse, 20000);
      document.addEventListener('visibilitychange', pulse);
    }, 0);
    return () => {
      window.clearTimeout(timer);
      window.clearInterval(pulseTimer);
      if (pulse) document.removeEventListener('visibilitychange', pulse);
    };
  }, [activeKey, admin]);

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
          if (res.status === 401) { location.replace("/"); return }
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
          if (!m.metrics) return m;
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



  const repairRouting = async (plan: NonNullable<Project['routingRepair']>) => {
    try {
      const response = await fetch('/api/projects/repair-routing', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(plan),
      });
      if (response.ok) {
        message.success('Routing saved. Allow time for the agents to sync, then check the public URL.');
      } else {
        message.error((await response.json().catch(() => null))?.error || 'Could not switch routing.');
      }
    } catch {
      message.error('Could not confirm the switch. Check the active machine before retrying.');
    }
    await fetchDashboardData();
  };

  const handleProjectAction = async (id: string, action: string, commit?: string, deploymentId?: string) => {
    try {
      const res = await fetch('/api/projects/action', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ projectId: id, action, commit, deploymentId }),
      });
      if (res.ok) {
        if (action === 'cancel') message.info('Cancellation requested. Check History for completion.')
        else if (action === 'delete-job') message.success('Job removed from history')
        else if (res.status === 202 && ['start','stop','restart'].includes(action)) message.info('Service action queued. Check History for the result.')
        else if (action === 'purge' && res.status === 202) message.info('Cleanup queued. The project stays in Trash until the machine confirms deletion.')
        else message.success(action === 'optimized-redeploy' ? 'Optimized redeploy queued' : action === 'purge' ? 'Project permanently deleted' : `Action "${action}" triggered`);
        fetchDashboardData();
        return true;
      } else {
        message.error((await res.json().catch(() => null))?.error || `Failed to ${action} project`);
      }
    } catch {
      message.error('Action request failed');
    }
    return false;
  };

  const handleUpdateProject = async (id: string, settings: Record<string, unknown>): Promise<boolean> => {
    try {
      const res = await fetch('/api/projects', {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ projectId: id, ...settings }),
      });
      if (res.ok) {
        message.success('Project updated');
        fetchDashboardData();
        return true;
      } else {
        message.error((await res.json().catch(() => null))?.error || 'Failed to update project');
        return false;
      }
    } catch {
      message.error('Update request failed');
      return false;
    }
  };

  const handleCreateProject = async (values: { name: string; repo_url: string; branch: string; domain: string; machineId: string; startCmd?: string; applications?: Application[]; stack?: string; rootDir?: string; publishDir?: string; envVars?: Array<{ key?: string; value?: string }> }) => {
    if (creating) return;
    setCreating(true);
    try {
      const apps = createForm.getFieldValue('deploymentMode') === 'vm' ? values.applications || [] : [];
      const names = applicationNames(values.name, apps);
      const envVars: Record<string, string> = {};
      for (const entry of values.envVars || []) {
        const key = entry.key?.trim() || '';
        const value = entry.value || '';
        if (key || value) {
          if (!key || !value) throw new Error('Every environment variable needs a name and value.');
          if (Object.prototype.hasOwnProperty.call(envVars, key)) throw new Error(`Duplicate environment variable: ${key}`);
          envVars[key] = value;
        }
      }
      const compose = createForm.getFieldValue('deploymentMode') === 'compose';
      const service = createForm.getFieldValue('composePublicService');
      const mapping = createForm.getFieldValue('composePorts')?.[service];
      const port = publishedPort(mapping);
      if (compose && service && !port) throw new Error('Use a fixed Compose host port between 1024 and 65535.');
      const results = await createApplications(names.map((name, index) => {
        const app = apps[index] || values;
        return {
          ...(compose && {
            generatedSecrets: createForm.getFieldValue('secretNames') ?? [],
            autoAppOrigin: createForm.getFieldValue('autoAppOrigin') === true,
            composeFile: createForm.getFieldValue('composeFile'),
            composePublicService: service,
            migrationServices: createForm.getFieldValue('migrationServices'),
            port,
          }),
          name, repoUrl: values.repo_url, branch: values.branch,
          stack: compose ? 'compose' : app.stack, startCmd: app.stack === 'docker-image' ? values.startCmd : undefined, rootDir: app.rootDir, publishDir: app.publishDir,
          host: useSubdomain || apps.length > 1 ? '' : values.domain,
          autoDeploy: deployOnCreate, autoWebhook: installHook, autoSubdomain: useSubdomain,
          machineId: values.machineId === '__host__' ? '' : values.machineId,
          envVars,
        };
      }));
      const failures: number[] = [];
      results.forEach((result, index) => {
        if (result.status === 'rejected') {
          failures.push(index);
          message.error(names[index] + ' — ' + (result.reason?.message || 'Check Projects before retrying.'), 10);
        } else if (result.value.warning) message.warning(names[index] + ' — ' + result.value.warning, 10);
      });
      const count = results.length - failures.length;
      if (count) message.success(count + (count === 1 ? ' project created' : ' projects created') +
        (deployOnCreate ? ' and queued for deployment.' : '. Deploy manually from Projects.'));
      if (failures.length) {
        if (count) {
          createForm.setFieldsValue({ applications: failures.map(i => apps[i]),
            ...(failures.length === 1 ? { name: names[failures[0]], domain: '' } : {}) });
          fetchDashboardData();
        }
        return;
      }
      setDeployOnCreate(true);
      setHookChoice(undefined);
      setDomainChoice(undefined);
      setCreateOpen(false);
      createForm.resetFields();
      fetchDashboardData();
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Create project failed');
    } finally {
      setCreating(false);
    }
  };

  const updateGithub = async (values?: { token?: string; autoWebhook?: boolean }) => {
    try {
      const response = await fetch('/api/github/config', {
        method: values ? 'POST' : 'DELETE',
        headers: { 'Content-Type': 'application/json' },
        body: values ? JSON.stringify(values) : undefined,
      });
      if (!response.ok) throw new Error((await response.json()).error || 'Could not update GitHub');
      repoVersion.current++;
      setGithubRepos([]);
      setGithubReposError(null);
      setGithubReposLoading(false);
      githubForm.resetFields();
      if (!values) createForm.resetFields();
      await loadGitHubStatus();
      message.success(values ? 'GitHub settings saved' : 'GitHub disconnected from NanoVercel');
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'GitHub update failed');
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

  const signOut = async () => {
    try {
      const res = await fetch('/api/auth/logout', { method: 'POST' });
      if (!res.ok) throw new Error();
      location.replace('/');
    } catch { message.error('Sign out failed. Please retry.'); }
  };
  const themeLabel = isDark ? 'Switch to Light Mode' : 'Switch to Dark Mode';
  const profileName = profileLogin ? '@' + profileLogin : admin ? 'Administrator' : email || account;
  const avatar = (size: number) => <Avatar size={size} className="nv-avatar" alt=""
    src={profileLogin ? `https://github.com/${encodeURIComponent(profileLogin)}.png?size=80` : undefined}>
    {(profileLogin || profileName).slice(0, 1).toUpperCase()}
  </Avatar>;
  const brand = (
    <a href="#/overview" className="nv-wordmark" onClick={() => setMobileNavOpen(false)}>
      <img src="/favicon.svg" width="34" height="34" alt="" />
      NanoVercel
    </a>
  );

  const navItems = [
    { key: 'overview', icon: <DashboardOutlined />, label: 'Overview' },
    { key: 'projects', icon: <ProjectOutlined />, label: 'Projects' },
    { key: 'resources', icon: <DatabaseOutlined />, label: 'Resources' },
    { key: 'analytics', icon: <BarChartOutlined />, label: 'Web Analytics' },
    { key: 'history', icon: <HistoryOutlined />, label: 'History' },
    { key: 'trash', icon: <DeleteOutlined />, label: `Trash (${trashedProjects.length})` },
    { key: 'terminal', icon: <CodeOutlined />, label: 'Terminal' },
    { key: 'backups', icon: <CloudDownloadOutlined />, label: 'Project Backups' },
    { key: 'settings', icon: <SettingOutlined />, label: 'Settings' },
  ];

  return (
    <ConfigProvider theme={isDark ? darkTheme : lightTheme}>
      {addingMachine && <ConnectMachineModal onClose={() => setAddingMachine(false)} onCreated={fleet.reload} />}

      <Layout inert={aiOpen} style={{ minHeight: '100vh' }}>
        {!isMobile && (
          <Sider
            theme={isDark ? 'dark' : 'light'}
            width={220}
            style={{
              background: isDark ? '#11131a' : '#ffffff',
              borderRight: `1px solid ${isDark ? '#1f222d' : '#e2e8f0'}`,
            }}
          >
            <div className="nv-brand-slot">{brand}</div>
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
          title={brand}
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
          <Header className="nv-appbar">
            <div className="nv-location">
              {isMobile
                ? <Button type="text" aria-label="Open navigation" icon={<MenuOutlined />} onClick={() => setMobileNavOpen(true)} />
                : <span className="nv-section-icon">{navItems.find(item => item.key === activeKey)?.icon}</span>}
              <h1 key={activeKey} ref={animateHeading}>{pageTitles[activeKey] || 'Dashboard'}</h1>
            </div>
            <div className="nv-tools">
              {metricsLoaded && <ProjectAlerts key={JSON.stringify([account, workspace])} scope={JSON.stringify([account, workspace])} metrics={metricsPayload} navigate={setActiveKey} />}
              {!isMobile && <>
                <Button type="text" aria-label="Refresh" title="Refresh" icon={<ReloadOutlined />} loading={loading} onClick={fetchDashboardData} />
                <Button type="text" aria-label={themeLabel} title={themeLabel} icon={isDark ? <SunOutlined /> : <MoonOutlined />} onClick={toggleTheme} />
              </>}
              <Button type="primary" className="nv-deploy-action" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}
                aria-label="Deploy Project" title="Deploy Project">
                {isMobile ? 'Deploy' : 'Deploy project'}
              </Button>
              {!isMobile && <span className="nv-rule" />}
              <Dropdown trigger={['click']} placement="bottomRight" classNames={{ root: 'nv-account-menu' }} menu={{
                items: [
                  { type: 'group', label: <div className="nv-profile-info">
                    <div className="nv-account-identity">
                      {avatar(44)}
                      <div>
                        <strong>{profileName}</strong>
                        {email?.includes('@') && email !== profileName && <span>{email}</span>}
                        {(admin || role) && <span className="nv-account-role">
                          <SafetyCertificateOutlined />{admin ? 'Administrator' : role}
                        </span>}
                      </div>
                    </div>
                    {workspace && <div className="nv-account-workspace">
                      <ApartmentOutlined />
                      <div><span>Workspace</span><strong>{workspace}</strong></div>
                    </div>}
                  </div>, children: [
                    { key: 'settings', icon: <SettingOutlined />, label: 'Settings', onClick: () => setActiveKey('settings') },
                  ] },
                  ...(isMobile ? [
                    { key: 'refresh', icon: <ReloadOutlined />, label: 'Refresh', onClick: fetchDashboardData },
                    { key: 'theme', icon: isDark ? <SunOutlined /> : <MoonOutlined />, label: themeLabel, onClick: toggleTheme },
                  ] : []),
                  { type: 'divider' },
                  { key: 'logout', danger: true, icon: <LogoutOutlined />, label: 'Sign out', onClick: signOut },
                ],
              }}>
                <button type="button" className="nv-profile" title={profileName} aria-haspopup="menu" aria-label={'Profile for ' + profileName}>
                  {avatar(32)}
                  {!isMobile && <><span className="nv-profile-name">{profileName}</span><DownOutlined /></>}
                </button>
              </Dropdown>
            </div>
          </Header>
          <Content style={{ margin: '24px', display: 'flex', flexDirection: 'column', minWidth: 0 }}>
            {loading && !metricsLoaded ? (
              <PageLoader label="Loading dashboard" />
            ) : (
            <React.Suspense fallback={<PageLoader label="Loading page" />}>
            <div key={activeKey} data-page={activeKey} ref={animatePage}>
            {activeKey === 'analytics' && (
              <AnalyticsView
                  projects={projectList(activeProjects, '', admin)}
                  selected={analyticsProject}
                  onSelect={setAnalyticsProject}
                />
            )}
            {activeKey === 'overview' && (
              <OverviewPage
                  projects={projectList(activeProjects, '', admin)}
                  machines={fleet.fleet?.machines}
                  canViewHostServices={admin}
                  fleetError={fleet.error}
                  metricsPayload={metricsPayload}
                  metricsAvailable={metricsLoaded}
                  metricsError={metricsError}
                  onNavigate={setActiveKey}
                  onAnalytics={openAnalytics}
                  onOpenCreate={() => setCreateOpen(true)}
                />
            )}
            {activeKey === 'projects' && (
              <ProjectsPage
                canViewSecrets={admin || role === 'owner'}
                projects={activeProjects}
                deployments={deployments}
                loading={loading}
                onOpenCreate={() => setCreateOpen(true)}
                onRepairRouting={repairRouting}
                onAction={handleProjectAction}
                onOpenLogs={openProjectLogs}
                onOpenAnalytics={openAnalytics}
                onUpdateProject={handleUpdateProject}
                source={fleet}
                mode="projects"
              />
            )}
            {activeKey === 'resources' && (
              <MachinesPage source={fleet} metrics={metricsPayload.metrics} metricsError={metricsError}
                onAdd={() => setAddingMachine(true)} onRefresh={() => { fleet.reload(); void fetchDashboardData(); }} />
            )}
            {activeKey === 'history' && (
              <ProjectsPage
                canViewSecrets={admin || role === 'owner'}
                projects={projects}
                deployments={deployments}
                loading={loading}
                onOpenCreate={() => setCreateOpen(true)}
                onRepairRouting={repairRouting}
                onAction={handleProjectAction}
                onOpenLogs={openProjectLogs}
                onOpenAnalytics={openAnalytics}
                onUpdateProject={handleUpdateProject}
                source={fleet}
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
                        <DeleteProject project={record} onDelete={() => handleProjectAction(record.id, 'purge')} />
                      </Space>
                    ),
                  },
                ]}
              />
            )}
            {activeKey === 'terminal' && <TerminalConsole key={JSON.stringify([account, workspace])} scope={JSON.stringify([account, workspace])} source={fleet} />}
            {activeKey === 'backups' && <BackupManagerPage machines={fleet.fleet?.machines || []} includeHost={!!fleet.fleet?.includeHost} />}
            {activeKey === 'settings' && (
              <Tabs defaultActiveKey={githubTab ? 'github' : 'domains'}
                items={[
                  ...(admin ? [{ key: 'users', label: 'Users', children: <AdminUsers /> }] : []),
                  ...(emailPreferences ? [{ key: 'email', label: 'Email preferences', children: <EmailPreferences /> }] : []),
                  {
                    key: 'github', label: <span><GithubOutlined /> GitHub</span>,
                    children: <Card title="GitHub repository access" style={{ maxWidth: 560 }}>
                      <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
                        {githubStatusError && <Text type="danger">{githubStatusError}</Text>}
                        {githubConnected && <>
                          <Space><Tag color="success">Connected</Tag><Text strong>{githubLogin ? '@' + githubLogin : 'Personal access token'}</Text></Space>
                          <Text>Open Deploy project to choose from your authorized repositories.</Text>
                          <Button onClick={() => void updateGithub({ autoWebhook: !autoWebhook })}>
                            {autoWebhook ? 'Disable' : 'Enable'} automatic webhooks for new projects
                          </Button>
                          <Popconfirm title="Disconnect GitHub?" description="Removes your saved repository token. Private deployments will need new authorization. Existing webhooks remain."
                            onConfirm={() => updateGithub()} okText="Disconnect">
                            <Button danger>Disconnect GitHub</Button>
                          </Popconfirm>
                          <Text type="secondary">To revoke the app grant on GitHub, open <a href="https://github.com/settings/applications" target="_blank" rel="noreferrer">Authorized OAuth Apps</a>.</Text>
                        </>}
                        {githubConnected === false && <>
                          {githubOAuth ? <>
                            <Button type="primary" icon={<GithubOutlined />} href="/api/auth/github?link=1">Connect GitHub</Button>
                          </> : <Text type="secondary">OAuth is unavailable on this server. You can connect a personal access token.</Text>}
                          <Form form={githubForm} layout="vertical" onFinish={updateGithub}>
                            <Form.Item name="token" label="Personal access token" rules={[{ required: true, whitespace: true }]}>
                              <Input.Password autoComplete="off" placeholder="GitHub token" />
                            </Form.Item>
                            <Button htmlType="submit">Save token</Button>
                          </Form>
                        </>}
                      </Space>
                    </Card>,
                  },
                  {
                    key: 'domains',
                    label: (
                      <span>
                        <GlobalOutlined /> Domains
                      </span>
                    ),
                    children: <DomainsPage metricsPayload={metricsPayload} onRefresh={fetchDashboardData} />,
                  },
                  ...(admin ? [{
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
                            initialValues={{ provider: metricsPayload.groqAi?.provider || 'groq', model: metricsPayload.groqAi?.model || 'openai/gpt-oss-120b', apiKey: '' }}
                            onFinish={async (vals) => {
                              const res = await fetch('/api/ai/config', {
                                method: 'POST',
                                headers: { 'Content-Type': 'application/json' },
                                body: JSON.stringify(vals),
                              });
                              if (res.ok) {
                                aiKeyForm.setFieldValue('apiKey', '');
                                message.success('AI key & config saved');
                                void fetchDashboardData();
                              } else message.error((await res.json()).error || 'Failed to save AI config');
                            }}
                          >
                            <Form.Item name="provider" label="Provider">
                              <Select
                                onChange={(val) => {
                                  aiKeyForm.setFieldsValue({ apiKey: '', model: val === 'openrouter' ? openRouterModel : undefined });
                                  setAiModels(val === 'openrouter' ? [openRouterModel] : []);
                                  void loadAiModels(val, '');
                                }}
                                options={[
                                  { value: 'openrouter', label: 'OpenRouter' },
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
                  }] : []),
                  {
                    key: 'backups',
                    label: (
                      <span>
                        <CloudDownloadOutlined /> Project Backups
                      </span>
                    ),
                    children: <BackupManagerPage machines={fleet.fleet?.machines || []} includeHost={!!fleet.fleet?.includeHost} />,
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

            </div>
            {metricsLoaded && !aiOpen && (
              <button type="button" className="nv-assistant-launcher" aria-haspopup="dialog"
                aria-label="Open AI assistant" title="NanoVercel AI" onClick={() => setAiOpen(true)}>
                <AssistantMark />
              </button>
            )}
            </React.Suspense>
            )}
          </Content>
        </Layout>
      </Layout>

      <Modal
        className="nv-create"
        width={740}
        centered
        title={<div className="nv-create-heading"><span><CodeOutlined /></span><div>New project
          <Text type="secondary">Choose a repository and deployment target.</Text>
        </div></div>}
        open={createOpen}
        onCancel={() => { if (!creating) setCreateOpen(false); }}
        cancelButtonProps={{ disabled: creating }}
        closable={!creating}
        onOk={() => createForm.submit()}
        confirmLoading={creating}
        okText={batch ? (deployOnCreate ? 'Deploy ' : 'Create ') + applications.length + ' apps' : deployOnCreate ? 'Create & deploy' : 'Create project'}
      >
        <Form form={createForm} layout="vertical" onFinish={handleCreateProject} disabled={creating} scrollToFirstError={{block:'nearest', focus:true}}>
          <section className="nv-create-source">
          {githubConnected === false && <div className="nv-git-connect">
            {githubStatusError && <Text type="danger">{githubStatusError}</Text>}
            {githubOAuth ? <>
              <Button href="/api/auth/github?link=1&return=deploy" icon={<GithubOutlined />}>Connect GitHub</Button>
              <Text type="secondary">Requests read and write access to public and private repositories and webhooks.</Text>
            </> : <Button icon={<GithubOutlined />} onClick={() => location.assign('/?github=setup#/settings')}>Connect GitHub in Settings</Button>}
          </div>}
          {githubConnected === null && githubStatusError && <Text type="danger">{githubStatusError}</Text>}
          {githubConnected && (
            <div className="nv-git-select">
              <Select
                aria-label="GitHub repository"
                value={githubRepos.find(repo => repo.clone_url === repoInput)?.clone_url}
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
                <Button
                  title="Refresh repositories" aria-label="Refresh repositories"
                  icon={<ReloadOutlined />}
                  onClick={() => void loadGitHubRepos()}
                  loading={githubReposLoading}
                />
                {githubReposError && <Text type="danger">{githubReposError}</Text>}
                {!githubReposLoading && !githubReposError && githubRepos.length === 0 && (
                  <Text type="secondary">No repositories found for this token.</Text>
                )}
            </div>
          )}
          <Form.Item name="repo_url" label={githubConnected ? 'Repository URL' : 'Public repository URL'} rules={[{ required: true, whitespace: true, message: 'Repository URL is required' }]}>
            <Input placeholder="https://github.com/user/repo.git" />
          </Form.Item>
          </section>
          <div className="nv-create-pair">
            <Form.Item name="name" label="Project name" rules={[{ required: true, whitespace: true, message: 'Enter a project name' }]}>
              <Input placeholder="my-app" />
            </Form.Item>
            <Form.Item name="branch" label="Branch" initialValue="main">
              <Input placeholder="main" />
            </Form.Item>
          </div>
          <DeploymentMachine source={fleet} />
          <RepositoryPreview deploy={deployOnCreate} useSubdomain={useSubdomain} />
          {creatingCompose && <Checkbox checked={useSubdomain} disabled={!rootDomain || creating} onChange={e => setDomainChoice(e.target.checked)}>
            Automatically configure HTTPS domain {rootDomain ? '(' + rootDomain + ')' : '(set a main domain in Settings)'}
          </Checkbox>}
          <section className="nv-env-upload-section">
            <Space direction="vertical" size={4} style={{ width: '100%', marginTop: 8 }}>
              <Text strong>Environment variables</Text>
              <Space wrap>
                <EnvFileUpload onParsed={(uploaded) => {
                  const current = (createForm.getFieldValue('envVars') || []) as Array<{ key?: string; value?: string }>;
                  const rows = [...current];
                  for (const [key, value] of Object.entries(uploaded)) {
                    const existing = rows.find((row) => row.key?.trim() === key);
                    if (existing) existing.value = value;
                    else rows.push({ key, value });
                  }
                  createForm.setFieldValue('envVars', rows);
                }} />
                <Text type="secondary">Upload .env to use its values for this deployment. Read locally in your browser.</Text>
              </Space>
              <Form.List name="envVars">
                {(fields, { add, remove }) => (
                  <Space direction="vertical" style={{ width: '100%' }}>
                    {fields.map((field) => (
                      <Space key={field.key} align="start" wrap style={{ width: '100%' }}>
                        <Form.Item {...field} name={[field.name, 'key']} style={{ width: 210, maxWidth: '100%', marginBottom: 0 }}>
                          <Input placeholder="VARIABLE_NAME" autoComplete="off" />
                        </Form.Item>
                        <Form.Item {...field} name={[field.name, 'value']} style={{ width: 250, maxWidth: '100%', marginBottom: 0 }}>
                          <Input.Password placeholder="Value" autoComplete="new-password" />
                        </Form.Item>
                        <Button danger type="text" icon={<DeleteOutlined />} aria-label="Remove environment variable" onClick={() => remove(field.name)} />
                      </Space>
                    ))}
                    <Button type="dashed" icon={<PlusOutlined />} onClick={() => add({ key: '', value: '' })}>Add environment variable</Button>
                  </Space>
                )}
              </Form.List>
            </Space>
          </section>
          {batch && <div className="nv-batch-targets" aria-live="polite">
            <strong>Projects to create</strong>
            {batchNames.map((name, index) => <div key={name}><code>{applications[index].rootDir}</code> → {name}{useSubdomain ? '.' + rootDomain : ''}</div>)}
            {!useSubdomain && <Text type="secondary">Assign a custom domain to each project in Settings after creation.</Text>}
          </div>}
          <fieldset className="nv-automation">
            <legend>Automation</legend>
            <Checkbox checked={installHook} disabled={!canInstallHook || creating} onChange={e => setHookChoice(e.target.checked)}>
              <strong>Set up GitHub webhook</strong>
              <Text type="secondary">{!githubConnected ? 'Connect GitHub to enable webhook setup.' : !canInstallHook ? 'Select a GitHub repository or enter its URL.' : 'Register a push webhook. Requires repository admin access.'}</Text>
            </Checkbox>
            <Checkbox checked={deployOnCreate} onChange={e => setDeployOnCreate(e.target.checked)}>
              <strong>Auto deploy</strong>
              <Text type="secondary">{deployOnCreate ? 'Deploy now and on changes to this branch.' : 'Deploy manually from Projects.'}</Text>
            </Checkbox>
            {!creatingCompose && <Checkbox checked={useSubdomain} disabled={!rootDomain || creating} onChange={e => setDomainChoice(e.target.checked)}>
              <strong>Set up subdomain</strong>
              <Text type="secondary">{!rootDomain ? 'Add a main domain in Settings first.' : useSubdomain ? batch ? 'Each app gets a subdomain with a suffix if needed.' : <><code>{projectSlug || 'my-app'}.{rootDomain}</code> · A suffix is added if the name is taken.</> : 'Use a custom domain below or leave it blank.'}</Text>
            </Checkbox>}
          </fieldset>
          {!batch && !useSubdomain && <Form.Item name="domain" label="Custom domain (optional)" style={{marginTop:14}}>
            <Input placeholder="app.example.com" />
          </Form.Item>}
        </Form>
      </Modal>

      <Drawer
        title={logsProject ? `Logs — ${logsProject.name}` : 'Logs'}
        open={logsOpen}
        onClose={() => setLogsOpen(false)}
        width={680}
      >
        {logsLoading ? <PageLoader size="panel" label="Loading logs" /> : <div className="nv-log-viewer">{logsContent}</div>}
      </Drawer>

      {aiOpen && <AiAssistantPage admin={admin} key={JSON.stringify([account, workspace])} account={JSON.stringify([account, workspace])} metricsPayload={metricsPayload}
        onRefresh={fetchDashboardData} onClose={() => setAiOpen(false)} />}

    </ConfigProvider>
  );
};

export default App;
