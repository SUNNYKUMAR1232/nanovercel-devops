import { useEffect, useState } from 'react'
import type { MachineRecord } from './types'

type Fleet = { machines: MachineRecord[]; workspaceId?: string; includeHost: boolean; hostDeployable: boolean }

export function useFleet(active: boolean) {
  const [fleet, setFleet] = useState<Fleet>()
  const [error, setError] = useState(false)
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    if (!active) return
    const controller = new AbortController()
    let timer: number
    async function load() {
      try {
        const res = await fetch('/api/machines', { signal: controller.signal })
        if (!res.ok) throw new Error()
        const body = await res.json()
        if (!Array.isArray(body.machines)) throw new Error()
        if (!controller.signal.aborted) { setFleet(body); setError(false) }
      } catch {
        if (!controller.signal.aborted) setError(true)
      } finally {
        if (!controller.signal.aborted) timer = window.setTimeout(load, 10000)
      }
    }
    void load()
    return () => { controller.abort(); clearTimeout(timer) }
  }, [active, revision])
  return { fleet, error, reload: () => setRevision(n => n + 1) }
}
