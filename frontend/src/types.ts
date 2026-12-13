export interface RoutingRepair {
  projectId: string;
  from: string;
  to: string;
  host: string;
  port: number;
  deploymentId: string;
  blocked?: string;
}

export interface Project {
  routingRepair?: RoutingRepair;
  machineId?: string;
  activeMachineId?: string;
  tenantId?: string;
  id: string;
  name: string;
  repoUrl?: string;
  branch?: string;
  stack?: string;
  role?: string;
  host?: string;
  publicUrl?: string;
  pathUrl?: string;
  rootDir?: string;
  composeFile?: string;
  composePublicService?: string;
  migrationServices?: string[];
  publishDir?: string;
  apiBackendId?: string;
  healthPath?: string;
  buildCmd?: string;
  startCmd?: string;
  autoDeploy?: boolean;
  envVars?: Record<string, string>;
  serviceState?: string;
  httpCode?: number;
  latencyMs?: number;
  port?: number;
  lastCommit?: string;
  lastStatus?: string;
  webhookKey?: string;
  deletedAt?: string;
}

export interface SystemMetrics {
  timestamp?: string;
  cpuPercent?: number;
  hostname?: string;
  memUsedMB?: number;
  memTotalMB?: number;
  memPercent?: number;
  diskPctNum?: number;
  diskUsed?: string;
  diskTotal?: string;
  cpuLoad1?: number;
  load1m?: number;
  uptime?: string;
  postgresUp?: boolean;
  caddyUp?: boolean;
}

export interface MetricSample {
  t: string;
  mem: number;
  load: number;
}

export interface DeploymentRecord {
  machineAction?: string;
  canCancel?: boolean;
  cancelRequested?: boolean;
  machineId?: string;
  id: string;
  projectId: string;
  status: string;
  stage?: string;
  startedAt: string;
  finishedAt?: string;
  commit?: string;
  summary?: string;
  trigger?: string;
}

export interface MachineRecord {
  terminalConfigured?: boolean;
  cpuPercent?: number;
  uptime?: string;
  id: string;
  tenantId: string;
  name: string;
  provider: string;
  publicIp?: string;
  status: string;
  lastSeen?: string;
  createdAt: string;
  load1m?: number;
  memUsedMB?: number;
  memTotalMB?: number;
  memPercent?: number;
  diskUsed?: string;
  diskTotal?: string;
  diskPctNum?: number;
}

export interface AdminUserMatrixRow {
  id: string;
  email: string;
  role: string;
  tenantId: string;
  workspaceName: string;
  projects: number;
  liveProjects: number;
  machines: number;
  connectedMachines: number;
  createdAt?: string;
}

export interface AdminMachineMatrixRow extends MachineRecord {
  workspaceName?: string;
  ownerEmail?: string;
}

export interface IncidentRecord {
  timestamp: string;
  projectId: string;
  message: string;
  action: string;
}

export interface AdminMatrixPayload {
  summary?: {
    totalTenants: number;
    totalUsers: number;
    totalProjects: number;
    liveProjects: number;
    totalMachines: number;
    connectedMachines: number;
    totalDeployments: number;
    failedDeployments: number;
    incidentCount: number;
    providers?: Record<string, number>;
  };
  users?: AdminUserMatrixRow[];
  machines?: AdminMachineMatrixRow[];
  incidents?: IncidentRecord[];
}

export interface AdminSecretIntegration {
  id: string;
  label: string;
  configured: boolean;
  managedExternally: boolean;
}

export interface AdminSecretMachine {
  id: string;
  name: string;
  tenantId: string;
  workspaceName: string;
  provider: string;
  status: string;
  tokenSet: boolean;
}

export interface AdminSecretsPayload {
  integrations: AdminSecretIntegration[];
  machines: AdminSecretMachine[];
}

export interface MetricsPayload {
  incidents?: { timestamp: string; projectId: string; message: string; action: string }[];
  metrics?: SystemMetrics;
  history?: MetricSample[];
  projects?: Project[];
  deployments?: DeploymentRecord[];
  mainDomain?: string;
  mainDomainSsl?: boolean;
  dnsAuto?: { enabled?: boolean; provider?: string; tokenSet?: boolean; lastSyncStatus?: string };
  security?: {
    totalAllowed?: number;
    totalBlocked?: number;
    lockedCount?: number;
    config?: {
      rateLimitEnabled?: boolean;
      requestsPerMin?: number;
      burstSize?: number;
      securityHeaders?: boolean;
      blockedIps?: string[];
    };
  };
  groqAi?: { keySet?: boolean; provider?: string; model?: string };
  github?: { tokenSet?: boolean; autoWebhook?: boolean };
}

export interface AIAction {
  action: string;
  projectId?: string;
  repoUrl?: string;
  name?: string;
  stack?: string;
  envVars?: Record<string, string>;
  label?: string;
}

export interface ChatMessage {
  local?: boolean;
  healthStep?: 'choose' | 'result';
  machineId?: string;
  machineName?: string;
  reasoningTokens?: number;
  role: 'user' | 'assistant';
  text: string;
  model?: string;
  actions?: AIAction[];
}

export interface BeszelSystem {
  id: string;
  name: string;
  host: string;
  port?: string;
  status: string;
  updated?: string;
  info?: Record<string, number | string | boolean>;
}

export interface BeszelContainer {
  id: string;
  name: string;
  system: string;
  cpu: number;
  mem: number;
  memPct?: number;
  netSent?: number;
  netRecv?: number;
  created?: string;
}

export interface BeszelOverviewResponse {
  configured: boolean;
  reachable: boolean;
  url?: string;
  error?: string;
  systems: BeszelSystem[];
  containers: BeszelContainer[];
  fetchedAt: string;
}
