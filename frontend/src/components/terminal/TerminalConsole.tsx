import { PageLoader } from '../shared/PageLoader'
import { StarFilled, StarOutlined } from '@ant-design/icons';
import { message } from 'antd';
import './terminalConsole.css';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Alert, Button, Select, theme } from 'antd';
import { ClearOutlined, CodeOutlined, ReloadOutlined, SearchOutlined, DisconnectOutlined } from '@ant-design/icons';
import { controlPlane } from '../../projectList';
import type { useFleet } from '../../useFleet';

interface HistoryItem {
  id: number;
  cmd: string;
}

interface PromptSnapshot {
  cwd: string;
  timestamp: string;
}

interface OutputEntry {
  failed?: boolean;
  prompt: PromptSnapshot;
  command: string;
  output: string;
}

type ConsoleProps = {source: ReturnType<typeof useFleet>; scope: string};

export function TerminalConsole(props: ConsoleProps) {
  if (!props.source.fleet && !props.source.error) return <PageLoader size="panel" label="Loading terminal" />;
  return <MachinePicker {...props} key={props.source.fleet ? 'loaded' : 'error'} />;
}

function MachinePicker({source, scope}: ConsoleProps) {
  const {fleet, error, reload} = source;
  const {token} = theme.useToken();
  const machines = fleet?.machines.map(m => ({
    value: m.id, label: m.name, status: m.status, configured: m.terminalConfigured
  })) ?? [];
  if (fleet?.includeHost) machines.unshift({value:'__host__', label:controlPlane.name, status:'connected', configured:true});
  const storageKey = 'nv-terminal-default:' + scope;
  const [preferred, setPreferred] = useState(() => {
    const ready = machines.filter(m => m.status === 'connected' && m.configured);
    const initial = ready.find(m => m.label === 'aws-server2') ?? ready[0];
    try { return localStorage.getItem(storageKey) ?? initial?.value ?? ''; }
    catch { return initial?.value ?? ''; }
  });
  // Never switch the active shell on a fleet refresh.
  const [id, select] = useState(preferred);
  const target = machines.find(m => m.value === id);
  const isDefault = !!target && preferred === id;
  function toggleDefault() {
    if (!target) return;
    const next = isDefault ? '' : id;
    try {
      localStorage.setItem(storageKey, next);
      setPreferred(next);
      message.success(next ? 'Default terminal saved for this browser' : 'Default cleared. Choose a machine on your next visit.');
    } catch { message.error('Browser storage is unavailable. Default unchanged.'); }
  }
  const notice = error ? 'Could not refresh machines. Retry before running commands.'
    : !fleet ? '' : !machines.length ? 'Add a machine in Resources to use the terminal.'
    : !target ? id ? 'This machine is no longer available. Select another machine.' : 'Select a machine to start a session.'
    : target.status !== 'connected' ? 'This machine is ' + target.status + '. Waiting for an agent heartbeat.'
    : !target.configured ? 'Waiting for the terminal. If this persists, update the agent from Resources → Agent setup.' : '';
  return <section aria-label="Machine terminal" style={{background:token.colorBgContainer, color:token.colorText, border:'1px solid '+token.colorBorderSecondary,borderRadius:14,overflow:'hidden'}}>
    <div className="nv-terminal-head" style={{borderColor:token.colorBorderSecondary}}>
      <span className="nv-terminal-logo"><CodeOutlined /></span>
      <div className="nv-terminal-picker">
        <span style={{color:token.colorTextSecondary}}>Terminal machine</span>
        <Select aria-label="Terminal machine" variant="borderless" placeholder="Select machine" showSearch={{optionFilterProp:'label'}}
          value={target?.value} options={machines} onChange={select}
          optionRender={({data}) => <div className="nv-terminal-option">
            <span style={{color:data.status==='connected'?token.colorSuccess:token.colorTextSecondary}}>●</span>
            <span>{data.label}</span>
            {preferred===data.value && <StarFilled aria-label="Default" style={{color:token.colorWarning}}/>}
            <small style={{color:token.colorTextSecondary}}>{data.status}</small>
          </div>}/>
      </div>
      <Button className="nv-terminal-default" disabled={!target} aria-pressed={isDefault}
        title={isDefault?'Remove default terminal machine':'Open this machine by default in this browser'}
        icon={isDefault?<StarFilled style={{color:token.colorWarning}}/>:<StarOutlined/>}
        onClick={toggleDefault}>{isDefault?'Default':'Set as default'}</Button>
      <Button type="text" title="Refresh machines" aria-label="Refresh machines" icon={<ReloadOutlined/>} onClick={reload}/>
    </div>
    {notice ? <Alert style={{margin:16}} type={error?'warning':'info'} title={notice}/> : target ? <Session key={target.value} machineId={target.value}/> : <PageLoader size="panel" label="Loading terminal" />}
  </section>
}

