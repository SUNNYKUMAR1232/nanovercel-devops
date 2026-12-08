import React, { useEffect, useRef, useState } from 'react';
import { Card, Space, Button, Input, Select, Tag, Typography, message } from 'antd';
import { SendOutlined, RobotOutlined, ThunderboltOutlined, SettingOutlined, CloseOutlined, DeleteOutlined } from '@ant-design/icons';
import type { AIAction, ChatMessage, MetricsPayload } from '../types';

const { Text } = Typography;

const QUICK_PROMPTS = [
  'Diagnose any failing projects and suggest auto-fixes',
  'What is the current EC2 RAM and app status?',
  'Check DNS, SSL, and Cloudflare security status',
];

interface AiAssistantPageProps {
  metricsPayload: MetricsPayload;
  onRefresh: () => void;
  onClose?: () => void;
}

export const AiAssistantPage: React.FC<AiAssistantPageProps> = ({ metricsPayload, onRefresh, onClose }) => {
  const groqCfg = metricsPayload.groqAi || {};
  const isAiConfigured = Boolean(groqCfg.keySet);
  const [provider, setProvider] = useState(groqCfg.provider || 'groq');
  const [model, setModel] = useState(groqCfg.model || '');
  const [models, setModels] = useState<string[]>([]);
  const [apiKey, setApiKey] = useState('');
  const [showSettings, setShowSettings] = useState(!groqCfg.keySet);

  const [prompt, setPrompt] = useState('');
  const [messages, setMessages] = useState<ChatMessage[]>(() => {
    try {
      return JSON.parse(localStorage.getItem('nv_ai_chat_history') || '[]');
    } catch {
      return [];
    }
  });
  const [loading, setLoading] = useState(false);
  const debounceRef = useRef<number | null>(null);

  const fetchLiveModels = async (prov: string, draftKey?: string) => {
    try {
      const res = await fetch('/api/ai/models', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider: prov, apiKey: (draftKey ?? apiKey).trim() }),
      });
      const data = await res.json();
      if (Array.isArray(data.models) && data.models.length > 0) {
        setModels(data.models);
        if (!data.models.includes(model)) {
          setModel(data.models[0]);
        }
      } else {
        setModels([]);
      }
    } catch {
      setModels([]);
    }
  };

  useEffect(() => {
    if (groqCfg.provider) setProvider(groqCfg.provider);
    if (groqCfg.model) setModel(groqCfg.model);
    if (groqCfg.keySet) {
      setShowSettings(false);
      fetchLiveModels(groqCfg.provider || 'groq');
    }
  }, [groqCfg.keySet, groqCfg.provider, groqCfg.model]);

  const handleKeyInput = (val: string) => {
    setApiKey(val);
    if (debounceRef.current) window.clearTimeout(debounceRef.current);
    debounceRef.current = window.setTimeout(() => {
      fetchLiveModels(provider, val);
    }, 350);
  };

  const saveConfig = async () => {
    try {
      const res = await fetch('/api/ai/config', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider, apiKey: apiKey.trim(), model }),
      });
      const data = await res.json();
      if (!res.ok) {
        message.error(data.error || 'Failed to save AI config');
        return;
      }
      setApiKey('');
      setShowSettings(false);
      message.success('AI provider & model saved');
      onRefresh();
    } catch {
      message.error('Failed to save AI config');
    }
  };

  const runAction = async (act: AIAction) => {
    try {
      const res = await fetch('/api/ai/autofix', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(act),
      });
      const data = await res.json();
      if (!res.ok) {
        message.error(data.error || 'Action failed');
        return;
      }
      message.success(data.message || 'Action executed');
      onRefresh();
    } catch {
      message.error('Auto-fix request failed');
    }
  };

  const send = async (override?: string) => {
    const text = (override ?? prompt).trim();
    if (!text) return;
    if (!isAiConfigured) {
      setShowSettings(true);
      message.info('Connect an AI provider before starting a chat.');
      return;
    }
    if (loading) return;
    const nextUser: ChatMessage[] = [...messages, { role: 'user', text }];
    setMessages(nextUser);
    localStorage.setItem('nv_ai_chat_history', JSON.stringify(nextUser.slice(-30)));
    if (!override) setPrompt('');
    setLoading(true);
    try {
      const res = await fetch('/api/ai/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt: text }),
      });
      const data = await res.json();
      if (!res.ok) {
        message.error(data.error || 'AI request failed');
        return;
      }
      const nextAll: ChatMessage[] = [
        ...nextUser,
        { role: 'assistant', text: data.answer || '', model: data.model, actions: data.actions || [] },
      ];
      setMessages(nextAll);
      localStorage.setItem('nv_ai_chat_history', JSON.stringify(nextAll.slice(-30)));
    } catch {
      message.error('AI request failed');
    } finally {
      setLoading(false);
    }
  };

  return (
    <Card
      title={
        <Space>
          <RobotOutlined />
          <span>NanoVercel AI</span>
          {groqCfg.keySet && <Tag color="green">{provider} · {model}</Tag>}
        </Space>
      }
      extra={
        <Space size={4}>
          <Button size="small" type="text" icon={<SettingOutlined />} title="AI Settings" onClick={() => setShowSettings((v) => !v)} />
          <Button
            size="small"
            type="text"
            icon={<DeleteOutlined />}
            title="Clear Chat"
            onClick={() => {
              setMessages([]);
              localStorage.removeItem('nv_ai_chat_history');
            }}
          />
          {onClose && (
            <Button size="small" type="text" icon={<CloseOutlined />} title="Close" onClick={onClose} />
          )}
        </Space>
      }
      style={{ height: '100%', display: 'flex', flexDirection: 'column', borderRadius: 16 }}
      styles={{ body: { flex: 1, display: 'flex', flexDirection: 'column', overflow: 'hidden', padding: 14, gap: 10 } }}
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        {showSettings && (
          <Card size="small" title="Connect Your AI Provider">
            <Space wrap style={{ width: '100%' }}>
              <Select
                value={provider}
                style={{ width: 170 }}
                onChange={(v) => {
                  setProvider(v);
                  fetchLiveModels(v);
                }}
                options={[
                  { value: 'groq', label: 'Groq (Ultra-Fast)' },
                  { value: 'apinex', label: 'APInex (Free Models)' },
                  { value: 'opencode', label: 'OpenCode' },
                  { value: 'openai', label: 'OpenAI' },
                  { value: 'anthropic', label: 'Anthropic Claude' },
                ]}
              />
              <Input.Password
                placeholder="Paste API Key (gsk_... / sk-...)"
                value={apiKey}
                onChange={(e) => handleKeyInput(e.target.value)}
                style={{ width: 240 }}
              />
              <Select
                value={model || undefined}
                placeholder="Paste key to load live models"
                style={{ width: 230 }}
                onChange={setModel}
                options={models.map((m) => ({ value: m, label: m }))}
              />
              <Button type="primary" onClick={saveConfig} disabled={!apiKey.trim() && !isAiConfigured}>
                Save &amp; Chat
              </Button>
            </Space>
          </Card>
        )}

        {!isAiConfigured && (
          <Text type="secondary">Connect and save an AI provider to enable chat and suggested prompts.</Text>
        )}
        <Space wrap>
          {QUICK_PROMPTS.map((q) => (
            <Button key={q} size="small" disabled={!isAiConfigured || loading} onClick={() => send(q)}>
              {q}
            </Button>
          ))}
        </Space>

        <div className="nv-chat-scroll">
          {messages.length === 0 && (
            <Text type="secondary">Ask anything about your deployments, logs, domains, or server health.</Text>
          )}
          {messages.map((m, idx) => (
            <Card
              key={idx}
              size="small"
              style={{
                alignSelf: m.role === 'user' ? 'flex-end' : 'flex-start',
                maxWidth: '85%',
              }}
            >
              <Text strong>{m.role === 'user' ? 'You' : m.model || 'NanoVercel AI'}: </Text>
              <pre style={{ whiteSpace: 'pre-wrap', margin: '4px 0 0' }}>{m.text}</pre>
              {m.actions && m.actions.length > 0 && (
                <Space wrap style={{ marginTop: 8 }}>
                  {m.actions.map((a, aIdx) => (
                    <Button
                      key={aIdx}
                      size="small"
                      type="primary"
                      icon={<ThunderboltOutlined />}
                      onClick={() => runAction(a)}
                    >
                      {a.label || a.action}
                    </Button>
                  ))}
                </Space>
              )}
            </Card>
          ))}
        </div>

        <Space.Compact style={{ width: '100%' }}>
          <Input
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            placeholder={isAiConfigured ? 'Ask NanoVercel AI...' : 'Connect an AI provider to start chatting'}
            disabled={!isAiConfigured || loading}
            onPressEnter={() => send()}
          />
          <Button type="primary" icon={<SendOutlined />} onClick={() => send()} loading={loading} disabled={!isAiConfigured}>
            Send
          </Button>
        </Space.Compact>
      </Space>
    </Card>
  );
};
