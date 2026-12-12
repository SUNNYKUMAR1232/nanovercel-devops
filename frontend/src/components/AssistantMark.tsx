import { gsap } from 'gsap'
import './assistantMark.css'

function animateMark(node: HTMLSpanElement | null) {
  if (!node) return
  const motion = gsap.matchMedia()
  motion.add('(prefers-reduced-motion: no-preference)', () => {
    const button = node.closest('button')
    gsap.from(node.firstElementChild, { scale: .7, rotation: -14, duration: .48, ease: 'back.out(1.8)' })
    gsap.from(node.querySelector('svg'), { scale: 0, transformOrigin: '20% 80%', delay: .18, duration: .44, ease: 'back.out(2)' })
    const glint = gsap.timeline({ delay: .55, repeat: button ? -1 : 0, repeatDelay: 6 })
      .fromTo(node.querySelector('i'), { xPercent: -140 }, { xPercent: 320, duration: .75, ease: 'power2.inOut' })
      .to(node.querySelectorAll('circle'), { y: -2.2, stagger: { each: .09, repeat: 1, yoyo: true }, duration: .18 }, .14)
    if (!button) return
    const lift = gsap.to(node, { paused: true, rotation: -6, y: -4, scale: 1.06, duration: .24, ease: 'power2.out' })
    const show = () => { lift.play(); glint.restart() }
    const hide = () => { lift.reverse() }
    button.addEventListener('pointerenter', show)
    button.addEventListener('pointerleave', hide)
    button.addEventListener('focus', show)
    button.addEventListener('blur', hide)
    return () => {
      button.removeEventListener('pointerenter', show)
      button.removeEventListener('pointerleave', hide)
      button.removeEventListener('focus', show)
      button.removeEventListener('blur', hide)
    }
  })
  return () => { motion.revert() }
}

export function AssistantMark() {
  return <span className="nv-assistant-mark" ref={animateMark} aria-hidden="true">
    <span><img src="/favicon.svg" alt="" /><i /></span>
    <svg viewBox="0 0 30 27" fill="#14204b">
      <path fill="#81f4ed" stroke="var(--mark-edge)" strokeWidth="2" strokeLinejoin="round"
        d="M10 1h10a9 9 0 0 1 9 9v2a9 9 0 0 1-9 9h-6L6 26l.8-5.6A9 9 0 0 1 1 12v-2a9 9 0 0 1 9-9Z" />
      {[9, 15, 21].map(x => <circle key={x} cx={x} cy="11" r="1.8" />)}
    </svg>
  </span>
}
