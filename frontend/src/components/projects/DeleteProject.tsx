import { useState } from 'react'
import { Button, Modal, theme } from 'antd'
import { DeleteOutlined, FolderOutlined } from '@ant-design/icons'
import type { Project } from '../../types'
import './deleteProject.css'

type Props = { project: Project; onDelete: () => Promise<boolean> }

export function DeleteProject({ project, onDelete }: Props) {
  const { token } = theme.useToken()
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)

  async function confirm() {
    if (busy) return
    setBusy(true)
    setFailed(false)
    try {
      if (await onDelete()) setOpen(false)
      else setFailed(true)
    } finally {
      setBusy(false)
    }
  }

  return <>
    <Button size="small" danger icon={<DeleteOutlined />} onClick={() => {
      setFailed(false)
      setOpen(true)
    }} aria-label={`Permanently delete ${project.name}`}>
      Delete permanently
    </Button>
    <Modal centered width={452} open={open} className="nv-delete-project"
      closable={false} mask={{ closable: !busy }} keyboard={!busy}
      onCancel={() => { if (!busy) setOpen(false) }}
      title={<span className="nv-delete-title">
        <span style={{ background: token.colorErrorBg, color: token.colorErrorText }}><DeleteOutlined /></span>
        Permanently delete project?
      </span>}
      footer={<div className="nv-delete-actions">
        <Button disabled={busy} onClick={() => setOpen(false)}>Cancel</Button>
        <Button className="nv-delete-confirm" color="danger" variant="solid"
          loading={busy} onClick={confirm}>
          {busy ? 'Deleting…' : 'Delete permanently'}
        </Button>
      </div>}>
      <div className="nv-delete-target" style={{ background: token.colorFillQuaternary, borderColor: token.colorBorderSecondary }}>
        <FolderOutlined style={{color: token.colorTextSecondary}} />
        <div>
          <strong>{project.name || project.id}</strong>
          {project.host && <div style={{color: token.colorTextSecondary}}>{project.host}</div>}
        </div>
      </div>
      <p style={{ color: token.colorTextSecondary }}>
        This requests removal of the project files, service, and Caddy configuration from the server.
        Project-owned Compose volumes and networks are also removed, permanently deleting their database data.
        External volumes and networks are kept.
      </p>
      <strong style={{color: token.colorErrorText}}>You can’t undo this action.</strong>
      {failed && <div role="alert" style={{color: token.colorErrorText}}>
        Couldn’t confirm deletion. Refresh Trash to check the project before retrying.
      </div>}
    </Modal>
  </>
}
