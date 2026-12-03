import React, { useState } from 'react';
import { Card, Space, Button, Input, Typography, message } from 'antd';
import { SendOutlined, RobotOutlined } from '@ant-design/icons';
import type { ChatMessage } from '../types';

const { Text } = Typography;

const QUICK_PROMPTS = [
  'Check server health and resource usage',
  'Why might a deployment fail?',
  'How do I connect a custom domain?',
];

export const AiAssistantPage: React.FC = () => {
  const [prompt, setPrompt] = useState('');
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [loading, setLoading] = useState(false);

  const send = async (override?: string) => {
    const text = (override ?? prompt).trim();
    if (!text) return;
    setMessages((prev) => [...prev, { role: 'user', text }]);
    if (!override) setPrompt('');
    setLoading(true);
    try {
      const res = await fetch('/api/ai/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: text }),
      });
      const data = await res.json();
      const reply = data.reply || data.response || JSON.stringify(data);
      setMessages((prev) => [...prev, { role: 'assistant', text: reply }]);
    } catch {
      message.error('AI request failed');
    } finally {
      setLoading(false);
    }
  };

  return (
    <Card title={<><RobotOutlined /> NanoVercel AI Assistant</>}>
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Space wrap>
          {QUICK_PROMPTS.map((q) => (
            <Button key={q} size="small" onClick={() => send(q)}>
              {q}
            </Button>
          ))}
        </Space>
        <div className="nv-chat-scroll">
          {messages.length === 0 && (
            <Text type="secondary">Ask anything about your deployments, logs, or server health.</Text>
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
              <Text strong>{m.role === 'user' ? 'You' : 'NanoVercel AI'}: </Text>
              <pre style={{ whiteSpace: 'pre-wrap', margin: '4px 0 0' }}>{m.text}</pre>
            </Card>
          ))}
        </div>
        <Space.Compact style={{ width: '100%' }}>
          <Input
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            placeholder="Ask NanoVercel AI..."
            onPressEnter={() => send()}
          />
          <Button type="primary" icon={<SendOutlined />} onClick={() => send()} loading={loading}>
            Send
          </Button>
        </Space.Compact>
      </Space>
    </Card>
  );
};
