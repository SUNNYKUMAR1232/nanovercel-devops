import { PageLoader } from './PageLoader'
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Alert, Button, Select, theme } from 'antd';
import { ClearOutlined, CodeOutlined, ReloadOutlined, SearchOutlined, DisconnectOutlined } from '@ant-design/icons';
import { controlPlane } from '../projectList';
import type { useFleet } from '../useFleet';

interface HistoryItem {
  id: number;
  cmd: string;
}

interface PromptSnapshot {
  cwd: string;
  timestamp: string;
  lastExitOk: boolean;
}

interface OutputEntry {
  prompt: PromptSnapshot;
  command: string;
  output: string;
}

export function TerminalConsole({source}: {source: ReturnType<typeof useFleet>}) {
  const {fleet, error, reload} = source;
  const [selection, select] = useState<string>();
  const {token} = theme.useToken();
  const machines = fleet?.machines.map(m => ({
    value: m.id, label: m.name, status: m.status, configured: m.terminalConfigured
  })) ?? [];
  if (fleet?.includeHost) machines.unshift({value:'__host__', label:controlPlane.name, status:'connected', configured:true});
  const id = selection ?? (fleet?.includeHost ? '__host__' : undefined);
  const target = machines.find(m => m.value === id);
  const notice = error ? 'Could not refresh machines. Retry before running commands.'
    : !fleet ? '' : !machines.length ? 'Add a machine in Resources to use the terminal.'
    : !target ? 'Select a machine to start a session.'
    : target.status !== 'connected' ? 'This machine is ' + target.status + '. Waiting for an agent heartbeat.'
    : !target.configured ? 'SSH is not configured. Ask the administrator to map this machine ID in NANOVERCEL_TERMINAL_SSH: ' + target.value : '';
  return <section aria-label="Machine terminal" style={{background:token.colorBgContainer, color:token.colorText, border:'1px solid '+token.colorBorderSecondary,borderRadius:14,overflow:'hidden'}}>
    <div style={{display:'flex',alignItems:'center',gap:10,padding:12,background:token.colorFillQuaternary,borderBottom:'1px solid '+token.colorBorderSecondary}}>
      <CodeOutlined style={{fontSize:18,color:token.colorPrimary}}/>
      <Select aria-label="Machine" placeholder="Select machine" style={{width:300,minWidth:0, maxWidth:'75%'}} value={target?.value} options={machines} onChange={select}/>
      <Button style={{marginLeft:'auto'}} type="text" title="Refresh machines" aria-label="Refresh machines" icon={<ReloadOutlined/>} onClick={reload}/>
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
  const [lastExitOk, setLastExitOk] = useState(true);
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


  const prompt = (snapshot: PromptSnapshot) => <div style={{display:'flex',alignItems:'center',flexWrap:'wrap',gap:8,margin:'12px 0 6px'}}>
    <strong style={{color:token.colorPrimary,background:token.colorPrimaryBg,padding:'2px 9px',borderRadius:5,overflowWrap:'anywhere'}}>{snapshot.cwd}</strong>
    <span style={{color:snapshot.lastExitOk?token.colorSuccess:token.colorError}}>{snapshot.lastExitOk?'':'Command failed'}</span>
    <small style={{marginLeft:'auto',color:token.colorTextSecondary}}>{snapshot.timestamp}</small>
  </div>;
  return <>
    <div style={{display:'flex',alignItems:'center',gap:4,padding:'6px 12px'}}>
      <span style={{marginRight:'auto',color:token.colorTextSecondary,fontSize:12}}>{status==='disconnected'?'Closed':running?'Running...':machineId==='__host__'?'Local shell':'SSH'}</span>
      <Button type="text" title="Search history (Ctrl+R)" aria-label="Search history" disabled={running || status==='disconnected'} icon={<SearchOutlined/>} onClick={()=>{setIsReverseSearch(!isReverseSearch);setSearchQuery('');setSelectedIdx(0)}}/>
      <Button type="text" title="Clear output" aria-label="Clear output" disabled={running} icon={<ClearOutlined/>} onClick={()=>setOutputLines([])}/>
      <Button type="text" title="Close session" aria-label="Close session" disabled={status==='disconnected'} icon={<DisconnectOutlined/>} onClick={()=>{request.current?.abort();setStatus('disconnected');setIsReverseSearch(false);setCommandInput('');setCwd('~');setHistoryList([]);setOutputLines([])}}/>
    </div>
    <div ref={scrollRef} style={{height:'clamp(260px, calc(100dvh - 270px), 900px)',overflow:'auto',padding:'0 20px 64px',font:'13px/1.6 ui-monospace, Consolas, monospace',overflowWrap:'anywhere'}} onClick={()=>hiddenInputRef.current?.focus()}>
      {status==='disconnected'?<Button onClick={()=>setStatus('connected')}>Reopen terminal</Button>:<>
        {outputLines.map((entry,i)=><div key={i}>
          {prompt(entry.prompt)}
          <div><b style={{color:token.colorSuccess}}>&#10095; </b>{entry.command}</div>
          <pre style={{whiteSpace:'pre-wrap',font:'inherit',margin:'4px 0'}}>{entry.output}</pre>
        </div>)}
        {!running && <>
          {prompt({cwd,timestamp:clockTime,lastExitOk})}
          {isReverseSearch && filteredHistory.map((item,i)=><div key={item.id} style={{background:i===selectedIdx?token.colorPrimaryBg:undefined}}>{item.cmd}</div>)}
          <div style={{display:'flex',gap:10}}>
            <b style={{color:token.colorSuccess}}>{isReverseSearch?'Search':'\u276f'}</b>
            <input ref={hiddenInputRef} aria-label="Terminal command" autoComplete="off" spellCheck={false} style={{background:'transparent',color:token.colorText,caretColor:token.colorPrimary,outline:'none',border:0,font:'inherit',minWidth:0,flex:1}} value={isReverseSearch?searchQuery:commandInput} onKeyDown={handleKeyDown} onChange={e=>{if(isReverseSearch){setSearchQuery(e.target.value);setSelectedIdx(0)}else setCommandInput(e.target.value)}}/>
          </div>
        </>}
      </>}
    </div>
  </>
}
