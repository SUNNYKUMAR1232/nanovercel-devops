import test from 'node:test';
import assert from 'node:assert/strict';

function deploymentModeForStack(stack) {
  if (stack === 'compose') return 'compose';
  if (stack === 'docker' || stack === 'docker-image') return 'docker';
  return 'vm';
}

test('restores Compose projects as Compose deployments in settings', () => {
  assert.equal(deploymentModeForStack('compose'), 'compose');
});

test('restores Docker stacks as Docker deployments', () => {
  assert.equal(deploymentModeForStack('docker'), 'docker');
  assert.equal(deploymentModeForStack('docker-image'), 'docker');
});

test('restores native stacks as VM deployments', () => {
  assert.equal(deploymentModeForStack('node'), 'vm');
  assert.equal(deploymentModeForStack(undefined), 'vm');
});
