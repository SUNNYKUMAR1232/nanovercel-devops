import React, { useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { Badge, Button, Space, Tooltip } from 'antd';
import {
  ClearOutlined,
  CloudServerOutlined,
  DisconnectOutlined,
  ReloadOutlined,
} from '@ant-design/icons';

interface TerminalConsoleProps {
  wsPath?: string;
}

export const TerminalConsole: React.FC<TerminalConsoleProps> = ({
  wsPath = '/api/terminal/ws',
}) => {
  const terminalRef = useRef<HTMLDivElement | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const termInstance = useRef<Terminal | null>(null);
  const [status, setStatus] = useState<'connected' | 'connecting' | 'disconnected'>('disconnected');

  const connectTerminal = () => {
    if (!terminalRef.current) return undefined;

    wsRef.current?.close();
    termInstance.current?.dispose();
    setStatus('connecting');

    const term = new Terminal({
      cursorBlink: true,
      cursorStyle: 'block',
      fontFamily: "'MesloLGS NF', 'JetBrainsMono Nerd Font', ui-monospace, SFMono-Regular, Menlo, monospace",
      fontSize: 14,
      lineHeight: 1.25,
      theme: {
        background: '#1e2124',
        foreground: '#e5e7eb',
        cursor: '#e5e7eb',
        selectionBackground: '#374151',
        black: '#1e2124',
        red: '#ef4444',
        green: '#22c55e',
        yellow: '#eab308',
        blue: '#3b82f6',
        magenta: '#ec4899',
        cyan: '#06b6d4',
        white: '#f3f4f6',
      },
    });

    const fitAddon = new FitAddon();
    term.loadAddon(fitAddon);
    term.open(terminalRef.current);
    fitAddon.fit();
    termInstance.current = term;

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const ws = new WebSocket(`${proto}//${window.location.host}${wsPath}`);
    wsRef.current = ws;

    ws.onopen = () => {
      setStatus('connected');
      ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      term.focus();
    };

    ws.onmessage = (event) => {
      term.write(event.data);
    };

    ws.onclose = () => {
      setStatus('disconnected');
      term.write('\r\n\x1b[33m[Session Disconnected]\x1b[0m\r\n');
    };

    term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'input', data }));
      }
    });

    const handleResize = () => {
      fitAddon.fit();
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    };

    window.addEventListener('resize', handleResize);
    return () => {
      window.removeEventListener('resize', handleResize);
      ws.close();
      term.dispose();
    };
  };

  useEffect(() => {
    const cleanup = connectTerminal();
    return cleanup;
  }, [wsPath]);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: 'calc(100vh - 140px)', minHeight: 420 }}>
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          flexWrap: 'wrap',
          gap: 8,
          background: '#25282c',
          padding: '8px 14px',
          borderRadius: '10px 10px 0 0',
          border: '1px solid #374151',
        }}
      >
        <Space size="middle">
          <CloudServerOutlined style={{ color: '#60a5fa', fontSize: 16 }} />
          <span style={{ fontWeight: 600, fontSize: 13, color: '#f3f4f6' }}>
            VM PTY Terminal
          </span>
          <Badge
            status={
              status === 'connected'
                ? 'success'
                : status === 'connecting'
                ? 'processing'
                : 'error'
            }
            text={<span style={{ fontSize: 12, color: '#d1d5db', textTransform: 'capitalize' }}>{status}</span>}
          />
        </Space>

        <Space size="small">
          <Tooltip title="Clear Terminal">
            <Button
              size="small"
              icon={<ClearOutlined />}
              onClick={() => termInstance.current?.clear()}
            />
          </Tooltip>
          <Button
            size="small"
            type="primary"
            icon={<ReloadOutlined />}
            onClick={connectTerminal}
          >
            Reconnect
          </Button>
          <Tooltip title="Disconnect">
            <Button
              size="small"
              danger
              icon={<DisconnectOutlined />}
              onClick={() => wsRef.current?.close()}
              disabled={status !== 'connected'}
            />
          </Tooltip>
        </Space>
      </div>

      <div
        style={{
          flex: 1,
          background: '#1e2124',
          padding: 10,
          borderRadius: '0 0 10px 10px',
          border: '1px solid #374151',
          borderTop: 'none',
          overflow: 'hidden',
        }}
      >
        <div ref={terminalRef} style={{ width: '100%', height: '100%' }} />
      </div>
    </div>
  );
};
