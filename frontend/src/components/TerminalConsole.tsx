import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Button, Tooltip } from 'antd';
import {
  BranchesOutlined,
  CheckOutlined,
  ClearOutlined,
  ClockCircleOutlined,
  DisconnectOutlined,
  FolderOpenFilled,
  GithubFilled,
  ReloadOutlined,
  SearchOutlined,
} from '@ant-design/icons';

interface HistoryItem {
  id: number;
  cmd: string;
}

interface PromptSnapshot {
  cwd: string;
  gitBranch: string;
  timestamp: string;
  lastExitOk: boolean;
}

interface OutputEntry {
  prompt: PromptSnapshot;
  command: string;
  output: string;
}

const INITIAL_HISTORY: HistoryItem[] = [
  { id: 1, cmd: 'systemctl status nanovercel --no-pager' },
  { id: 2, cmd: 'df -h' },
  { id: 3, cmd: 'free -m' },
  { id: 4, cmd: 'uptime' },
  { id: 5, cmd: 'git status' },
  { id: 6, cmd: 'ls -la' },
];

const Powerlevel10kPrompt: React.FC<PromptSnapshot> = ({
  cwd,
  gitBranch,
  timestamp,
  lastExitOk,
}) => (
  <div
    style={{
      display: 'flex',
      alignItems: 'center',
      justifyContent: 'space-between',
      width: '100%',
      userSelect: 'none',
      fontFamily: "'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace",
      fontSize: 12.5,
      lineHeight: 1,
      margin: '6px 0',
      flexWrap: 'wrap',
      gap: 6,
    }}
  >
    <div style={{ display: 'flex', alignItems: 'center' }}>
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          background: '#e5e7eb',
          color: '#1f2937',
          height: 22,
          paddingLeft: 10,
          paddingRight: 8,
          fontWeight: 700,
          borderRadius: '2px 0 0 2px',
          position: 'relative',
        }}
      >
        <svg viewBox="0 0 24 24" style={{ width: 14, height: 14, fill: 'currentColor' }}>
          <circle cx="12" cy="12" r="3.2" fill="none" stroke="currentColor" strokeWidth="2.2" />
          <circle cx="12" cy="4" r="2" />
          <circle cx="5.1" cy="16" r="2" />
          <circle cx="18.9" cy="16" r="2" />
        </svg>
        <div
          style={{
            width: 0,
            height: 0,
            borderTop: '11px solid transparent',
            borderBottom: '11px solid transparent',
            borderLeft: '9px solid #e5e7eb',
            marginRight: -9,
            transform: 'translateX(8px)',
            zIndex: 20,
          }}
        />
      </div>

      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          background: '#2563eb',
          color: '#fff',
          height: 22,
          paddingLeft: 16,
          paddingRight: 8,
          fontWeight: 700,
          zIndex: 10,
        }}
      >
        <FolderOpenFilled style={{ marginRight: 6, fontSize: 11 }} />
        <span>{cwd}</span>
        <div
          style={{
            width: 0,
            height: 0,
            borderTop: '11px solid transparent',
            borderBottom: '11px solid transparent',
            borderLeft: '9px solid #2563eb',
            marginRight: -9,
            transform: 'translateX(8px)',
            zIndex: 20,
          }}
        />
      </div>

      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          background: '#d9a406',
          color: '#18181b',
          height: 22,
          paddingLeft: 16,
          paddingRight: 8,
          fontWeight: 600,
        }}
      >
        <span style={{ marginRight: 6, opacity: 0.8 }}>on</span>
        <GithubFilled style={{ marginRight: 4, fontSize: 11 }} />
        <BranchesOutlined style={{ marginRight: 4, fontSize: 11 }} />
        <span style={{ fontWeight: 700 }}>{gitBranch}</span>
        <div
          style={{
            width: 0,
            height: 0,
            borderTop: '11px solid transparent',
            borderBottom: '11px solid transparent',
            borderLeft: '9px solid #d9a406',
            marginRight: -9,
            transform: 'translateX(8px)',
          }}
        />
      </div>
    </div>

    <div style={{ display: 'flex', alignItems: 'center' }}>
      <div style={{ padding: '0 10px', fontSize: 12, fontWeight: 700 }}>
        {lastExitOk ? (
          <CheckOutlined style={{ color: '#22c55e' }} />
        ) : (
          <span style={{ color: '#ef4444' }}>✘ 1</span>
        )}
      </div>
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          background: '#e5e7eb',
          color: '#1f2937',
          height: 22,
          padding: '0 10px',
          fontWeight: 500,
          borderRadius: '0 2px 2px 0',
        }}
      >
        <span>at {timestamp}</span>
        <ClockCircleOutlined style={{ marginLeft: 6, fontSize: 11, color: '#374151' }} />
      </div>
    </div>
  </div>
);

