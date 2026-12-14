import { useState, type ReactNode } from 'react'
import { Button, Empty, Input, Pagination } from 'antd'
import { CheckCircleFilled, ClockCircleOutlined, CloseCircleFilled, EllipsisOutlined, FileTextOutlined,
  HistoryOutlined, MinusCircleOutlined, SearchOutlined, ThunderboltFilled } from '@ant-design/icons'
import type { DeploymentRecord } from '../../types'
import { resultLabel, runDuration, runHistory, successfulRun } from '../../runHistory'
import { PageLoader } from '../shared/PageLoader'
import './deploymentHistory.css'

type Run = DeploymentRecord
type Props = {
  runs: Run[]
  loading: boolean
  projectName: (run: Run) => string
  machine: (run: Run) => string
  steps: (run: Run) => { stage: string; title: string; description: string }[]
  openLog: (run: Run) => void
  openActions: (id: string) => void
}

const pageSize = 10
const trigger = (run: Run) => (run.trigger || 'manual').replaceAll('-', ' ')
function started(run: Run): ReactNode {
  const date = new Date(run.startedAt)
  if (!Number.isFinite(date.getTime())) return '—'
  return <time dateTime={date.toISOString()} title={date.toLocaleString()}>
    {date.toLocaleDateString(undefined, { month: 'short', day: 'numeric', ...(date.getFullYear() !== new Date().getFullYear() && {year:'numeric'}) })}
    {' · '}{date.toLocaleTimeString(undefined, {hour:'2-digit', minute:'2-digit'})}
  </time>
}

export function DeploymentHistory({runs, loading, projectName, machine, steps, openLog, openActions}: Props) {
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('All')
  const [page, setPage] = useState(1)
  const {active, history, counts} = runHistory(runs, query, filter, projectName, machine)
  const current = Math.min(page, Math.max(1, Math.ceil(history.length / pageSize)))
  const queued = active.filter(run => run.status === 'queued').length
  const filtered = !!query || filter !== 'All'
  const actions = (run: Run, live = false) => <div className="run-actions">
    <Button type={live ? 'primary' : 'default'} icon={<FileTextOutlined />} onClick={() => openLog(run)}
      aria-label={`View logs for ${projectName(run)} ${run.id}`}>{live ? 'View logs' : 'Logs'}</Button>
    <Button type="text" icon={<EllipsisOutlined />} aria-label={`Actions for ${projectName(run)} ${run.id}`}
      onClick={() => openActions(run.id)} />
  </div>
  const identity = (run: Run) => <div className="run-project">
    <strong title={projectName(run)}>{projectName(run)}</strong>
    <span title={machine(run)}>{machine(run)}</span>
  </div>
  return <div className="nv-runs">
    {!!active.length && <section className="run-panel run-live" aria-label="Deployment activity">
      <header><h2><ThunderboltFilled /> Deployment activity</h2>
        <span aria-live="polite">{active.length - queued} running · {queued} queued</span>
      </header>
      <div className="run-feed">{active.map(run => {
        const stages = steps(run)
        const index = stages.findIndex(step => step.stage === run.stage)
        const waiting = run.status === 'queued' && index <= 0
        const currentStage = waiting ? 'Waiting for machine' : stages[index]?.description || run.stage || 'Running'
        return <article className="run-active" key={run.id}>
          {identity(run)}
          <div className="run-stages">
            <div><strong>{currentStage}</strong><span>{waiting ? 'Queued' : index < 0 ? 'Running' : `Step ${index + 1} of ${stages.length}`}</span></div>
            <div aria-hidden="true">{stages.map((step, i) => <i key={step.stage} title={step.title}
              data-state={waiting || i > index ? 'pending' : i === index ? 'current' : 'past'} />)}</div>
          </div>
          <div className="run-origin"><strong>{trigger(run)}</strong>{started(run)}</div>
          {actions(run, true)}
        </article>
      })}</div>
    </section>}
    <section className="run-panel" aria-label="Deployment history">
      <header><h2><HistoryOutlined /> Deployment history</h2>
        <Input prefix={<SearchOutlined />} allowClear aria-label="Search deployment history" placeholder="Search project, commit or trigger"
          value={query} onChange={event => { setQuery(event.target.value); setPage(1) }} />
      </header>
      <div className="run-filters" role="group" aria-label="Filter history by result">
        {Object.entries(counts).map(([name, count]) => <button key={name} aria-pressed={filter === name}
          onClick={() => { setFilter(name); setPage(1) }}>{name} <span>{count}</span></button>)}
      </div>
      {loading && !runs.length ? <PageLoader size="panel" label="Loading history" /> : !history.length ?
        <Empty description={filtered ? 'No matching deployments' : 'No finished deployments yet'}>
          {filtered && <Button onClick={() => {setFilter('All'); setQuery(''); setPage(1)}}>Clear filters</Button>}
        </Empty> : <>
        <div className="run-grid run-head" aria-hidden="true">
          <span>Project / Machine</span><span>Result</span><span>Change</span><span>Started</span><span>Duration</span><span>Actions</span>
        </div>
        {history.slice((current - 1) * pageSize, current * pageSize).map(run =>
          <article key={run.id} className="run-grid run-row">
            {identity(run)}
            <span className="run-result" data-result={run.status}>
              {successfulRun(run.status) ? <CheckCircleFilled /> : run.status === 'failed' ? <CloseCircleFilled /> : <MinusCircleOutlined />}
              {resultLabel(run.status)}
            </span>
            <div className="run-change">
              <strong title={run.summary || trigger(run)}>{run.summary || trigger(run)}</strong>
              <span>{run.commit && <code>{run.commit.slice(0, 8)}</code>} {run.summary && trigger(run)}</span>
            </div>
            <span className="run-start">{started(run)}</span>
            <span className="run-duration" aria-label="Duration"><ClockCircleOutlined /> {runDuration(run)}</span>
            {actions(run)}
          </article>)}
        <Pagination size="small" hideOnSinglePage showSizeChanger={false} current={current} total={history.length}
          pageSize={pageSize} onChange={setPage} />
      </>}
    </section>
  </div>
}
