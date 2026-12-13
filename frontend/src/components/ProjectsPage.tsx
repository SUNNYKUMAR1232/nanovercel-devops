import { RepositoryPreview } from './RepositoryPreview';
import { PageLoader } from './PageLoader'
import { tableLoader } from './tableLoader'
import { controlPlane, historyJobControls, latestDeployments, projectIconUrls, projectList, projectHealthLabel, serviceHealth } from '../projectList';
import { deploymentModeForStack } from '../deploymentMode';
import { gsap } from 'gsap';
import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Card, Table, Tag, Button, Space, Input, InputNumber, Select, Empty, Popconfirm, Typography, Drawer, Form, Switch, Pagination, Dropdown } from 'antd';
import {
  PlusOutlined,
  RocketOutlined,
  ReloadOutlined,
  BarChartOutlined,
  FileTextOutlined,
  StopOutlined,
  DeleteOutlined,
  EllipsisOutlined,
  SearchOutlined,
  LinkOutlined,
  RollbackOutlined,
  SettingOutlined,
  MinusCircleOutlined,
  BranchesOutlined,
  BuildOutlined,
  CloudServerOutlined,
  SafetyCertificateOutlined,
  CheckCircleOutlined,
} from '@ant-design/icons';
import type { DeploymentRecord, Project } from '../types';

const { Text } = Typography;

import { DeploymentMachine } from './DeploymentMachine';
import { EnvFileUpload } from './EnvFileUpload';
import type { useFleet } from '../useFleet';

interface ProjectsPageProps {
  canViewSecrets?: boolean;
  source: ReturnType<typeof useFleet>;
  projects: Project[];
  deployments: DeploymentRecord[];
  loading: boolean;
  onOpenCreate: () => void;
  onRepairRouting: (plan: NonNullable<Project['routingRepair']>) => Promise<void>;
  onAction: (id: string, action: string, commit?: string, deploymentId?: string) => void;
  onUpdateProject: (id: string, settings: Record<string, unknown>) => Promise<boolean>;
  onOpenAnalytics: (project: Project) => void;
  onOpenLogs: (project: Project) => void;
  mode?: 'projects' | 'history';
}

const defaultSteps = [
  { stage: 'git', title: 'Source', description: 'Fetch branch', icon: <BranchesOutlined /> },
  { stage: 'env', title: 'Environment', description: 'Sync secrets', icon: <SettingOutlined /> },
  { stage: 'build', title: 'Build', description: 'Install & compile', icon: <BuildOutlined /> },
  { stage: 'systemd', title: 'Start', description: 'Run application', icon: <CloudServerOutlined /> },
  { stage: 'proxy', title: 'Verify', description: 'Health check', icon: <SafetyCertificateOutlined /> },
  { stage: 'done', title: 'Complete', description: 'Ready to serve', icon: <CheckCircleOutlined /> },
];

const purgeSteps = [
  { ...defaultSteps[0], stage: 'queued', title: 'Queued', description: 'Wait for machine' },
  { ...defaultSteps[3], title: 'Runtime', description: 'Remove services' },
  { ...defaultSteps[2], title: 'Files', description: 'Remove project files' },
  { ...defaultSteps[4], title: 'Proxy', description: 'Sync routes' },
  { ...defaultSteps[5], description: 'Cleanup finished' },
];

const composeSteps = [
  defaultSteps[0],
  { ...defaultSteps[1], stage: 'validate', title: 'Validate', description: 'Check configuration' },
  { ...defaultSteps[2], stage: 'migrate', title: 'Migrate', description: 'Run configured jobs' },
  { ...defaultSteps[3], stage: 'start', description: 'Start services' },
  { ...defaultSteps[4], stage: 'verify', description: 'Check services' },
  defaultSteps[5],
];

const isActiveDeployment = (status: string) =>
  status === 'queued' || status === 'building' || status === 'running';

const isSuccessfulDeployment = (status: string) => status === 'ready' || status === 'success';

const missingDeploymentLogMessage = (deployment: DeploymentRecord) =>
  deployment.projectId === '__control_plane__'
    ? 'No self-update output was captured for this deployment.'
    : 'No build log recorded.';

const deployStatusColor = (status: string) => {
  if (isSuccessfulDeployment(status)) return 'green';
  if (isActiveDeployment(status)) return 'processing';
  return 'red';
};

function ProjectSecret({ projectId, name }: { projectId: string, name: string }) {
  const [value, setValue] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    if (!value) return
    const timer = window.setTimeout(() => setValue(''), 30000)
    return () => window.clearTimeout(timer)
  }, [value])
  async function reveal() {
    if (value) return setValue('')
    setLoading(true)
    setError('')
    try {
      const response = await fetch('/api/projects/secrets/reveal', {
        method: 'POST', cache: 'no-store', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ projectId, name }),
      })
      if (!response.ok) throw Error()
      setValue((await response.json()).value)
    } catch {
      setError('Only the workspace owner can reveal a saved project secret.')
    } finally {
      setLoading(false)
    }
  }
  return <div style={{ marginBlock: 10 }}>
    <Space wrap><strong>{name}</strong>
      <Button size="small" loading={loading} onClick={reveal}>{value ? 'Hide' : 'Reveal'}</Button>
    </Space>
    <div style={{overflowWrap:'anywhere'}}>{value ? <Typography.Text code copyable>{value}</Typography.Text> : '••••••••••••'}</div>
    {error && <Typography.Text type="warning">{error}</Typography.Text>}
  </div>
}

function ProjectIcon({ project }: { project: Project }) {
  const [index, setIndex] = useState(0);
  const src = projectIconUrls(project)[index];
  return (
    <span className="nv-project-monogram" aria-hidden="true">
      {src ? (
        <img key={src} src={src} alt="" loading="lazy" referrerPolicy="no-referrer"
          onError={() => setIndex(index + 1)} />
      ) : project.name.slice(0, 2).toUpperCase()}
    </span>
  );
}

