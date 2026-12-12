(() => {
  const project = document.currentScript?.dataset.project
  if (!project || window.nanoTrack || navigator.globalPrivacyControl) return
  const key = 'nv-visitor-' + project
  let visitor = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')
  try {
    visitor = localStorage.getItem(key) || visitor
    localStorage.setItem(key, visitor)
  } catch { /* Keep an in-memory ID when storage is unavailable. */ }
  function send(event = '', heartbeat = false) {
    fetch('/_deploy/api/analytics/event?project=' + encodeURIComponent(project), {
      method: 'POST', credentials: 'omit', keepalive: true, referrerPolicy: 'no-referrer',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ visitor, path: location.pathname, event, heartbeat, hidden: document.hidden,
        referrer: document.referrer ? new URL(document.referrer).origin : '' }),
    }).catch(() => {})
  }
  window.nanoTrack = name => { if (name) send(name) }
  const pulse = () => { if (!document.hidden) send('', true) }
  setInterval(pulse, 20000)
  document.addEventListener('visibilitychange', pulse)
  let previous
  function view() {
    if (location.pathname === previous) return
    previous = location.pathname
    send()
  }
  for (const method of ['pushState', 'replaceState']) {
    const original = history[method]
    history[method] = function (...args) {
      const result = original.apply(this, args)
      view()
      return result
    }
  }
  addEventListener('popstate', view)
  view()
})()
