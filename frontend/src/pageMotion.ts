import { gsap } from 'gsap'

// React 19 callback refs run on mount, not on each metrics update.
function entrance(animate: (node: HTMLElement, tl: gsap.core.Timeline) => void) {
  return (node: HTMLElement | null) => {
    if (!node) return
    const motion = gsap.matchMedia()
    motion.add('(prefers-reduced-motion: no-preference)', () => {
      const timeline = gsap.timeline({ defaults: { duration: 0.38, ease: 'power3.out' } })
      animate(node, timeline)
    })
    return () => { motion.revert() }
  }
}

export const animateHeading = entrance((node, tl) => {
  tl.from(node, { opacity: 0, x: -10, clearProps: 'opacity,transform' })
})

export const animateBrand = entrance((node, tl) => {
  tl.from(node, { opacity: 0, scale: 0.65, rotation: -18, duration: 0.6, ease: 'back.out(1.8)' })
})

export const animateAccess = entrance((node, tl) => {
  const fields = node.querySelectorAll('.ant-form-item, .access-submit, .access-github')
  tl.from(fields, { opacity: 0, y: 12, stagger: 0.045, clearProps: 'opacity,transform' })
})

const panels: Record<string, string> = {
  overview: '.ov-panel',
  analytics: '.traffic-toolbar',
  report: '.ant-card',
  resources: '.machine-heading, .machine-tools, .machine-row',
  projects: '.ant-card-head, .nv-responsive-record, .ant-table-row',
  history: '.ant-card-head, .nv-responsive-record, .ant-table-row',
  trash: '.ant-card-head, .ant-table-row, .ant-empty',
  settings: '.ant-tabs-nav, .ant-tabs-content-holder',
}

export const animatePage = entrance((root, tl) => {
  const page = root.dataset.page || ''
  const selector = panels[page] || ':scope > *'
  const items = Array.from(root.querySelectorAll<HTMLElement>(selector))
    .filter(el => el.offsetWidth > 0).slice(0, 10)
  if (items.length === 0 || page === 'terminal') {
    tl.from(root, { opacity: 0, duration: 0.26, clearProps: 'opacity' })
    return
  }
  const rows = page === 'history' || page === 'resources'
  tl.from(items, {
    opacity: 0, y: rows ? 0 : 16, x: rows ? -14 : 0,
    stagger: { each: 0.045, from: 'start' },
    clearProps: 'opacity,transform',
  })
  const icons = root.querySelectorAll('.ov-tile i, .traffic-mark')
  if (icons.length) {
    tl.from(icons, {
      scale: 0.5, rotation: -14, ease: 'back.out(2)', stagger: 0.05, clearProps: 'transform',
    }, 0.1)
  }
})