export const ProjectsPage: React.FC<ProjectsPageProps> = ({
  canViewSecrets,
  projects,
  source,
  deployments,
  loading,
  onOpenCreate,
  onRepairRouting,
  onAction,
  onUpdateProject,
  onOpenAnalytics,
  onOpenLogs,
  mode = 'projects',
}) => {
  const [searchText, setSearchText] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const [historySearch, setHistorySearch] = useState('');
  const [debouncedHistorySearch, setDebouncedHistorySearch] = useState('');
  const [historyPage, setHistoryPage] = useState(1);

  useEffect(() => {
    const t = setTimeout(() => setDebouncedSearch(searchText), 250);
    return () => clearTimeout(t);
  }, [searchText]);

  useEffect(() => {
    const t = setTimeout(() => setDebouncedHistorySearch(historySearch), 250);
    return () => clearTimeout(t);
  }, [historySearch]);
  const [depLogOpen, setDepLogOpen] = useState(false);
  const [depLogLoading, setDepLogLoading] = useState(false);
  const [depLogText, setDepLogText] = useState('');
  const [depLogTitle, setDepLogTitle] = useState('Build Log');
  const [selectedDeployment, setSelectedDeployment] = useState<DeploymentRecord | null>(null);
  const [depLogStatus, setDepLogStatus] = useState('');
  const [depLogStage, setDepLogStage] = useState('');
  const [depLogConnection, setDepLogConnection] = useState<'idle' | 'connecting' | 'live' | 'polling' | 'complete' | 'error'>('idle');
  const [secretProject, setSecretProject] = useState<Project | null>(null);
  const [settingsProject, setSettingsProject] = useState<Project | null>(null);
  const [selectedProject, setSelectedProject] = useState<Project | null>(null);
  const [settingsSaving, setSettingsSaving] = useState(false);
  const [settingsForm] = Form.useForm();
  const deploymentMode = Form.useWatch('deploymentMode', settingsForm);
  const composeMode = deploymentMode === 'compose';
  const dockerMode = deploymentMode === 'docker' || composeMode;
  const dockerImage = Form.useWatch('stack', settingsForm) === 'docker-image';
  const logStreamRef = useRef<EventSource | null>(null);
  const statusPollRef = useRef<number | null>(null);
  const recoveryPollRef = useRef<number | null>(null);
  const logGenerationRef = useRef(0);
  const logPaneRef = useRef<HTMLPreElement | null>(null);

  const filtered = projectList(projects, debouncedSearch);
  const trashedProjects = projects.filter((project) => project.deletedAt && project.id !== '__control_plane__');
  const initialLoading = loading && !projects.length;
  const tableRef = useRef<HTMLTableElement>(null);
  const hasRows = mode === 'projects' && !initialLoading && filtered.length > 0;
  const activityRef = useRef<HTMLDivElement>(null);
  const historyListRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const table = tableRef.current;
    if (!table || !hasRows) return;
    const media = gsap.matchMedia();
    media.add('(prefers-reduced-motion: no-preference)', () => {
      const rows = Array.from(table.tBodies[0].rows).slice(0, 12);
      gsap.from(rows, {
        opacity: 0, y: 9, duration: 0.32, stagger: 0.035,
        ease: 'power2.out', clearProps: 'opacity,transform',
      });
    });
    return () => media.revert();
  }, [hasRows, debouncedSearch]);

  const projectMap = new Map([...projects, controlPlane].map((p) => [p.id, p]));

  const latestByProject = latestDeployments(deployments);
  const latestChange = selectedProject ? latestByProject.get(selectedProject.id) : undefined;

  const openProjectChange = (project: Project) => setSelectedProject(project);

  const stopDeploymentLog = () => {
    logGenerationRef.current += 1;
    logStreamRef.current?.close();
    logStreamRef.current = null;
    if (statusPollRef.current !== null) window.clearInterval(statusPollRef.current);
    if (recoveryPollRef.current !== null) window.clearInterval(recoveryPollRef.current);
    statusPollRef.current = null;
    recoveryPollRef.current = null;
  };

  useEffect(() => () => {
    logGenerationRef.current += 1;
    logStreamRef.current?.close();
    if (statusPollRef.current !== null) window.clearInterval(statusPollRef.current);
    if (recoveryPollRef.current !== null) window.clearInterval(recoveryPollRef.current);
  }, []);

  useEffect(() => {
    if (logPaneRef.current) {
      logPaneRef.current.scrollTop = logPaneRef.current.scrollHeight;
    }
  }, [depLogText, depLogOpen]);

  const openDeployLog = async (dep: DeploymentRecord) => {
    stopDeploymentLog();
    const generation = logGenerationRef.current;
    const pName = projectMap.get(dep.projectId)?.name || dep.projectId;
    setDepLogTitle(`Deployment Workflow — ${pName}`);
    setDepLogOpen(true);
    setDepLogLoading(true);
    setDepLogText('');
    setSelectedDeployment(dep);
    setDepLogStatus(dep.status);
    setDepLogStage(dep.stage || 'git');
    setDepLogConnection(isActiveDeployment(dep.status) ? 'connecting' : 'idle');
    try {
      const metadataOnly = isActiveDeployment(dep.status);
      const query = `id=${encodeURIComponent(dep.id)}${metadataOnly ? '&metadata=1' : ''}`;
      const res = await fetch(`/api/deployments/log?${query}`);
      const data = await res.json().catch(() => ({}));
      if (!res.ok || !data.deployment) {
        throw new Error(data.error || 'Failed to load deployment log');
      }
      if (generation !== logGenerationRef.current) return;
      let record = data.deployment as DeploymentRecord & { log?: string };
      if (!isActiveDeployment(record.status) && metadataOnly) {
        const logRes = await fetch(`/api/deployments/log?id=${encodeURIComponent(dep.id)}`);
        const logData = await logRes.json().catch(() => ({}));
        if (!logRes.ok || !logData.deployment) {
          throw new Error(logData.error || 'Failed to load completed deployment log');
        }
        record = logData.deployment as DeploymentRecord & { log?: string };
      }
      if (generation !== logGenerationRef.current) return;
      setSelectedDeployment(record);
      setDepLogStatus(record.status);
      setDepLogStage(record.stage || 'git');
      setDepLogLoading(false);

      if (!isActiveDeployment(record.status)) {
        setDepLogText(record.log || missingDeploymentLogMessage(record));
        setDepLogConnection('complete');
        return;
      }

      const source = new EventSource(`/api/deployments/stream?id=${encodeURIComponent(dep.id)}`);
      logStreamRef.current = source;
      source.onopen = () => {
        if (generation === logGenerationRef.current) setDepLogConnection('live');
      };
      source.onmessage = (event) => {
        if (generation !== logGenerationRef.current) return;
        setDepLogText((current) => (current ? `${current}\n${event.data}` : event.data).slice(-262144));
      };
      source.addEventListener('done', (event) => {
        if (generation !== logGenerationRef.current) return;
        const finalStatus = (event as MessageEvent<string>).data;
        source.close();
        if (logStreamRef.current === source) logStreamRef.current = null;
        if (statusPollRef.current !== null) window.clearInterval(statusPollRef.current);
        statusPollRef.current = null;
        setDepLogStatus(finalStatus);
        if (isSuccessfulDeployment(finalStatus)) setDepLogStage('done');
        setSelectedDeployment((current) => current
          ? {
            ...current,
            status: finalStatus,
            ...(isSuccessfulDeployment(finalStatus) ? { stage: 'done' } : {}),
          }
          : current);
        setDepLogConnection('complete');
      });
      source.onerror = () => {
        if (generation !== logGenerationRef.current || logStreamRef.current !== source) return;
        source.close();
        logStreamRef.current = null;
        if (statusPollRef.current !== null) window.clearInterval(statusPollRef.current);
        statusPollRef.current = null;
        setDepLogConnection('polling');
        let logRefreshInFlight = false;
        let failedSnapshots = 0;
        const refreshLog = async () => {
          if (logRefreshInFlight) return;
          logRefreshInFlight = true;
          try {
            const logRes = await fetch(`/api/deployments/log?id=${encodeURIComponent(dep.id)}`);
            const logData = await logRes.json().catch(() => ({}));
            if (generation !== logGenerationRef.current) return;
            if (logRes.status === 404 && dep.trigger === 'project-purge') {
              if (recoveryPollRef.current !== null) window.clearInterval(recoveryPollRef.current);
              recoveryPollRef.current = null;
              setDepLogStatus('unknown');
              setDepLogConnection('error');
              setDepLogText((current) => current + '\nCleanup record unavailable. Refresh Projects to check whether deletion finished.');
              return;
            }
            if (!logRes.ok || !logData.deployment) {
              throw new Error(logData.error || 'Unable to reconnect to deployment logs');
            }
            const latest = logData.deployment as DeploymentRecord & { log?: string };
            setSelectedDeployment(latest);
            setDepLogStatus(latest.status);
            setDepLogStage(latest.stage || 'git');
            failedSnapshots = 0;
            setDepLogConnection('polling');
            setDepLogText(latest.log || missingDeploymentLogMessage(latest));
            if (!isActiveDeployment(latest.status)) {
              if (recoveryPollRef.current !== null) window.clearInterval(recoveryPollRef.current);
              recoveryPollRef.current = null;
              setDepLogConnection('complete');
            }
          } catch (error) {
            if (generation !== logGenerationRef.current) return;
            if (++failedSnapshots < 3) return;
            setDepLogConnection('error');
            const message = error instanceof Error ? error.message : 'Unable to reconnect to deployment logs';
            setDepLogText((current) => (current ? `${current}\n[${message}]` : message).slice(-262144));
            if (recoveryPollRef.current !== null) window.clearInterval(recoveryPollRef.current);
            recoveryPollRef.current = null;
          } finally {
            logRefreshInFlight = false;
          }
        };
        void refreshLog();
        recoveryPollRef.current = window.setInterval(() => void refreshLog(), 5000);
      };

      let statusRefreshInFlight = false;
      const refreshStatus = async () => {
        if (statusRefreshInFlight) return;
        statusRefreshInFlight = true;
        try {
          const statusRes = await fetch(`/api/deployments/log?id=${encodeURIComponent(dep.id)}&metadata=1`);
          const statusData = await statusRes.json().catch(() => ({}));
          if (!statusRes.ok || !statusData.deployment) {
            throw new Error(statusData.error || 'Unable to refresh deployment progress');
          }
          if (generation !== logGenerationRef.current || logStreamRef.current !== source) return;
          const latest = statusData.deployment as DeploymentRecord;
          setSelectedDeployment(latest);
          setDepLogStatus(latest.status);
          setDepLogStage(latest.stage || 'git');
          if (!isActiveDeployment(latest.status)) {
            if (statusPollRef.current !== null) window.clearInterval(statusPollRef.current);
            statusPollRef.current = null;
          }
        } catch {
          if (generation === logGenerationRef.current && logStreamRef.current === source && source.readyState !== EventSource.OPEN) setDepLogConnection('polling');
        } finally {
          statusRefreshInFlight = false;
        }
      };
      statusPollRef.current = window.setInterval(() => void refreshStatus(), 5000);
      void refreshStatus();
    } catch (error) {
      if (generation !== logGenerationRef.current) return;
      setDepLogText(error instanceof Error ? error.message : 'Error loading deployment log');
      setDepLogConnection('error');
    } finally {
      if (generation === logGenerationRef.current) setDepLogLoading(false);
    }
  };

  const renderProjectStatus = (project: Project) => {
    const status = serviceHealth(project);
    const latest = latestByProject.get(project.id);
    const verifying = latest?.status === 'running' && latest.stage === 'verify';
    const color = status === 'live' ? 'green' : status === 'error' ? 'red' : 'gold';
    return <Space direction="vertical" size={2}>
      <Tag color={color}>{projectHealthLabel(project)}</Tag>
      {project.serviceState === 'local-only' && <Text type="warning">Public URL unverified</Text>}
      {verifying && <Text type="secondary">Verifying deployment</Text>}
    </Space>;
  };

  const renderProjectActions = (record: Project) => {
    const latest = latestByProject.get(record.id);
    if (record.id === '__control_plane__') {
      return (
        <Space className="nv-project-actions" wrap>
          <Button size="small" icon={<FileTextOutlined />} onClick={() => onOpenLogs(record)}>
            Logs
          </Button>
          <Button size="small" icon={<BarChartOutlined />} onClick={() => onOpenAnalytics(record)}>
            Web Analytics
          </Button>
          <Tag color="purple">System · Protected</Tag>
        </Space>
      );
    }
    return (
    <Space className="nv-project-actions" wrap>
      <Button title="Settings" aria-label={`Settings for ${record.name}`} icon={<SettingOutlined />} onClick={() => openSettings(record)} />
      <Button type="primary" icon={<RocketOutlined />} onClick={() => onAction(record.id, 'deploy')}>
        Deploy
      </Button>
      <Dropdown
        trigger={['click']}
        placement="bottomRight"
        menu={{
          items: [
            ...(canViewSecrets ? [{ key: 'secrets', label: 'Secrets' }] : []),
            { key: 'optimized-redeploy', label: 'Redeploy (optimized)', icon: <RocketOutlined />, title: 'Redeploy using the optimized image path and automatic cleanup' },
            { key: 'start', label: 'Start', icon: <RocketOutlined /> },
            { key: 'restart', label: 'Restart', icon: <ReloadOutlined /> },
            { key: 'analytics', label: 'Web Analytics', icon: <BarChartOutlined /> },
            { key: 'build-log', label: 'Build log', icon: <BuildOutlined />, disabled: !latest,
              title: latest ? 'Latest deployment' : 'No deployment recorded yet' },
            { key: 'logs', label: 'Logs', icon: <FileTextOutlined /> },
          ],
          onClick: ({ key }) => {
            if (key === 'secrets') setSecretProject(record);
            if (key === 'optimized-redeploy') onAction(record.id, 'optimized-redeploy');
            if (key === 'start' || key === 'restart') onAction(record.id, key);
            if (key === 'analytics') onOpenAnalytics(record);
            if (key === 'build-log' && latest) void openDeployLog(latest);
            if (key === 'logs') onOpenLogs(record);
          },
        }}
      >
        <Button title="More actions" icon={<EllipsisOutlined />} aria-label={`More actions for ${record.name}`} />
      </Dropdown>
      <Popconfirm
        title={`Stop ${record.name}?`}
        description="This will stop the running service."
        onConfirm={() => onAction(record.id, 'stop')}
        okText="Stop"
        okButtonProps={{ danger: true }}
      >
        <Button type="text" danger title="Stop" aria-label={`Stop ${record.name}`} icon={<StopOutlined />} />
      </Popconfirm>
      <Popconfirm
        title={`Move ${record.name} to Trash?`}
        description="This hides the project. Remote services may keep running until permanent deletion."
        onConfirm={() => onAction(record.id, 'delete')}
        okText="Move to Trash"
        okButtonProps={{ danger: true }}
      >
        <Button type="text" danger title="Delete" aria-label={`Delete ${record.name}`} icon={<DeleteOutlined />} />
      </Popconfirm>
    </Space>
  );
  };

  const openSettings = (project: Project) => {
    setSettingsProject(project);
    settingsForm.setFieldsValue({
      deploymentMode: deploymentModeForStack(project.stack),
      machineId: project.machineId || '__host__',
      repoUrl: project.repoUrl || '',
      branch: project.branch || 'main',
      stack: project.stack || 'node',
      composeFile: project.composeFile,
      composePublicService: project.composePublicService,
      migrationServices: project.migrationServices ?? [],
      port: project.port || undefined,
      rootDir: project.rootDir || '',
      publishDir: project.publishDir || '',
      apiBackendId: project.apiBackendId || '',
      buildCmd: project.buildCmd || '',
      startCmd: project.startCmd || '',
      healthPath: project.healthPath || '',
      autoDeploy: project.autoDeploy !== false,
      envVars: Object.keys(project.envVars || {}).map((key) => ({ key, value: '' })),
    });
  };

  const saveSettings = async (values: {
    repoUrl: string;
    machineId: string;
    branch: string;
    stack: string;
    port?: number;
    rootDir?: string;
    publishDir?: string;
    apiBackendId?: string;
    buildCmd?: string;
    startCmd?: string;
    healthPath?: string;
    autoDeploy: boolean;
    envVars?: Array<{ key?: string; value?: string }>;
  }) => {
    if (!settingsProject) return;
    const envVars: Record<string, string> = {};
    const submittedKeys = new Set<string>();
    for (const [index, entry] of (values.envVars || []).entries()) {
      const key = entry.key?.trim() || '';
      if (entry.value && !key) {
        settingsForm.setFields([{ name: ['envVars', index, 'key'], errors: ['Enter a name for this value'] }]);
        return;
      }
      if (!key) continue;
      if (submittedKeys.has(key)) {
        settingsForm.setFields([{ name: ['envVars', index, 'key'], errors: [`Duplicate environment variable: ${key}`] }]);
        return;
      }
      submittedKeys.add(key);
      if (entry.value) envVars[key] = entry.value;
    }
    const existingKeys = Object.keys(settingsProject.envVars || {});
    const deleteEnvVars = existingKeys.filter((key) => !submittedKeys.has(key));
    const payload: Record<string, unknown> = {
      repoUrl: values.repoUrl,
      machineId: values.machineId === '__host__' ? '' : values.machineId,
      branch: values.branch,
      stack: composeMode ? 'compose' : values.stack,
      ...(composeMode && {
        composeFile: settingsForm.getFieldValue('composeFile'),
        composePublicService: settingsForm.getFieldValue('composePublicService') || '',
        migrationServices: settingsForm.getFieldValue('migrationServices') ?? [],
      }),
      port: values.port,
      rootDir: values.rootDir,
      publishDir: dockerMode ? '' : values.publishDir,
      apiBackendId: values.apiBackendId,
      buildCmd: dockerMode ? '' : values.buildCmd,
      startCmd: dockerMode && !dockerImage ? '' : values.startCmd,
      healthPath: values.healthPath,
      autoDeploy: values.autoDeploy,
    };
    if (Object.keys(envVars).length > 0) payload.envVars = envVars;
    if (deleteEnvVars.length > 0) payload.deleteEnvVars = deleteEnvVars;
    setSettingsSaving(true);
    try {
      if (await onUpdateProject(settingsProject.id, payload)) setSettingsProject(null);
    } finally {
      setSettingsSaving(false);
    }
  };

  const importSettingsEnv = (uploaded: Record<string, string>) => {
    const current = (settingsForm.getFieldValue('envVars') || []) as Array<{ key?: string; value?: string }>;
    const rows = [...current];
    for (const [key, value] of Object.entries(uploaded)) {
      const existing = rows.find((row) => row.key?.trim() === key);
      if (existing) existing.value = value;
      else rows.push({ key, value });
    }
    settingsForm.setFieldValue('envVars', rows);
  };

  const renderDeploymentActions = (deployment: DeploymentRecord) => {
    const project = projectMap.get(deployment.projectId);
    const controls = historyJobControls(project, deployment, deployments);
    const { services } = controls;
    const managed = project && project.id !== '__control_plane__' && deployment.machineAction !== 'remove';
    const cancel = deployment.status === 'queued' || ((deployment.status === 'building' || (deployment.status === 'running' && deployment.canCancel)) &&
      ['git', 'env', 'build'].includes(deployment.stage || ''));
    const jobAction = (action: string) => onAction(deployment.projectId, action, undefined, deployment.id);
    const isCurrent =
      project?.lastCommit &&
      deployment.commit &&
      project.lastCommit === deployment.commit &&
      isSuccessfulDeployment(deployment.status);

    return (
      <Space className="nv-responsive-record-actions" wrap>
        <Button size="small" icon={<FileTextOutlined />} onClick={() => openDeployLog(deployment)}>
          {deployment.machineAction ? 'Job log' : 'Build log'}
        </Button>
        {!services.length && <span title={controls.reason}>
          <Button size="small" disabled>Start</Button> <Button size="small" disabled>Stop</Button>
          <Text type="secondary" style={{display:'block', fontSize:12}}>{controls.reason}</Text>
        </span>}
        {project && services.map(action => {
          const label = action[0].toUpperCase() + action.slice(1);
          return <Popconfirm key={action} title={`${label} ${project.name}?`}
            description={`This affects the current service on ${machineName({ ...project, machineId: deployment.machineId })}.`}
            okText={label} okButtonProps={{ danger: action === 'stop' }}
            onConfirm={() => onAction(project.id, action)}>
            <Button size="small" danger={action === 'stop'}>{label}</Button>
          </Popconfirm>;
        })}
        {controls.retryCleanup && project && <Popconfirm title={`Permanently delete ${project.name}?`}
          description="Retrying cleanup removes project files, containers and volumes from the machine."
          okText="Retry cleanup" okButtonProps={{danger:true}} onConfirm={() => onAction(project.id, 'purge')}>
          <Button size="small" danger>Retry cleanup</Button>
        </Popconfirm>}
        {((managed && cancel) || (project && deployment.machineAction === 'remove' && deployment.status === 'queued')) && <Popconfirm title="Cancel this job?" description="A running build command may finish before cancellation takes effect."
          onConfirm={() => jobAction('cancel')} okText="Cancel job" cancelText="Keep running">
          <Button size="small" danger disabled={deployment.cancelRequested}>{deployment.cancelRequested ? 'Cancelling' : 'Cancel'}</Button>
        </Popconfirm>}
        {managed && !project.deletedAt && ['failed', 'cancelled'].includes(deployment.status) &&
          <Popconfirm title="Retry this job?" description={deployment.machineAction ? deployment.machineAction + ' service' : deployment.commit ? 'Rebuild ' + deployment.commit : 'Use the latest branch revision'}
            onConfirm={() => jobAction('retry')}><Button size="small" icon={<ReloadOutlined />}>Retry</Button></Popconfirm>}
        {controls.canDelete &&
          <Popconfirm title="Delete this history record?" description="Running services are unaffected." okText="Delete" okButtonProps={{danger:true}}
            onConfirm={() => jobAction('delete-job')}><Button size="small" danger>Delete</Button></Popconfirm>}
        {managed && !project.deletedAt && !isActiveDeployment(deployment.status) && !deployment.machineAction && deployment.commit && (
          <Popconfirm
            title={`Rollback ${project?.name || 'project'} to ${deployment.commit.slice(0, 8)}?`}
            description="This checks out that commit, rebuilds, and restarts the service."
            onConfirm={() => onAction(deployment.projectId, 'rollback', deployment.commit)}
            okText="Rollback"
            disabled={Boolean(isCurrent)}
          >
            <Button size="small" icon={<RollbackOutlined />} disabled={Boolean(isCurrent)}>
              {isCurrent ? 'Current' : 'Rollback'}
            </Button>
          </Popconfirm>
        )}
      </Space>
    );
  };

  const machineLabel = (id?: string) =>
    id ? source.fleet?.machines?.find(m => m.id === id)?.name || id : 'Control plane';

  const machineName = (project: Project) => machineLabel(project.machineId);

  const renderRouting = (project: Project) => {
    const plan = project.routingRepair;
    const active = project.activeMachineId || project.machineId;
    if (!active || active === project.machineId) return null;
    return <Space direction="vertical" size={2}>
      <Text type="warning">Routing via {machineLabel(active)}</Text>
      {plan && (plan.blocked
        ? <Text type="secondary">{plan.blocked}</Text>
        : <Popconfirm
            key={JSON.stringify(plan)}
            title="Switch routing to the selected machine?"
            description={<div style={{ maxWidth: 320, overflowWrap: 'anywhere' }}>
              <strong>{plan.host}</strong>
              <div>From {machineLabel(plan.from)} ({plan.from})</div>
              <div>To {machineLabel(plan.to)} ({plan.to}), port {plan.port}</div>
              <p>The target passed its local check. Traffic may pause while routes and DNS sync. No rebuild, migration or data transfer will run.</p>
            </div>}
            okText="Switch routing"
            onConfirm={() => onRepairRouting(plan)}
          >
            <Button size="small">Repair routing</Button>
          </Popconfirm>)}
    </Space>;
  };

  const renderDeployColumns = (showProjectCol: boolean) => [
    ...(showProjectCol
      ? [
          {
            title: 'Project',
            key: 'project',
            render: (_: unknown, d: DeploymentRecord) => (
              <Text strong>{projectMap.get(d.projectId)?.name || d.projectId}</Text>
            ),
          },
        ]
      : []),
    {
      title: 'Commit / Message',
      dataIndex: 'commit',
      key: 'commit',
      render: (commit: string, deployment: DeploymentRecord) => (
        <div style={{ maxWidth: 180 }}>
          {commit ? <Tag color="blue">{commit.slice(0, 8)}</Tag> : <Text type="secondary">--</Text>}
          {deployment.summary && (
            <Text
              type="secondary"
              title={deployment.summary}
              style={{
                display: 'block',
                fontSize: 12,
                maxWidth: 180,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {deployment.summary}
            </Text>
          )}
        </div>
      ),
    },
    {
      title: 'Trigger',
      dataIndex: 'trigger',
      key: 'trigger',
      render: (t: string) => <Tag>{t || 'manual'}</Tag>,
    },
    {
      title: 'Status',
      dataIndex: 'status',
      key: 'status',
      render: (s: string, d: DeploymentRecord) => (
        <Tag color={deployStatusColor(s)}>
          {(s === 'running' || s === 'building') && d.stage ? `${s} (${d.stage})` : s}
        </Tag>
      ),
    },
    {
      title: 'Time',
      dataIndex: 'startedAt',
      key: 'startedAt',
      render: (t: string) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {t ? new Date(t).toLocaleString() : '--'}
        </Text>
      ),
    },
    {
      title: 'Actions',
      key: 'actions',
      render: (_: unknown, deployment: DeploymentRecord) => renderDeploymentActions(deployment),
    },
  ];

  const active = deployments.filter(d => projectMap.has(d.projectId) && isActiveDeployment(d.status))
    .sort((a, b) => Number(a.status === 'queued') - Number(b.status === 'queued'));
  const queued = active.filter(d => d.status === 'queued').length;
  const filteredDeployments = deployments.filter((deployment) => {
    const query = debouncedHistorySearch.toLowerCase();
    if (!query) return true;
    const projectName = (projectMap.get(deployment.projectId)?.name || deployment.projectId).toLowerCase();
    return (
      projectName.includes(query) ||
      (deployment.commit || '').toLowerCase().includes(query) ||
      (deployment.summary || '').toLowerCase().includes(query) ||
      (deployment.trigger || '').toLowerCase().includes(query)
    );
  });
  const currentHistoryPage = Math.min(historyPage, Math.max(1, Math.ceil(filteredDeployments.length / 10)));
  const historyEmptyDescription = debouncedHistorySearch
    ? 'No deployments match your search'
    : 'No deployments recorded yet';
  const deploymentSteps = selectedDeployment?.trigger === 'project-purge'
    ? purgeSteps
    : projectMap.get(selectedDeployment?.projectId ?? '')?.stack === 'compose' ? composeSteps : defaultSteps;
  const activeStepIndex = isSuccessfulDeployment(depLogStatus)
    ? deploymentSteps.length - 1
    : Math.max(0, deploymentSteps.findIndex((step) => step.stage === depLogStage));
  const connectionLabel = {
    idle: 'Saved deployment log',
    connecting: 'Connecting to live workflow',
    live: 'Live workflow updates',
    polling: 'Reconnecting — refreshing log snapshots',
    complete: 'Workflow finished',
    error: 'Live updates unavailable',
  }[depLogConnection];

  useLayoutEffect(() => {
    const roots = [activityRef.current, historyListRef.current].filter(Boolean) as HTMLElement[];
    if (!roots.length) return;
    const media = gsap.matchMedia();
    media.add('(prefers-reduced-motion: no-preference)', () => {
      roots.forEach((root) => {
        gsap.from(root.querySelectorAll<HTMLElement>('[data-deployment-card]'), {
          opacity: 0, y: 10, duration: 0.35, stagger: 0.055,
          ease: 'power2.out', clearProps: 'opacity,transform',
        });
        gsap.fromTo(root.querySelectorAll<HTMLElement>('[data-live-progress]'), { scaleX: 0 }, {
          scaleX: 1, duration: 0.9, stagger: 0.08, ease: 'power2.out', transformOrigin: 'left center',
        });
      });
    });
    return () => media.revert();
  }, [active.length, filteredDeployments.length, currentHistoryPage]);

  const noMatches = (
    <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="No projects match your search">
      <Button onClick={() => setSearchText('')}>Clear search</Button>
    </Empty>
  );

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      {mode === 'history' && active.length > 0 && (
        <Card size="small" title="Deployment activity" extra={
          <Space size={4}>
            <Tag color="processing">{active.length - queued} running</Tag>
            <Tag>{queued} queued</Tag>
          </Space>
        }>
          <div ref={activityRef} className="nv-deployment-activity-list">
            {active.map(d => {
              const project = projectMap.get(d.projectId)!;
              const waiting = d.status === 'queued';
              const steps = project.stack === 'compose' ? composeSteps : defaultSteps;
              const stageIndex = steps.findIndex((step) => step.stage === d.stage);
              const progress = waiting ? 8 : Math.max(20, ((stageIndex + 1) / steps.length) * 100);
              return (
                <div className="nv-deployment-activity-card" data-deployment-card key={d.id}>
                  <div className="nv-deployment-activity-copy">
                    <Text strong>{project.name}</Text><br />
                    <Text type="secondary">{machineName({ ...project, machineId: d.machineId || project.machineId })}</Text>
                  </div>
                  <div className="nv-deployment-activity-state">
                    <Tag color={waiting ? 'default' : 'processing'}>{waiting ? 'Queued' : d.stage || 'Running'}</Tag>
                    <span className="nv-deployment-progress" aria-label={`${Math.round(progress)}% complete`}>
                      <span data-live-progress style={{ width: `${progress}%` }} />
                    </span>
                  </div>
                  <div className="nv-deployment-activity-actions">{renderDeploymentActions(d)}</div>
                </div>
              );
            })}
          </div>
        </Card>
      )}
      {mode === 'projects' && <Card>
        <div className="nv-project-list-tools">
          <Input allowClear prefix={<SearchOutlined />} aria-label="Search projects"
            placeholder="Search by name or URL" value={searchText} onChange={e => setSearchText(e.target.value)} />
          <Button type="primary" icon={<PlusOutlined />} onClick={onOpenCreate}>New Project</Button>
        </div>
        <div className="nv-project-list">
          {initialLoading ? <PageLoader size="panel" label="Loading projects" /> : !filtered.length ? noMatches : (
            <table ref={tableRef} aria-label="Projects" aria-busy={loading}>
              <thead>
                <tr>
                  <th>Project</th>
                  <th>Status</th>
                  <th>Source</th>
                  <th>Runtime</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {filtered.map(project => (
                  <tr key={project.id}>
                    <th scope="row">
                      <div className="nv-project-identity">
                        <ProjectIcon key={project.publicUrl} project={project} />
                        <div>
                          <button className="nv-project-name-link" onClick={() => openProjectChange(project)}>{project.name}</button>
                          {project.publicUrl ? (
                            <a href={project.publicUrl} title={project.publicUrl} target="_blank" rel="noreferrer">
                              <LinkOutlined /> {project.publicUrl.replace(/^https?:\/\//, '')}
                            </a>
                          ) : <Text type="secondary">No public URL</Text>}
                        </div>
                      </div>
                    </th>
                    <td>{renderProjectStatus(project)}</td>
                    <td>
                      <div><BranchesOutlined /> {project.branch || 'main'}</div>
                      <code title={project.lastCommit}>{project.lastCommit?.slice(0, 8) || 'No commit'}</code>
                    </td>
                    <td>
                      <div><CloudServerOutlined /> {machineName(project)}</div>
                      {renderRouting(project)}
                      <Text type="secondary">
                        {project.stack?.startsWith('docker') ? 'Docker' : 'VM'} &middot; {project.stack || 'node'} &middot; :{project.port || '--'}
                      </Text>
                    </td>
                    <td>{renderProjectActions(project)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </Card>}
      {mode === 'projects' && trashedProjects.length > 0 && <Card className="nv-project-trash" title={`Trash (${trashedProjects.length})`}>
        <Text type="secondary">Projects in Trash remain recoverable until permanently deleted.</Text>
        <Space direction="vertical" style={{ width: '100%', marginTop: 12 }}>
          {trashedProjects.map((project) => (
            <div key={project.id} className="nv-trash-row">
              <div><Text strong>{project.name}</Text><br /><Text type="secondary">Moved to Trash {new Date(project.deletedAt || '').toLocaleString()}</Text></div>
              <Space wrap>
                <Button size="small" onClick={() => onAction(project.id, 'restore')}>Restore</Button>
                <Popconfirm title={`Permanently delete ${project.name}?`} description="This removes the project record and queued machine cleanup cannot be undone." okText="Delete permanently" okButtonProps={{ danger: true }} onConfirm={() => onAction(project.id, 'purge')}>
                  <Button size="small" danger icon={<DeleteOutlined />}>Delete permanently</Button>
                </Popconfirm>
              </Space>
            </div>
          ))}
        </Space>
      </Card>}

      {mode === 'history' && <Card
        extra={
          <Input
            placeholder="Search history..."
            prefix={<SearchOutlined />}
            value={historySearch}
            onChange={(e) => {
              setHistorySearch(e.target.value);
              setHistoryPage(1);
            }}
            allowClear
            style={{ width: 240 }}
          />
        }
      >
        <div ref={historyListRef} className="nv-responsive-record-list">
          {loading ? (
            <PageLoader size="panel" label="Loading records" />
          ) : filteredDeployments.length > 0 ? (
            filteredDeployments.slice((currentHistoryPage - 1) * 10, currentHistoryPage * 10).map((deployment) => (
              <article className="nv-responsive-record" data-deployment-card key={deployment.id}>
                <div className="nv-responsive-record-heading">
                  <Text strong className="nv-responsive-record-title">
                    {projectMap.get(deployment.projectId)?.name ||
                      (deployment.projectId === '__control_plane__' ? 'NanoVercel Control Plane' : deployment.projectId)}
                    {' '}
                    <Tag>{projectMap.get(deployment.projectId)?.branch || 'main'}</Tag>
                    {deployment.summary && (
                      <div style={{ fontSize: 12, color: '#94a3b8', marginTop: 2 }}>
                        {deployment.summary}
                      </div>
                    )}
                  </Text>
                  <Tag color={deployStatusColor(deployment.status)}>
                    {(deployment.status === 'running' || deployment.status === 'building') && deployment.stage
                      ? `${deployment.status} (${deployment.stage})`
                      : deployment.status}
                  </Tag>
                </div>
                <div className="nv-responsive-record-meta">
                  {deployment.commit ? (
                    <Tag color="blue">{deployment.commit.slice(0, 8)}</Tag>
                  ) : (
                    <Text type="secondary">No commit</Text>
                  )}
                  <Tag>{deployment.trigger || 'manual'}</Tag>
                  <Text type="secondary">
                    {deployment.startedAt ? new Date(deployment.startedAt).toLocaleString() : '--'}
                  </Text>
                </div>
                {renderDeploymentActions(deployment)}
              </article>
            ))
          ) : (
            <Empty description={historyEmptyDescription} />
          )}
          <Pagination
            current={currentHistoryPage}
            pageSize={10}
            total={filteredDeployments.length}
            onChange={(p: number) => setHistoryPage(p)}
            size="small"
            hideOnSinglePage
            style={{ marginTop: 12, textAlign: 'right' }}
          />
        </div>
        <Table
          className="nv-responsive-desktop-table"
          rowKey="id"
          loading={tableLoader(loading)}
          dataSource={filteredDeployments}
          columns={renderDeployColumns(true)}
          pagination={{ pageSize: 6, hideOnSinglePage: true }}
          scroll={{ x: 'max-content' }}
          locale={{ emptyText: <Empty description={historyEmptyDescription} /> }}
        />
      </Card>}

      <Drawer
        title={selectedProject ? `Latest change — ${selectedProject.name}` : 'Latest change'}
        open={Boolean(selectedProject)}
        onClose={() => setSelectedProject(null)}
        width="min(480px, 100vw)"
      >
        {selectedProject && <div className="nv-project-change-panel">
          <div className="nv-project-change-hero">
            <div className="nv-project-change-mark"><BranchesOutlined /></div>
            <div><Text type="secondary">LATEST CHANGE ON</Text><strong>{selectedProject.branch || 'main'}</strong></div>
            {renderProjectStatus(selectedProject)}
          </div>
          <div className="nv-project-change-source">
            <Text type="secondary">Repository</Text>
            <Text ellipsis={{ tooltip: selectedProject.repoUrl }}>{selectedProject.repoUrl || 'Repository unavailable'}</Text>
          </div>
          {latestChange ? <>
            <div className="nv-project-change-commit">
              <Text type="secondary">Deployed commit</Text>
              <code>{latestChange.commit || selectedProject.lastCommit || 'No commit recorded'}</code>
            </div>
            <div className="nv-project-change-grid">
              <div><Text type="secondary">Status</Text><Tag color={deployStatusColor(latestChange.status)}>{latestChange.status}</Tag></div>
              <div><Text type="secondary">Changed</Text><strong>{latestChange.startedAt ? new Date(latestChange.startedAt).toLocaleString() : '—'}</strong></div>
              <div><Text type="secondary">Trigger</Text><strong>{latestChange.trigger || 'manual'}</strong></div>
              <div><Text type="secondary">Machine</Text><strong>{machineName({ ...selectedProject, machineId: latestChange.machineId || selectedProject.machineId })}</strong></div>
            </div>
            {latestChange.summary && <div className="nv-project-change-summary"><Text type="secondary">Change summary</Text><p>{latestChange.summary}</p></div>}
            <Space wrap>
              <Button icon={<FileTextOutlined />} onClick={() => openDeployLog(latestChange)}>Open deployment log</Button>
              {selectedProject.publicUrl && <Button type="primary" icon={<LinkOutlined />} href={selectedProject.publicUrl} target="_blank">Open live site</Button>}
            </Space>
          </> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="No deployment change recorded yet" />}
        </div>}
      </Drawer>

      <Drawer
        title={depLogTitle}
        open={depLogOpen}
        onClose={() => {
          setDepLogOpen(false);
          stopDeploymentLog();
        }}
        width="min(680px, 100vw)"
      >
        {selectedDeployment && (
          <div className="nv-deploy-workflow">
            <div className="nv-deploy-summary">
              <div>
                <Text type="secondary">DEPLOYMENT STATUS</Text>
                <div className="nv-deploy-status-line">
                  <Tag color={deployStatusColor(depLogStatus)}>{depLogStatus || 'unknown'}</Tag>
                  <Text type="secondary">{connectionLabel}</Text>
                  {depLogConnection === 'live' && <span className="nv-live-dot" aria-label="Live" />}
                </div>
              </div>
              <div className="nv-deploy-meta">
                {selectedDeployment.commit && (
                  <span><Text type="secondary">Commit</Text> <code>{selectedDeployment.commit.slice(0, 8)}</code></span>
                )}
                {selectedDeployment.trigger && (
                  <span><Text type="secondary">Trigger</Text> {selectedDeployment.trigger}</span>
                )}
                {selectedDeployment.startedAt && (
                  <span><Text type="secondary">Started</Text> {new Date(selectedDeployment.startedAt).toLocaleString()}</span>
                )}
              </div>
            </div>

            <div className="nv-deploy-steps" aria-label="Deployment workflow">
              {deploymentSteps.map((step, index) => {
                const isFailedStep = depLogStatus === 'failed' && index === activeStepIndex;
                const stepState = isSuccessfulDeployment(depLogStatus) || index < activeStepIndex
                  ? 'complete'
                  : isFailedStep
                    ? 'failed'
                    : isActiveDeployment(depLogStatus) && index === activeStepIndex
                      ? 'active'
                      : 'pending';
                return (
                  <div className={`nv-deploy-step nv-deploy-step-${stepState}`} key={step.stage}>
                    <span className="nv-deploy-step-icon">{step.icon}</span>
                    <span className="nv-deploy-step-title">{step.title}</span>
                    <span className="nv-deploy-step-description">{step.description}</span>
                  </div>
                );
              })}
            </div>

            <div className="nv-deploy-log-heading">
              <Text strong>Build output</Text>
            </div>
            <pre ref={logPaneRef} className="nv-logs-pre nv-deploy-live-log">
              {depLogLoading ? <PageLoader size="panel" label="Loading deployment output" /> : depLogText}
            </pre>
          </div>
        )}
      </Drawer>

      {canViewSecrets && secretProject && <Drawer open title={`Secrets — ${secretProject.name}`} onClose={() => setSecretProject(null)}>
        {Object.keys(secretProject.envVars ?? {}).length ? <>
          <Text type="secondary">Revealed values hide after 30 seconds.</Text>
          {Object.keys(secretProject.envVars ?? {}).sort().map(name =>
            <ProjectSecret key={secretProject.id + ':' + name} name={name} projectId={secretProject.id} />)}
        </> : <Empty description="No saved project secrets" />}
      </Drawer>}

      <Drawer
        title={settingsProject ? `Project Settings — ${settingsProject.name}` : 'Project Settings'}
        open={Boolean(settingsProject)}
        onClose={() => setSettingsProject(null)}
        width={680}
        footer={
          <Space style={{ display: 'flex', justifyContent: 'flex-end' }}>
            <Button onClick={() => setSettingsProject(null)}>Cancel</Button>
            <Button type="primary" loading={settingsSaving} onClick={() => settingsForm.submit()}>
              Save Settings
            </Button>
          </Space>
        }
      >
        <Form form={settingsForm} layout="vertical" onFinish={saveSettings}>
          <DeploymentMachine source={source} project={settingsProject} />
          <Form.Item name="repoUrl" label="Git Repository URL" rules={[{ required: true }]}>
            <Input placeholder="https://github.com/owner/repository" />
          </Form.Item>
          <Space style={{ display: 'flex' }} align="start" wrap>
            <Form.Item name="branch" label="Deployment branch" rules={[{ required: true }]}>
              <Input placeholder="main" />
            </Form.Item>
            {!dockerMode && <Form.Item name="stack" label="VM runtime" rules={[{ required: true }]}>
              <Select
                options={[
                  { value: 'nextjs-standalone', label: 'Next.js (Standalone)' },
                  { value: 'frontend-static', label: 'React / Vite Static' },
                  { value: 'node', label: 'Node.js' },
                  { value: 'python', label: 'Python' },
                  { value: 'go', label: 'Go' },
                  { value: 'static', label: 'Static files' },
                  { value: 'custom', label: 'Custom runtime' },
                ]}
              />
            </Form.Item>}
            <Form.Item name="port" label="Application port">
              <InputNumber min={1024} max={65535} style={{ width: 150 }} />
            </Form.Item>
          </Space>
          <RepositoryPreview settings />
          <Space style={{ display: 'flex' }} align="start" wrap>
            <Form.Item name="rootDir" hidden={composeMode || dockerImage} label={dockerMode ? "Dockerfile folder" : "Repository root directory"}>
              <Input placeholder="." />
            </Form.Item>
            <Form.Item name="publishDir" hidden={dockerMode} label="Static publish directory">
              <Input placeholder="dist" />
            </Form.Item>
            <Form.Item name="healthPath" label="Health check path">
              <Input placeholder="/" />
            </Form.Item>
          </Space>
          <Form.Item name="apiBackendId" label="API backend project ID">
            <Input placeholder="Optional" />
          </Form.Item>
          {!dockerMode && <>
          <Form.Item name="buildCmd" label="Build command">
            <Input.TextArea rows={2} placeholder="Leave blank to use the runtime default" />
          </Form.Item>
          <Form.Item name="startCmd" label="Start command">
            <Input.TextArea rows={2} placeholder="Leave blank to use the runtime default" />
          </Form.Item>
          </>}
          <Form.Item name="autoDeploy" label="Automatic deployment" valuePropName="checked">
            <Switch checkedChildren="On" unCheckedChildren="Off" />
          </Form.Item>
          <Text type="secondary">
            Leave a value blank to keep it unchanged, or remove a variable to delete it.
          </Text>
          <Space direction="vertical" size={4} style={{ marginTop: 12, marginBottom: 4 }}>
            <EnvFileUpload onParsed={importSettingsEnv} />
            <Text type="secondary">Upload a local .env file to add or update project secrets. Values are read in your browser.</Text>
          </Space>
          <Form.List name="envVars">
            {(fields, { add, remove }) => (
              <Space direction="vertical" style={{ width: '100%', marginTop: 12 }}>
                {fields.map((field) => (
                  <Space key={field.key} align="start" wrap style={{ width: '100%' }}>
                    <Form.Item name={[field.name, 'key']} style={{ width: 210, maxWidth: '100%' }}>
                      <Input placeholder="VARIABLE_NAME" autoComplete="off" />
                    </Form.Item>
                    <Form.Item name={[field.name, 'value']} style={{ width: 250, maxWidth: '100%' }}>
                      <Input.Password placeholder="New value" autoComplete="new-password" />
                    </Form.Item>
                    <Button danger type="text" icon={<MinusCircleOutlined />} aria-label="Remove environment variable" onClick={() => remove(field.name)} />
                  </Space>
                ))}
                <Button type="dashed" icon={<PlusOutlined />} onClick={() => add({ key: '', value: '' })}>
                  Add environment variable
                </Button>
              </Space>
            )}
          </Form.List>
        </Form>
      </Drawer>
    </Space>
  );
};
