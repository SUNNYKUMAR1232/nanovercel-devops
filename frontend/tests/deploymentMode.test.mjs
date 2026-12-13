import test from 'node:test';
import assert from 'node:assert/strict';

import { deploymentModeForStack, publishedPort } from '../src/deploymentMode.ts';

test('uses the host port for Compose routing and rejects ambiguous mappings', () => {
  assert.equal(publishedPort('127.0.0.1:8080:80'), 8080);
  assert.equal(publishedPort('3000:80'), 3000);
  for (const value of [undefined, '80', '80:80', '65536:80', '$PORT:80']) {
    assert.equal(publishedPort(value), undefined);
  }
});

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
