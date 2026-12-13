import { Button, Form, Radio, Select } from 'antd';
import './deploymentMode.css';
import { CloudServerOutlined, DockerOutlined, ClusterOutlined, ReloadOutlined } from '@ant-design/icons';
import type { useFleet } from '../useFleet';
import type { Project } from '../types';
import { controlPlane } from '../projectList';

type Source = ReturnType<typeof useFleet>;

export function DeploymentMachine({ source, project }: { source: Source; project?: Project | null }) {
  const { fleet, error, reload } = source;
  const form = Form.useFormInstance();
  const mode = Form.useWatch('deploymentMode', form);
  const machine = Form.useWatch('machineId', form);
  const docker = mode === 'docker';
  const compose = mode === 'compose';
  const composeFile = Form.useWatch('composeFile', form);
  const composeOptions = [...new Set(['compose.yaml', 'compose.yml', 'docker-compose.yaml', 'docker-compose.yml', composeFile].filter((value): value is string => Boolean(value)))]
    .map(value => ({ value, label: value }));
  // New projects should be able to target any machine visible in the fleet.
  // Existing projects stay scoped to their tenant so a settings edit cannot
  // accidentally move them across workspaces.
  const tenant = project?.tenantId;
  const options = (fleet?.machines ?? [])
    .filter(m => !tenant || m.tenantId === tenant)
    .map(m => ({
      value: m.id, disabled: false,
      label: [m.name, m.publicIp || m.id, m.status === 'connected' ? 'Online' : m.status === 'pending' ? 'Pending (will queue)' : 'Offline (will queue)'].join(' / '),
    }));
  if (fleet?.includeHost && (!tenant || tenant === 'default')) {
    options.unshift({ value: '__host__', disabled: docker || !fleet.hostDeployable, label: controlPlane.name + (fleet.hostDeployable ? ' / Local' : ' / Agent required') });
  }
  const hint = error ? 'Could not load machines. Refresh to retry.'
    : !fleet ? 'Loading machines...'
    : !options.some(option => !option.disabled) ? 'Add a machine in Resources before deploying.'
    : 'Offline machines queue deployments until they reconnect.';
  return <>
  <Form.Item name="machineId" label="Machine / VM" extra={hint}
    rules={[{ required: true, message: 'Select a deployment machine' }, {
      validator: async (_, value) => {
        if (value && (error || !options.some(option => option.value === value && (!option.disabled || project?.machineId === value)))) {
          throw new Error('Refresh and select an available machine');
        }
      },
    }]}>
    <Select placeholder="Choose a machine" options={options} loading={!fleet && !error}
      notFoundContent={<Button type="text" icon={<ReloadOutlined />} onClick={reload}>Refresh machines</Button>} />
  </Form.Item>
  <Form.Item name="deploymentMode" label="Run application" initialValue="vm" className="nv-mode">
    <Radio.Group className="nv-mode-options" aria-label="Deployment mode"
      onChange={e => {
        const container = e.target.value === 'docker' || e.target.value === 'compose';
        if (container && machine === '__host__') form.setFieldValue('machineId', undefined);
        const originalDocker = project?.stack === 'docker' || project?.stack === 'docker-image' || project?.stack === 'compose';
        const restore = project && originalDocker === container;
        form.setFieldsValue({
          stack: restore ? project.stack : e.target.value === 'compose' ? 'compose' : container ? 'docker' : project ? 'node' : undefined,
          startCmd: restore ? project.startCmd : '', buildCmd: restore ? project.buildCmd : '',
          publishDir: restore ? project.publishDir : '', rootDir: project?.rootDir || '',
          applications: [],
        });
      }}>
      <Radio value="vm">
        <CloudServerOutlined />
        <strong>Directly on VM</strong>
        <small>Use the native system runtime.</small>
      </Radio>
      <Radio value="docker">
        <DockerOutlined />
        <strong>Docker container</strong>
        <small>Build a Dockerfile or pull an image.</small>
      </Radio>
      <Radio value="compose">
        <ClusterOutlined />
        <strong>Docker Compose</strong>
        <small>Run a multi-service application stack.</small>
      </Radio>
    </Radio.Group>
  </Form.Item>
  {docker && <Form.Item name="stack" label="Container source" rules={[{ required: true }]}>
    <Select onChange={() => form.setFieldValue('startCmd', '')} options={[
      { value: 'docker', label: 'Build from Dockerfile' },
      { value: 'docker-image', label: 'Pull a registry image' },
    ]} />
  </Form.Item>}
  {compose && <Form.Item name="composeFile" label="Compose configuration" initialValue="compose.yaml"
    extra="Detected from the repository when available. You can enter any repository-relative Compose filename, such as compose.release.yaml.">
    <Select options={composeOptions} />
  </Form.Item>}
  </>;
}