export const TerminalConsole: React.FC = () => {
  const [status, setStatus] = useState<'connected' | 'connecting' | 'disconnected'>('connected');
  const [cwd, setCwd] = useState('/home/ubuntu');
  const [gitBranch] = useState('main');
  const [lastExitOk, setLastExitOk] = useState(true);
  const [clockTime, setClockTime] = useState(() => new Date().toLocaleTimeString());
  const [historyList, setHistoryList] = useState<HistoryItem[]>(INITIAL_HISTORY);
  const [outputLines, setOutputLines] = useState<OutputEntry[]>([]);
  const [commandInput, setCommandInput] = useState('');
  const [running, setRunning] = useState(false);

  const [isReverseSearch, setIsReverseSearch] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedIdx, setSelectedIdx] = useState(0);

  const hiddenInputRef = useRef<HTMLInputElement | null>(null);
  const scrollRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const t = setInterval(() => {
      if (status === 'connected') {
        setClockTime(new Date().toLocaleTimeString());
      }
    }, 1000);
    return () => clearInterval(t);
  }, [status]);

  useEffect(() => {
    hiddenInputRef.current?.focus();
  }, [isReverseSearch, status]);

  useEffect(() => {
    if (scrollRef.current) {
      scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
    }
  }, [outputLines, isReverseSearch]);

  const filteredHistory = useMemo(() => {
    if (!searchQuery.trim()) return historyList.slice(0, 10);
    const q = searchQuery.toLowerCase();
    return historyList.filter((item) => item.cmd.toLowerCase().includes(q));
  }, [historyList, searchQuery]);

  const runCommand = async (rawCmd: string) => {
    const cmd = rawCmd.trim();
    const promptSnapshot: PromptSnapshot = {
      cwd,
      gitBranch,
      timestamp: clockTime,
      lastExitOk,
    };

    if (!cmd) {
      setOutputLines((prev) => [...prev, { prompt: promptSnapshot, command: '', output: '' }]);
      return;
    }
    if (cmd === 'clear') {
      setOutputLines([]);
      setCommandInput('');
      return;
    }

    const nextId = (historyList[0]?.id || 0) + 1;
    setHistoryList((prev) => [{ id: nextId, cmd }, ...prev.slice(0, 49)]);
    setCommandInput('');
    setRunning(true);

    const entryIndex = outputLines.length;
    setOutputLines((prev) => [...prev, { prompt: promptSnapshot, command: cmd, output: 'Running...' }]);

    let output = '';
    let ok = true;
    try {
      const res = await fetch('/api/terminal/exec', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ command: cmd, cwd }),
      });

      const reader = res.body?.getReader();
      const decoder = new TextDecoder();
      let buffer = '';
      const lines: string[] = [];

      const processLine = (trimmed: string) => {
        if (!trimmed) return;
        try {
          const obj = JSON.parse(trimmed);
          if (obj.type === 'cwd' && obj.cwd) setCwd(obj.cwd);
          else if (obj.type === 'out' || obj.type === 'err') {
            lines.push(String(obj.text || '').replace(/\n$/, ''));
          } else if (obj.type === 'exit' && obj.code && obj.code !== 0) {
            ok = false;
          } else if (obj.error) {
            lines.push(String(obj.error));
            ok = false;
          }
        } catch {
          lines.push(trimmed);
        }
      };

      if (reader) {
        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const parts = buffer.split('\n');
          buffer = parts.pop() || '';
          for (const p of parts) processLine(p.trim());
          const liveText = lines.join('\n');
          setOutputLines((prev) =>
            prev.map((item, idx) => (idx === entryIndex ? { ...item, output: liveText } : item))
          );
        }
        if (buffer.trim()) processLine(buffer.trim());
      } else {
        const raw = await res.text();
        for (const l of raw.split('\n')) processLine(l.trim());
      }
      output = lines.join('\n');
    } catch {
      output = 'Error: failed to reach /api/terminal/exec';
      ok = false;
    } finally {
      setRunning(false);
    }

    setLastExitOk(ok);
    setOutputLines((prev) =>
      prev.map((item, idx) => (idx === entryIndex ? { ...item, output } : item))
    );
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (status !== 'connected' || running) return;

    if (e.ctrlKey && e.key.toLowerCase() === 'c') {
      const sel = window.getSelection()?.toString();
      if (sel) {
        navigator.clipboard?.writeText(sel);
        return;
      }
    }

    if (e.ctrlKey && e.key.toLowerCase() === 'r') {
      e.preventDefault();
      setIsReverseSearch((p) => !p);
      setSearchQuery('');
      setSelectedIdx(0);
      return;
    }
    if (e.ctrlKey && e.key.toLowerCase() === 'l') {
      e.preventDefault();
      setOutputLines([]);
      return;
    }

    if (isReverseSearch) {
      if (e.key === 'Escape' || (e.ctrlKey && e.key.toLowerCase() === 'c')) {
        e.preventDefault();
        setIsReverseSearch(false);
        setSearchQuery('');
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        setSelectedIdx((p) => (filteredHistory.length > 0 ? (p + 1) % filteredHistory.length : 0));
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setSelectedIdx((p) => (filteredHistory.length > 0 ? (p - 1 + filteredHistory.length) % filteredHistory.length : 0));
      } else if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        const chosen = filteredHistory[selectedIdx];
        setIsReverseSearch(false);
        setSearchQuery('');
        if (chosen) setCommandInput(chosen.cmd);
      }
    } else if (e.key === 'Enter') {
      e.preventDefault();
      runCommand(commandInput);
    }
  };

  const handleReconnect = () => {
    setStatus('connecting');
    setTimeout(() => setStatus('connected'), 250);
  };

  return (
    <div
      style={{
        width: '100%',
        background: '#1b1e21',
        border: '1px solid #2b3036',
        borderRadius: 12,
        overflow: 'hidden',
        display: 'flex',
        flexDirection: 'column',
      }}
    >
      <div
        style={{
          height: 44,
          padding: '0 16px',
          background: '#171a1d',
          borderBottom: '1px solid #2b3036',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 12,
          userSelect: 'none',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <span
            onClick={() => setStatus('disconnected')}
            title="Disconnect"
            style={{ width: 12, height: 12, borderRadius: '50%', background: '#ff5f56', cursor: 'pointer' }}
          />
          <span style={{ width: 12, height: 12, borderRadius: '50%', background: '#ffbd2e' }} />
          <span
            onClick={handleReconnect}
            title="Reconnect"
            style={{ width: 12, height: 12, borderRadius: '50%', background: '#27c93f', cursor: 'pointer' }}
          />
        </div>

        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 8,
            background: '#22262a',
            border: '1px solid #2f353c',
            borderRadius: 999,
            padding: '2px 12px',
            fontSize: 12,
            fontFamily: "'JetBrains Mono', monospace",
            color: '#d4d4d8',
          }}
        >
          <span
            style={{
              width: 8,
              height: 8,
              borderRadius: '50%',
              background: status === 'connected' ? '#22c55e' : status === 'connecting' ? '#f59e0b' : '#ef4444',
            }}
          />
          <span>ubuntu@aws-server · {status}</span>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
          <Tooltip title="Fuzzy History Search (Ctrl+R)">
            <Button
              type="text"
              size="small"
              icon={<SearchOutlined />}
              onClick={() => {
                setIsReverseSearch((p) => !p);
                setSearchQuery('');
                hiddenInputRef.current?.focus();
              }}
              style={{ color: isReverseSearch ? '#60a5fa' : '#9ca3af' }}
            />
          </Tooltip>
          <Tooltip title="Clear Terminal (Ctrl+L)">
            <Button
              type="text"
              size="small"
              icon={<ClearOutlined />}
              onClick={() => {
                setOutputLines([]);
                hiddenInputRef.current?.focus();
              }}
              style={{ color: '#9ca3af' }}
            />
          </Tooltip>
          <Tooltip title="Reconnect">
            <Button
              type="text"
              size="small"
              icon={<ReloadOutlined spin={status === 'connecting'} />}
              onClick={handleReconnect}
              style={{ color: '#9ca3af' }}
            />
          </Tooltip>
          <Tooltip title="Disconnect">
            <Button
              type="text"
              size="small"
              icon={<DisconnectOutlined />}
              onClick={() => setStatus('disconnected')}
              disabled={status !== 'connected'}
              style={{ color: '#9ca3af' }}
            />
          </Tooltip>
        </div>
      </div>

      <div
        ref={scrollRef}
        onClick={() => {
          if (!window.getSelection()?.toString()) {
            hiddenInputRef.current?.focus();
          }
        }}
        style={{
          fontFamily: "'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace",
          minHeight: 440,
          maxHeight: '65vh',
          overflowY: 'auto',
          background: '#1b1e21',
          padding: '16px 20px',
          fontSize: 13.5,
          lineHeight: 1.48,
          color: '#d4d4d8',
          cursor: 'text',
          position: 'relative',
        }}
      >
        <input
          ref={hiddenInputRef}
          type="text"
          value={isReverseSearch ? searchQuery : commandInput}
          onChange={(e) => {
            if (status !== 'connected') return;
            if (isReverseSearch) setSearchQuery(e.target.value);
            else setCommandInput(e.target.value);
          }}
          onKeyDown={handleKeyDown}
          onPaste={(e) => {
            const text = e.clipboardData.getData('text');
            if (!text || status !== 'connected') return;
            e.preventDefault();
            if (isReverseSearch) setSearchQuery((p) => p + text);
            else setCommandInput((p) => p + text);
          }}
          style={{ opacity: 0, position: 'absolute', pointerEvents: 'none', width: 0, height: 0 }}
          autoFocus
          aria-label="Terminal Input"
        />

        {status === 'disconnected' ? (
          <div style={{ textAlign: 'center', padding: '64px 0' }}>
            <p style={{ color: '#9ca3af', fontSize: 12, marginBottom: 12 }}>
              Session closed · ubuntu@aws-server
            </p>
            <Button type="primary" size="small" icon={<ReloadOutlined />} onClick={handleReconnect}>
              Reconnect
            </Button>
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <Powerlevel10kPrompt
              cwd={cwd}
              gitBranch={gitBranch}
              timestamp={clockTime}
              lastExitOk={lastExitOk}
            />

            {outputLines.map((item, index) => (
              <div key={index} style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                <div style={{ display: 'flex', alignItems: 'center', color: '#f3f4f6' }}>
                  <span style={{ color: '#22c55e', fontWeight: 700, marginRight: 10 }}>❯</span>
                  <span>{item.command}</span>
                </div>
                {item.output && (
                  <pre style={{ whiteSpace: 'pre-wrap', color: '#9ca3af', fontSize: 13, paddingLeft: 20, margin: 0, lineHeight: 1.5 }}>
                    {item.output}
                  </pre>
                )}
                <Powerlevel10kPrompt
                  cwd={item.prompt.cwd}
                  gitBranch={item.prompt.gitBranch}
                  timestamp={item.prompt.timestamp}
                  lastExitOk={item.prompt.lastExitOk}
                />
              </div>
            ))}

            {isReverseSearch ? (
              <div style={{ paddingTop: 4, userSelect: 'none' }}>
                {filteredHistory.map((item, idx) => {
                  const isSelected = idx === selectedIdx;
                  return (
                    <div
                      key={item.id}
                      onClick={(e) => {
                        e.stopPropagation();
                        setSelectedIdx(idx);
                        setIsReverseSearch(false);
                        setSearchQuery('');
                        setCommandInput(item.cmd);
                        hiddenInputRef.current?.focus();
                      }}
                      onMouseEnter={() => setSelectedIdx(idx)}
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        padding: '1px 4px',
                        borderRadius: 2,
                        cursor: 'pointer',
                        background: isSelected ? '#262b31' : 'transparent',
                        color: isSelected ? '#fff' : '#b4b8c0',
                        fontWeight: isSelected ? 600 : 400,
                      }}
                    >
                      <span style={{ width: 20, fontWeight: 700, color: isSelected ? '#ec4899' : 'transparent' }}>&gt;</span>
                      <span style={{ width: 44, color: isSelected ? '#e5e7eb' : '#8b929a' }}>{item.id}</span>
                      <span>{item.cmd}</span>
                    </div>
                  );
                })}
                <div style={{ paddingLeft: 12, paddingTop: 4, color: '#8b929a', fontSize: 12.5 }}>
                  {filteredHistory.length}/{historyList.length} +S
                </div>
                <div style={{ display: 'flex', alignItems: 'center', paddingTop: 2 }}>
                  <span style={{ color: '#60a5fa', fontWeight: 700, marginRight: 8 }}>&gt;</span>
                  <span style={{ color: '#fff' }}>{searchQuery}</span>
                  <span style={{ display: 'inline-block', width: 8, height: 16, background: '#e5e7eb', marginLeft: 2 }} />
                </div>
              </div>
            ) : (
              <div style={{ display: 'flex', alignItems: 'center', paddingTop: 4 }}>
                <span style={{ color: '#22c55e', fontWeight: 700, marginRight: 10 }}>❯</span>
                <span style={{ color: '#fff', whiteSpace: 'pre' }}>{commandInput}</span>
                <span style={{ display: 'inline-block', width: 8, height: 16, background: '#e5e7eb', marginLeft: 2 }} />
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