function Session({machineId}:{machineId:string}) {
  const {token} = theme.useToken();
  const [status,setStatus] = useState<'connected'|'disconnected'>('connected');
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const [cwd, setCwd] = useState('~');
  const [clockTime, setClockTime] = useState(() => new Date().toLocaleTimeString());
  const [historyList, setHistoryList] = useState<HistoryItem[]>([]);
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
  }, [isReverseSearch, status, running]);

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
      timestamp: clockTime,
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
      request.current = new AbortController();
      const res = await fetch('/api/terminal/exec', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        signal: request.current.signal,
        body: JSON.stringify({ command: cmd, cwd, machineId }),
      });

      ok = res.ok;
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

    setOutputLines((prev) =>
      prev.map((item, idx) => (idx === entryIndex ? { ...item, output, failed: !ok } : item))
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


  const prompt = (snapshot: PromptSnapshot, failed?:boolean) => <div className="nv-terminal-prompt">
    <strong style={{color:token.colorPrimaryText}}>{snapshot.cwd}</strong>
    {failed && <span style={{color:token.colorErrorText,background:token.colorErrorBg}}>Command failed</span>}
    <small style={{color:token.colorTextSecondary}}>{snapshot.timestamp}</small>
  </div>;
  return <>
    <div className="nv-terminal-tools" style={{borderColor:token.colorBorderSecondary}}>
      <span role="status" style={{color:status==='disconnected'?token.colorTextSecondary:running?token.colorPrimaryText:token.colorSuccessText}}>
        {status==='disconnected'?'Closed':running?'Running…':machineId==='__host__'?'Local shell':'Remote shell'}
      </span>
      <kbd>Ctrl + R</kbd>
      <Button type="text" title="Search history (Ctrl+R)" aria-label="Search history" disabled={running || status==='disconnected'} icon={<SearchOutlined/>} onClick={()=>{setIsReverseSearch(!isReverseSearch);setSearchQuery('');setSelectedIdx(0)}}/>
      <Button type="text" title="Clear output" aria-label="Clear output" disabled={running} icon={<ClearOutlined/>} onClick={()=>setOutputLines([])}/>
      <Button type="text" title="Close session" aria-label="Close session" disabled={status==='disconnected'} icon={<DisconnectOutlined/>} onClick={()=>{request.current?.abort();setStatus('disconnected');setIsReverseSearch(false);setCommandInput('');setCwd('~');setHistoryList([]);setOutputLines([])}}/>
    </div>
    <div ref={scrollRef} className="nv-terminal-screen" onClick={()=>{if(!window.getSelection()?.toString()) hiddenInputRef.current?.focus()}}>
      {status==='disconnected'?<Button onClick={()=>setStatus('connected')}>Reopen terminal</Button>:<>
        {outputLines.map((entry,i)=><div key={i} className="nv-terminal-block" style={{borderColor:entry.failed?token.colorErrorBorder:token.colorBorderSecondary}}>
          {prompt(entry.prompt,entry.failed)}
          <div><b style={{color:token.colorSuccess}}>&#10095; </b>{entry.command}</div>
          {entry.output && <pre style={{color:entry.failed?token.colorErrorText:token.colorText}}>{entry.output}</pre>}
        </div>)}
        {!running && <div className="nv-terminal-input" style={{borderColor:token.colorPrimaryBorder}}>
          {prompt({cwd,timestamp:clockTime})}
          {isReverseSearch && filteredHistory.map((item,i)=><div key={item.id} style={{background:i===selectedIdx?token.colorPrimaryBg:undefined}}>{item.cmd}</div>)}
          <div style={{display:'flex',gap:10}}>
            <b style={{color:token.colorSuccess}}>{isReverseSearch?'Search':'\u276f'}</b>
            <input ref={hiddenInputRef} aria-label="Terminal command" autoComplete="off" spellCheck={false} style={{background:'transparent',color:token.colorText,caretColor:token.colorPrimary,outline:'none',border:0,font:'inherit',minWidth:0,flex:1}} value={isReverseSearch?searchQuery:commandInput} onKeyDown={handleKeyDown} onChange={e=>{if(isReverseSearch){setSearchQuery(e.target.value);setSelectedIdx(0)}else setCommandInput(e.target.value)}}/>
          </div>
        </div>}
      </>}
    </div>
  </>
}
