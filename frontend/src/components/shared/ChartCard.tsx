import { Card, Typography } from 'antd';

interface Props {
  title: React.ReactNode;
  subtitle?: string;
  extra?: React.ReactNode;
  height?: number;
  children: React.ReactNode;
}

export const ChartCard = ({ title, subtitle, extra, height = 220, children }: Props) => (
  <Card styles={{ body: { padding: 18 } }}>
    <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'flex-start', marginBottom: 14, gap: 8 }}>
      <div>
        <div style={{ fontSize: 14, fontWeight: 600 }}>{title}</div>
        {subtitle && <Typography.Text type="secondary">{subtitle}</Typography.Text>}
      </div>
      {extra && <div>{extra}</div>}
    </div>
    <div style={{ height, width: '100%' }}>{children}</div>
  </Card>
);
