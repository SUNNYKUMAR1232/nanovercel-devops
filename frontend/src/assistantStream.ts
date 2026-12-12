import { recipes, taskLabel, type Task } from './machineTasks'

export const openRouterModel = 'google/gemma-4-31b-it:free'

export function scrubLog(text: string) {
  return text.replace(/-----BEGIN [^-]*PRIVATE KEY-----[\s\S]*?-----END [^-]*PRIVATE KEY-----/gi, '[private key removed]')
    .replace(/(https?:\/\/)[^/\s@]+@/gi, '$1[redacted]@')
    .replace(/((?:[\w-]*(?:token|password|secret|api[_-]?key)|authorization|cookie)["']?\s*[:=]\s*).*/gi, '$1[redacted]')
    .replace(/\b(?:sk-[\w-]{12,}|gh[pousr]_[\w-]+|github_pat_[\w-]+|Bearer\s+\S+)/gi, '[redacted]')
}

export function diagnose(text: string) {
  if (/ENOSPC|no space left|disk full/i.test(text)) return { task: 'health', text: 'The machine may be out of disk space or inodes. Check disk usage first. Clear only the relevant cache, then retry the failed build.' }
  if (/docker: (command )?not found|cannot connect to the docker daemon|docker\.service.*failed/i.test(text)) return { task: 'docker', text: 'Docker may be missing or stopped. Review Docker setup on the affected machine, then verify the daemon and retry.' }
  if (/EADDRINUSE|address already in use|port is already allocated/i.test(text)) return { task: 'containers', text: 'Another service is using the requested port. Check containers and their port mappings before changing the project port.' }
  if (/error|exception|failed|traceback|ECONNREFUSED|EACCES|bad gateway|out of memory|permission denied|exit code [1-9]/i.test(text)) return { task: 'health', text: 'Start with the affected machine’s health and failed services. Connect an AI provider for a more specific diagnosis of this error.' }
}

export async function readAssistantStream(response: Response, update: (s: string) => void) {
  if (!response.body) throw Error('Missing AI response')
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
  let pending = ''
  let text = ''
  while (true) {
    const { value, done } = await reader.read()
    if (done) throw Error('Response interrupted. Please retry.')
    const lines = (pending + value).split('\n')
    pending = lines.pop() || ''
    for (const line of lines) {
      if (!line.trim()) continue
      const event = JSON.parse(line)
      if (event.error) throw Error(event.error)
      if (event.delta) {
        text += event.delta
        const tail = text.slice(text.lastIndexOf('\n') + 1)
        update(('NV_TASK:'.startsWith(tail) || tail.startsWith('NV_TASK:'))
          ? text.slice(0, text.length - tail.length) : text)
      }
      if (event.done) {
        const task = text.match(/(?:^|\n)NV_TASK:\s*(\w+)\s*$/)?.[1]
        const actions = task && (task === 'deploy' || Object.hasOwn(recipes, task))
          ? [{ action: task, label: taskLabel(task as Task) }] : []
        return { answer: text.replace(/(?:^|\n)NV_TASK:.*\s*$/, '').trim(), actions, reasoningTokens: event.reasoningTokens }
      }
    }
  }
}
