export interface Project {
  id: string;
  name: string;
  repo_url?: string;
  branch?: string;
  domain?: string;
  status?: string;
  port?: number;
}

export interface Metrics {
  cpu_percent?: number;
  memory_percent?: number;
  disk_percent?: number;
  uptime?: string;
}

export interface ChatMessage {
  role: 'user' | 'assistant';
  text: string;
}
