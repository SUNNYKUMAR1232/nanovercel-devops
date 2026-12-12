import { memo, useRef, type ReactNode } from 'react'
import { Button, message } from 'antd'
import { CopyOutlined } from '@ant-design/icons'
import Markdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'

function CodeBlock({ children }: { children?: ReactNode }) {
  const block = useRef<HTMLPreElement>(null)
  return <div className="nv-md-code">
    <Button size="small" type="text" icon={<CopyOutlined />} onClick={async () => {
      try {
        await navigator.clipboard.writeText(block.current?.textContent?.replace(/\n$/, '') || '')
        message.success('Code copied')
      } catch { message.error('Select the code to copy it manually.') }
    }}>Copy code</Button>
    <pre ref={block}>{children}</pre>
  </div>
}

const components: Components = {
  pre: CodeBlock,
  table: ({ children }) => <div className="nv-md-table"><table>{children}</table></div>,
  img: ({ alt }) => <span>{alt}</span>,
  a: ({ href, children }) => href && /^https?:\/\//i.test(href)
    ? <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>
    : <span>{children}</span>,
}

export default memo(function AssistantMarkdown({ text }: { text: string }) {
  return <div className="nv-md">
    <Markdown remarkPlugins={[remarkGfm]} components={components}>{text}</Markdown>
  </div>
})
