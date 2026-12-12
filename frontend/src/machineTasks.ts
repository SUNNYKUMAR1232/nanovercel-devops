// Only fixed, reviewed commands go to the existing authorized terminal endpoint.
// Prompt text, repository fields and model output never become shell code.
const elevate = `set -eu
[ "$(uname -s)" = Linux ] || { echo "Linux required"; exit 1; }
as_root() { if [ "$(id -u)" = 0 ]; then "$@"; else sudo -n "$@"; fi; }`

const setupDocker = `if ! command -v docker >/dev/null; then
  command -v apt-get >/dev/null || { echo "Install Docker first or use Debian/Ubuntu"; exit 1; }
  as_root apt-get update
  as_root env DEBIAN_FRONTEND=noninteractive apt-get install -y docker.io
fi
as_root systemctl enable --now docker
as_root docker version`
const docker = `${elevate}
${setupDocker}`

export const recipes = {
  docker: { label: 'Set up Docker', detail: 'Install docker.io if missing and enable the Docker service at boot.', command: docker },
  jenkins: {
    label: 'Set up Jenkins',
    detail: 'Set up Docker and launch Jenkins LTS on 127.0.0.1:8080 with a persistent volume. Complete the setup wizard separately.',
    command: `${docker}
as_root docker run -d --name nv-jenkins --restart unless-stopped -p 127.0.0.1:8080:8080 -v nv-jenkins-home:/var/jenkins_home jenkins/jenkins:lts-jdk21
sleep 3
[ "$(as_root docker inspect -f '{{.State.Running}}' nv-jenkins)" = true ]`,
  },
  cloudflare: {
    label: 'Configure Cloudflare Tunnel',
    detail: 'Run a remotely managed tunnel in Docker with host networking. First place the tunnel token in a root-only file at /etc/cloudflared/tunnel.token. Configure public routes in Cloudflare. Never paste tokens into chat.',
    command: `${elevate}
as_root test -s /etc/cloudflared/tunnel.token || { echo "Missing tunnel token file"; exit 1; }
${setupDocker}
as_root docker run -d --name nv-cloudflared --restart unless-stopped --network host --user 0:0 --cap-drop ALL --read-only --mount type=bind,src=/etc/cloudflared/tunnel.token,dst=/run/tunnel.token,readonly cloudflare/cloudflared:latest tunnel --no-autoupdate run --token-file /run/tunnel.token
sleep 4
[ "$(as_root docker inspect -f '{{.State.Running}}' nv-cloudflared)" = true ]`,
  },
  cache: {
    label: 'Clean package cache',
    detail: 'Clear downloaded APT packages on Debian/Ubuntu. Project files and Docker volumes are untouched.',
    command: `${elevate}
as_root apt-get clean
df -h /`,
  },
  health: {
    label: 'Check machine health', detail: 'Read uptime, memory, disk usage and failed systemd services.',
    command: 'set -e; uptime; free -h; df -h /; systemctl --failed --no-pager --no-legend',
  },
  containers: {
    label: 'List Docker containers', detail: 'Show container names, images and status.',
    command: `${elevate}
as_root docker ps -a --format 'table {{.Names}}\\t{{.Image}}\\t{{.Status}}\\t{{.Ports}}'`,
  },
  buildCache: {
    label: 'Clean Docker build cache', detail: 'Remove dangling build cache older than seven days. Future builds may take longer.',
    command: `${elevate}
as_root docker builder prune --force --filter until=168h`,
  },
}

export type Task = keyof typeof recipes | 'deploy'
export const repoPattern = /^https:\/\/github\.com\/[\w-]+\/[\w.-]+\/?$/i
export const repoKey = (url: string) => url.toLowerCase().replace(/\/$/, '').replace(/\.git$/, '')
export const taskLabel = (task: Task) => task === 'deploy' ? 'Deploy GitHub project' : recipes[task].label

export function parseTasks(text: string) {
  const repo = text.match(/https:\/\/github\.com\/[\w-]+\/[\w.-]+/i)?.[0].replace(/\.$/, '') || ''
  const words = text.replace(repo, '').toLowerCase()
  const tasks: Task[] = []
  if (/\b(do not|don't|never|avoid)\b/.test(words) || /^(why|explain|what is|how do i)\b/.test(words)) return { repo, tasks }
  const install = /\b(install|set ?up|configure?|configer|enable|start)\b/.test(words)
  const clean = /\b(clean|clear|prune|purge)\b/.test(words)
  if (install && /\b[jg]enkins\b/.test(words)) tasks.push('jenkins')
  if (install && /cloud\s?flare|claudflre|cloudflared/.test(words)) tasks.push('cloudflare')
  if (!tasks.length && install && /\bdocker\b/.test(words)) tasks.push('docker')
  if (clean && /cache/.test(words)) tasks.push(/docker (build )?cache/.test(words) ? 'buildCache' : 'cache')
  if (/\b(list|show|check)\b.*containers/.test(words)) tasks.push('containers')
  if (/\b(health|uptime|disk usage|memory usage|ram usage)\b/.test(words)) tasks.push('health')
  if (repo || /\b(redeploy|deploy|deployed)\b/.test(words)) tasks.push('deploy')
  return { repo, tasks }
}

export function matchMachine(text: string, choices: { name: string; value: string }[]) {
  const answer = text.trim().toLowerCase()
  const matches = choices.filter(m => [m.name, m.value].some(s => s.toLowerCase() === answer))
  return matches.length === 1 ? matches[0].value : undefined
}

export async function runRecipe(task: keyof typeof recipes, machineId: string, progress: (output: string) => void, signal?: AbortSignal) {
  const res = await fetch('/api/terminal/exec', {
    signal,
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ machineId, command: recipes[task].command }),
  })
  if (!res.ok || !res.body) throw Error((await res.json().catch(() => null))?.error || 'Terminal unavailable')
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader()
  let pending = ''
  let output = ''
  let exit: number | undefined
  while (true) {
    const { done, value } = await reader.read()
    const lines = (pending + (value || '')).split('\n')
    pending = done ? '' : lines.pop() || ''
    for (const line of lines) {
      if (!line.trim()) continue
      const chunk = JSON.parse(line)
      if (chunk.type === 'exit') exit = chunk.code ?? 0
      if (chunk.type === 'out' || chunk.type === 'err') output = (output + chunk.text).slice(-6000)
    }
    progress(output)
    if (done) break
  }
  if (exit === undefined) throw Error('Connection closed. Check the machine before retrying.')
  if (exit !== 0) throw Error('Command failed (exit ' + exit + '). Check the output below.')
}
