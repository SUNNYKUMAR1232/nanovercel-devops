import { AppstoreOutlined, ClusterOutlined, DatabaseOutlined, DockerOutlined, HistoryOutlined, PartitionOutlined } from '@ant-design/icons'
import { useId, useState, type ReactNode } from 'react'
import './dockerTabs.css'

const icons = {
  containers: DockerOutlined,
  images: AppstoreOutlined,
  volumes: DatabaseOutlined,
  networks: PartitionOutlined,
  stacks: ClusterOutlined,
  history: HistoryOutlined,
}

type Tab = { key: keyof typeof icons; label: string; count: number; children: ReactNode }

export function DockerTabs({ items }: { items: Tab[] }) {
  const prefix = useId()
  const [selected, select] = useState(0)
  return <div className="nv-docker-tabs">
    <div className="nv-docker-nav" role="tablist" aria-label="Docker resources">
      {items.map(({ key, label, count }, index) => {
        const Icon = icons[key]
        return <button type="button" role="tab" key={key} data-section={key}
          id={prefix + key} aria-selected={index === selected} aria-controls={prefix + key + '-panel'}
          tabIndex={index === selected ? 0 : -1} onClick={() => select(index)}
          onKeyDown={event => {
            const next = { ArrowLeft: index - 1, ArrowRight: index + 1, Home: 0, End: items.length - 1 }[event.key]
            if (next === undefined) return
            event.preventDefault()
            const position = (next + items.length) % items.length
            select(position)
            document.getElementById(prefix + items[position].key)?.focus()
          }}>
          <Icon aria-hidden />
          <span>{label}</span>
          <b>{count}</b>
        </button>
      })}
    </div>
    {items.map(({ key, children }, index) => <div key={key} role="tabpanel" id={prefix + key + '-panel'}
      aria-labelledby={prefix + key} hidden={index !== selected} tabIndex={0} data-section={key}>
      {index === selected && children}
    </div>)}
  </div>
}
