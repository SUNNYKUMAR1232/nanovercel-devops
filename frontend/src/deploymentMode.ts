export type DeploymentMode = 'vm' | 'docker' | 'compose';

export function publishedPort(mapping?: string): number | undefined {
  const host = mapping?.trim().split(':').at(-2);
  if (!host || !/^\d+$/.test(host)) return undefined;
  const port = Number(host);
  return port >= 1024 && port <= 65535 ? port : undefined;
}

export function deploymentModeForStack(stack?: string): DeploymentMode {
  if (stack === 'compose') return 'compose';
  if (stack === 'docker' || stack === 'docker-image') return 'docker';
  return 'vm';
}
