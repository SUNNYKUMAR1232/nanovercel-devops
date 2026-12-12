import { Button, Form, Select } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import type { useFleet } from '../useFleet';
import type { Project } from '../types';
import { controlPlane } from '../projectList';

type Source = ReturnType<typeof useFleet>;

export function DeploymentMachine({ source, project }: { source: Source; project?: Project | null }) {
  const { fleet, error, reload } = source;
  const tenant = project?.tenantId ?? (fleet?.includeHost ? 'default' : undefined);
  const options = (fleet?.machines ?? [])
    .filter(m => !tenant || m.tenantId === tenant)
    .map(m => ({
      value: m.id, disabled: false,
      label: [m.name, m.publicIp || m.id, m.status === 'connected' ? 'Online' : m.status === 'pending' ? 'Pending (will queue)' : 'Offline (will queue)'].join(' / '),
    }));
  if (fleet?.includeHost && tenant === 'default') {
    options.unshift({ value: '__host__', disabled: !fleet.hostDeployable, label: controlPlane.name + (fleet.hostDeployable ? ' / Local' : ' / Requires Linux') });
  }
  const hint = error ? 'Could not load machines. Refresh to retry.'
    : !fleet ? 'Loading machines...'
    : !options.some(option => !option.disabled) ? 'Add a machine in Resources before deploying.'
    : 'Remote deployments wait for the selected agent. Private repositories need Git access on that machine.';
  return <Form.Item name="machineId" label="Deployment machine" extra={hint}
    rules={[{ required: true, message: 'Select a deployment machine' }, {
      validator: async (_, value) => {
        if (value && (error || !options.some(option => option.value === value && (!option.disabled || project?.machineId === value)))) {
          throw new Error('Refresh and select an available machine');
        }
      },
    }]}>
    <Select placeholder="Choose a machine" options={options} loading={!fleet && !error}
      notFoundContent={<Button type="text" icon={<ReloadOutlined />} onClick={reload}>Refresh machines</Button>} />
  </Form.Item>;
}
