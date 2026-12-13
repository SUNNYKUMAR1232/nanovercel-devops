export type DeploymentMode = 'vm' | 'docker' | 'compose';

export function deploymentModeForStack(stack?: string): DeploymentMode {
  if (stack === 'compose') return 'compose';
  if (stack === 'docker' || stack === 'docker-image') return 'docker';
  return 'vm';
}
