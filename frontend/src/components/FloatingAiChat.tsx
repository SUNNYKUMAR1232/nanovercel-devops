import React, { useEffect, useRef, useState } from 'react';
import { Button, Input, Space, Tag, Tooltip, Typography, message } from 'antd';
import {
  CloseOutlined,
  ExpandOutlined,
  RobotOutlined,
  SendOutlined,
  SettingOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import type { AIAction, ChatMessage, MetricsPayload } from '../types';

const { Text } = Typography;

const QUICK_PROMPTS = [
  'Diagnose any failing projects',
  'Check server RAM, CPU & uptime',
  'Inspect DNS & SSL status',
];

interface FloatingAiChatProps {
  metricsPayload: MetricsPayload;
  onRefresh: () => void;
  onOpenFullPage: () => void;
}

export const FloatingAiChat: React.FC<FloatingAiChatProps> = ({
  metricsPayload,
  onRefresh,
  onOpenFullPage,
}) => {
  const [open, setOpen] = useState(false);
  const [prompt, setPrompt] = useState('');
  const [loading, setLoading] = useState(false);
  const [messages, setMessages] = useState<ChatMessage[]>(() => {
    try {
      return JSON.parse(localStorage.getItem('nv_ai_chat_history') || '[]');
    } catch {
      return [];
    }
  });
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const groqCfg = metricsPayload.groqAi || {};

  useEffect(() => {
    if (open && scrollRef.current) {
      scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
    }
  }, [open, messages]);

  const send = async (override?: string) => {
    const text = (override ?? prompt).trim();
    if (!text || loading) return;
    const nextUser: ChatMessage[] = [...messages, { role: 'user', text }];
    setMessages(nextUser);
    localStorage.setItem('nv_ai_chat_history', JSON.stringify(nextUser.slice(-30)));
    if (!override) setPrompt('');
    setLoading(true);
    try {
      const res = await fetch('/api/ai/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt: text, history: nextUser.slice(-6) }),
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

  return (
    <div className="nv-fab-wrap">
      {open && (
        <div className="nv-fab-panel">
          <div className="nv-fab-header">
            <Space size={8}>
              <div className="nv-fab-avatar">
                <RobotOutlined />
              </div>
              <div>
                <div style={{ fontWeight: 600, fontSize: 13, color: '#fff', lineHeight: 1.2 }}>
                  NanoVercel AI
                </div>
                <Text type="secondary" style={{ fontSize: 11 }}>
                  {groqCfg.keySet ? `${groqCfg.provider || 'groq'} · ${groqCfg.model || 'ready'}` : 'Provider not configured'}
                </Text>
              </div>
            </Space>
            <Space size={4}>
              <Tooltip title="Open full AI Assistant">
                <Button
                  type="text"
                  size="small"
                  icon={<ExpandOutlined />}
                  onClick={() => {
                    setOpen(false);
                    onOpenFullPage();
                  }}
                />
              </Tooltip>
              <Button
                type="text"
                size="small"
                icon={<CloseOutlined />}
                onClick={() => setOpen(false)}
              />
            </Space>
          </div>

          {!groqCfg.keySet && (
            <div
              style={{
                padding: '8px 12px',
                background: 'rgba(250, 173, 20, 0.12)',
                borderBottom: '1px solid rgba(250, 173, 20, 0.25)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
              }}
            >
              <Text style={{ fontSize: 12, color: '#ffd666' }}>
                Connect Groq / OpenAI / Anthropic key to chat
              </Text>
              <Button
                size="small"
                type="primary"
                icon={<SettingOutlined />}
                onClick={() => {
                  setOpen(false);
                  onOpenFullPage();
                }}
              >
                Setup
              </Button>
            </div>
          )}

          <div className="nv-fab-messages" ref={scrollRef}>
            {messages.length === 0 ? (
              <div style={{ padding: '12px 4px' }}>
                <Text type="secondary" style={{ fontSize: 12, display: 'block', marginBottom: 10 }}>
                  Hi! Ask me about failing builds, server load, DNS, or click a quick prompt:
                </Text>
                <Space direction="vertical" size={6} style={{ width: '100%' }}>
                  {QUICK_PROMPTS.map((q) => (
                    <Button
                      key={q}
                      size="small"
                      block
                      style={{ textAlign: 'left', height: 'auto', whiteSpace: 'normal', padding: '6px 10px' }}
                      onClick={() => send(q)}
                    >
                      {q}
                    </Button>
                  ))}
                </Space>
              </div>
            ) : (
              messages.map((m, idx) => (
                <div
                  key={idx}
                  style={{
                    alignSelf: m.role === 'user' ? 'flex-end' : 'flex-start',
                    maxWidth: '88%',
                    background: m.role === 'user' ? 'rgba(124, 58, 237, 0.28)' : 'rgba(255, 255, 255, 0.05)',
                    border: `1px solid ${m.role === 'user' ? 'rgba(167, 139, 250, 0.45)' : 'rgba(255, 255, 255, 0.08)'}`,
                    borderRadius: 10,
                    padding: '8px 11px',
                  }}
                >
                  <div style={{ fontSize: 11, color: '#9ca3af', marginBottom: 2 }}>
                    {m.role === 'user' ? 'You' : m.model || 'NanoVercel AI'}
                  </div>
                  <div style={{ whiteSpace: 'pre-wrap', fontSize: 13, color: '#f3f4f6', lineHeight: 1.45 }}>
                    {m.text}
                  </div>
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
                          {a.label || `${a.action} ${a.name || ''}`}
                        </Button>
                      ))}
                    </Space>
                  )}
                </div>
              ))
            )}
            {loading && (
              <Tag color="purple" style={{ alignSelf: 'flex-start' }}>
                Thinking...
              </Tag>
            )}
          </div>

          <div className="nv-fab-input">
            <Input
              size="middle"
              placeholder="Ask AI DevOps assistant..."
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              onPressEnter={() => send()}
            />
            <Button
              type="primary"
              icon={<SendOutlined />}
              loading={loading}
              onClick={() => send()}
            />
          </div>
        </div>
      )}

      <Tooltip title={open ? 'Close AI Chat' : 'NanoVercel AI Assistant'} placement="left">
        <button
          type="button"
          className="nv-fab-button"
          aria-label="Toggle AI Assistant Chat"
          onClick={() => setOpen((v) => !v)}
        >
          {open ? <CloseOutlined style={{ fontSize: 20 }} /> : <RobotOutlined style={{ fontSize: 22 }} />}
          {!open && <span className={`nv-fab-dot ${groqCfg.keySet ? 'online' : 'warn'}`} />}
        </button>
      </Tooltip>
    </div>
  );
};
