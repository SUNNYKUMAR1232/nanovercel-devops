import React from 'react';
import { Button, message, Upload } from 'antd';
import { UploadOutlined } from '@ant-design/icons';
import { parseEnvText } from '../../envFile';

interface EnvFileUploadProps {
  onParsed: (values: Record<string, string>) => void;
}

export const EnvFileUpload: React.FC<EnvFileUploadProps> = ({ onParsed }) => (
  <Upload
    accept=".env,.env.*"
    showUploadList={false}
    beforeUpload={(file) => {
      void file.text().then((text) => {
        try {
          const values = parseEnvText(text);
          if (!Object.keys(values).length) throw new Error('The selected file has no variables');
          onParsed(values);
          message.success(`Loaded ${Object.keys(values).length} environment variable${Object.keys(values).length === 1 ? '' : 's'}`);
        } catch (error) {
          message.error(error instanceof Error ? error.message : 'Could not read the environment file');
        }
      });
      return false;
    }}
  >
    <Button icon={<UploadOutlined />}>Upload .env</Button>
  </Upload>
);
