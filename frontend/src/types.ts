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
  uptime?: string;
}

export interface MetricsPayload {
  metrics?: SystemMetrics;
  projects?: Project[];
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
