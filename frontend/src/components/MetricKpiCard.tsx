import { Typography, Card } from 'antd';
import { ResponsiveContainer, Line, LineChart } from 'recharts';

interface Props {
  title: string;
  value: string | number;
  delta?: string;
  deltaPositive?: boolean;
  subtitle?: string;
  sparkData?: number[];
  sparkColor?: string;
}

const { Text } = Typography;

export const MetricKpiCard = ({
  title,
  value,
  delta,
  deltaPositive = true,
  subtitle,
  sparkData,
  sparkColor = '#3b82f6',
}: Props) => (
  <Card styles={{ body: { padding: 12 } }} style={{ height: '100%' }}>
    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
      <Text type="secondary" style={{ fontSize: 12 }}>{title}</Text>
    </div>
    <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'baseline', justifyContent: 'space-between', gap: 8 }}>
      <span style={{ fontSize: 22, fontWeight: 700, fontFamily: "'JetBrains Mono', monospace" }}>
        {value}
      </span>
      {delta && (
        <span
          style={{
            fontSize: 11,
            fontFamily: "'JetBrains Mono', monospace",
            color: deltaPositive ? '#10b981' : '#f43f5e',
          }}
        >
          {delta}
        </span>
      )}
    </div>
    {subtitle && <div style={{ fontSize: 11, color: '#64748b', marginTop: 4 }}>{subtitle}</div>}
    {sparkData && (
      <div style={{ height: 38, marginTop: 8 }}>
        <ResponsiveContainer width="100%" height="100%">
          <LineChart data={sparkData.map((v, i) => ({ i, v }))}>
            <Line type="monotone" dataKey="v" stroke={sparkColor} strokeWidth={1.8} dot={false} isAnimationActive={false} />
          </LineChart>
        </ResponsiveContainer>
      </div>
    )}
  </Card>
);
