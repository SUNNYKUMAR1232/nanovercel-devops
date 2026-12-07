import React, { useRef, useState } from 'react';
import { Button, Input, Space } from 'antd';
import type { InputRef } from 'antd';

interface TerminalConsoleProps {
  pathLabel?: string;
  branchLabel?: string;
  endpoint?: string;
}

export const TerminalConsole: React.FC<TerminalConsoleProps> = ({
  pathLabel = '~/nanovercel',
  branchLabel = 'on main',
  endpoint = '/api/terminal/exec',
}) => {
  const [cmd, setCmd] = useState('');
  const [running, setRunning] = useState(false);
  const [history, setHistory] = useState<string[]>([]);
  const [histIdx, setHistIdx] = useState(-1);
  const [logs, setLogs] = useState<string[]>([
    `NanoVercel VM Terminal — connected (${endpoint})`,
  ]);
  const inputRef = useRef<InputRef>(null);

  const runCmd = async (override?: string) => {
    const input = (override ?? cmd).trim();
    if (!input) return;
    if (input === 'clear') {
      setLogs([]);
      if (!override) setCmd('');
      return;
    }
    setHistory((prev) => [input, ...prev.slice(0, 49)]);
    setHistIdx(-1);
    setLogs((prev) => [...prev, `> ${input}`]);
    if (!override) setCmd('');
    setRunning(true);
    try {
      const res = await fetch(endpoint, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ command: input }),
      });
      const raw = await res.text();
      const lines = raw
        .split('\n')
        .map((l) => l.trim())
        .filter(Boolean)
        .map((l) => {
          try {
            const obj = JSON.parse(l);
            if (obj.type === 'out' || obj.type === 'err') return String(obj.text || '').trimEnd();
            if (obj.error) return String(obj.error);
            return '';
          } catch {
            return l;
          }
        })
        .filter(Boolean);
      if (lines.length > 0) {
        setLogs((prev) => [...prev, ...lines]);
      }
    } catch {
      setLogs((prev) => [...prev, 'Error: failed to execute command']);
    } finally {
      setRunning(false);
      setTimeout(() => inputRef.current?.focus(), 0);
    }
  };

  return (
    <div
      onClick={() => inputRef.current?.focus()}
      style={{
        background: '#1e222a',
        border: '1px solid #2c313c',
        borderRadius: 10,
        overflow: 'hidden',
        cursor: 'text',
        fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
      }}
    >
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          flexWrap: 'wrap',
          gap: 8,
          padding: '6px 12px',
          background: '#161920',
          borderBottom: '1px solid #2c313c',
          fontSize: 12,
        }}
      >
        <Space size={0}>
          <span style={{ background: '#3b82f6', color: '#fff', padding: '2px 10px', borderRadius: '4px 0 0 4px', fontWeight: 600 }}>
            {pathLabel}
          </span>
          <span style={{ background: '#d97706', color: '#fff', padding: '2px 10px', borderRadius: '0 4px 4px 0', fontWeight: 600 }}>
            {branchLabel}
          </span>
        </Space>
        <Space size={8}>
          <span style={{ color: '#22c55e' }}>✓</span>
          <span style={{ background: '#e2e8f0', color: '#0f172a', padding: '2px 8px', borderRadius: 4, fontWeight: 600 }}>
            at {new Date().toLocaleTimeString()}
          </span>
          <Button size="small" onClick={(e) => { e.stopPropagation(); setLogs([]); }}>
            Clear
          </Button>
        </Space>
      </div>

      <div style={{ padding: '12px 14px', minHeight: 380, maxHeight: 520, overflowY: 'auto', color: '#e5e7eb', fontSize: 13, lineHeight: 1.6 }}>
        {logs.map((line, i) => (
          <div key={i} style={{ display: 'flex', gap: 12, whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
            <span style={{ color: '#6b7280', minWidth: 28, textAlign: 'right', userSelect: 'none' }}>{i + 1}</span>
            <span style={{ color: line.startsWith('>') ? '#f8fafc' : '#cbd5e1', fontWeight: line.startsWith('>') ? 600 : 400 }}>
              {line}
            </span>
          </div>
        ))}
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginTop: 4 }}>
          <span style={{ color: '#22c55e', fontWeight: 700 }}>&gt;</span>
          <Input
            ref={inputRef}
            autoFocus
            variant="borderless"
            style={{ color: '#f8fafc', fontFamily: 'inherit', padding: 0, fontSize: 13 }}
            value={cmd}
            onChange={(e) => setCmd(e.target.value)}
            onPressEnter={() => runCmd()}
            onKeyDown={(e) => {
              if (e.key === 'ArrowUp' && history.length > 0) {
                e.preventDefault();
                const nextIdx = Math.min(histIdx + 1, history.length - 1);
                setHistIdx(nextIdx);
                setCmd(history[nextIdx]);
              } else if (e.key === 'ArrowDown') {
                e.preventDefault();
                const nextIdx = histIdx - 1;
                if (nextIdx < 0) {
                  setHistIdx(-1);
                  setCmd('');
                } else {
                  setHistIdx(nextIdx);
                  setCmd(history[nextIdx]);
                }
              }
            }}
            placeholder={running ? 'Running...' : ''}
            disabled={running}
          />
        </div>
      </div>
    </div>
  );
};
