export interface Project {
  id: string;
  name: string;
  repoUrl?: string;
  branch?: string;
  stack?: string;
  role?: string;
  host?: string;
  publicUrl?: string;
  pathUrl?: string;
  serviceState?: string;
  httpCode?: number;
  latencyMs?: number;
  port?: number;
  lastCommit?: string;
  lastStatus?: string;
  webhookKey?: string;
}

export interface SystemMetrics {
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
  id: string;
  projectId: string;
  status: string;
  stage?: string;
  startedAt: string;
  finishedAt?: string;
  commit?: string;
  trigger?: string;
}

export interface MachineRecord {
  id: string;
  tenantId: string;
  name: string;
  provider: string;
  publicIp?: string;
  status: string;
  lastSeen?: string;
  createdAt: string;
}

export interface MetricsPayload {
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
  role: 'user' | 'assistant';
  text: string;
  model?: string;
  actions?: AIAction[];
}
