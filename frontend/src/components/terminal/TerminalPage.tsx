import React, { useRef, useState } from 'react';
import { Card, Space, Button, Tag, Typography } from 'antd';
import { CodeOutlined, ClearOutlined } from '@ant-design/icons';

const { Text } = Typography;

interface TermLine {
  text: string;
  kind?: 'cmd' | 'out' | 'err';
}

export const TerminalPage: React.FC = () => {
  const [cwd, setCwd] = useState('/home/ubuntu');
  const [cmd, setCmd] = useState('');
  const [running, setRunning] = useState(false);
  const [lines, setLines] = useState<TermLine[]>([
    { text: 'ubuntu@ec2 bash session ready · click anywhere inside to type', kind: 'out' },
  ]);
  const inputRef = useRef<HTMLInputElement>(null);
  const surfaceRef = useRef<HTMLDivElement>(null);

  const runCommand = async (override?: string) => {
    const command = (override ?? cmd).trim();
    if (!command || running) return;
    setCmd('');
    setLines((prev) => [...prev, { text: `ubuntu@ec2:${cwd === '/home/ubuntu' ? '~' : cwd}$ ${command}`, kind: 'cmd' }]);
    setRunning(true);
    try {
      const res = await fetch('/api/terminal/exec', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ command, cwd }),
      });
      const raw = await res.text();
      for (const line of raw.split('\n')) {
        if (!line.trim()) continue;
        try {
          const ev = JSON.parse(line);
          if (ev.type === 'cwd' && ev.cwd) setCwd(ev.cwd);
          else if ((ev.type === 'out' || ev.type === 'err') && ev.text) {
            setLines((prev) => [...prev, { text: ev.text, kind: ev.type }]);
          } else if (ev.type === 'exit' && typeof ev.code === 'number' && ev.code !== 0) {
            setLines((prev) => [...prev, { text: `[exit ${ev.code}]`, kind: 'err' }]);
          }
        } catch {
          // ignore non-JSON lines
        }
      }
    } catch {
      setLines((prev) => [...prev, { text: 'Terminal connection error', kind: 'err' }]);
    } finally {
      setRunning(false);
      window.setTimeout(() => {
        if (surfaceRef.current) surfaceRef.current.scrollTop = surfaceRef.current.scrollHeight;
        inputRef.current?.focus();
      }, 20);
    }
  };

  return (
    <Card
      title={
        <Space>
          <span style={{ display: 'inline-flex', gap: 6, marginRight: 6 }}>
            <span style={{ width: 10, height: 10, borderRadius: '50%', background: '#ff5f56', display: 'inline-block' }} />
            <span style={{ width: 10, height: 10, borderRadius: '50%', background: '#ffbd2e', display: 'inline-block' }} />
            <span style={{ width: 10, height: 10, borderRadius: '50%', background: '#27c93f', display: 'inline-block' }} />
          </span>
          <CodeOutlined />
          <span>ubuntu@ec2 — bash</span>
          <Tag color="blue">{cwd}</Tag>
        </Space>
      }
      extra={
        <Space wrap>
          <Button size="small" onClick={() => runCommand('uptime')}>uptime</Button>
          <Button size="small" onClick={() => runCommand('free -h && df -h /')}>RAM &amp; Disk</Button>
          <Button size="small" icon={<ClearOutlined />} onClick={() => setLines([])}>Clear</Button>
        </Space>
      }
      styles={{ body: { padding: 0 } }}
    >
      <div
        ref={surfaceRef}
        onClick={() => inputRef.current?.focus()}
        style={{
          background: 'var(--nv-terminal-bg)',
          height: 520,
          overflowY: 'auto',
          padding: 16,
          fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
          fontSize: 13,
          lineHeight: 1.55,
          cursor: 'text',
        }}
      >
        {lines.map((l, i) => (
          <div
            key={i}
            style={{
              whiteSpace: 'pre-wrap',
              color: l.kind === 'cmd' ? '#60a5fa' : l.kind === 'err' ? '#fb7185' : '#e4e4e7',
            }}
          >
            {l.text}
          </div>
        ))}
        <form
          onSubmit={(e) => {
            e.preventDefault();
            runCommand();
          }}
          style={{ display: 'flex', alignItems: 'center', gap: 8, marginTop: 4 }}
        >
          <Text style={{ color: '#34d399', fontFamily: 'inherit', fontWeight: 600 }}>
            ubuntu@ec2:{cwd === '/home/ubuntu' ? '~' : cwd}$
          </Text>
          <input
            ref={inputRef}
            value={cmd}
            onChange={(e) => setCmd(e.target.value)}
            disabled={running}
            autoFocus
            spellCheck={false}
            style={{
              flex: 1,
              background: 'transparent',
              border: 'none',
              outline: 'none',
              color: '#ffffff',
              fontFamily: 'inherit',
              fontSize: 'inherit',
            }}
          />
        </form>
      </div>
    </Card>
  );
};
