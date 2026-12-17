// One visual thumb follows the active native scroller, including Fluent portals.
const areas = '.service-settings-content,.service-sheet-content,.service-dashboard-state,.product-dialog-content,.full-log-content,.update-release-notes,.ui-select-options,.loopback-apps,.app-toast-body,.configuration-dialog textarea'

export function installScrollbar() {
  if (!CSS.supports('scrollbar-width', 'none')) return
  const thumb = document.createElement('div')
  thumb.className = 'ui-scroll-thumb'
  thumb.setAttribute('aria-hidden', 'true')
  document.body.append(thumb)
  document.body.classList.add('ui-overlay-scroll')
  let area: HTMLElement | null = null
  let frame = 0, timer = 0
  let hover = false
  let drag: { id: number; y: number; top: number; ratio: number } | undefined

  const thumbSize = (height: number, total: number) => Math.min(height, Math.max(20, height * height / total))
  const hide = () => {
    if (drag && area?.hasPointerCapture(drag.id)) area.releasePointerCapture(drag.id)
    thumb.classList.remove('visible')
    observer.disconnect()
    theme.disconnect()
    area = null
    hover = false
    drag = undefined
  }
  const paint = () => {
    frame = 0
    if (!area) return
    if (!area.isConnected) return hide()
    const height = area.clientHeight
    const range = area.scrollHeight - height
    if (!height || range <= 0) return hide()
    const rect = area.getBoundingClientRect()
    const size = thumbSize(height, area.scrollHeight)
    const y = rect.top + area.clientTop + (height - size) * area.scrollTop / range
    thumb.style.transform = `translate3d(${rect.right - 8}px,${y}px,0)`
    thumb.style.height = size + 'px'
    thumb.classList.toggle('wide', hover || !!drag)
    thumb.classList.add('visible')
  }
  const update = () => { if (!frame) frame = requestAnimationFrame(paint) }
  const observer = new ResizeObserver(() => area?.isConnected ? update() : hide())
  const color = () => {
    if (area) thumb.style.backgroundColor = getComputedStyle(area).getPropertyValue('--colorNeutralForeground3')
  }
  const theme = new MutationObserver(color)
  const show = (next: HTMLElement, wide: boolean) => {
    if (next !== area) {
      observer.disconnect()
      area = next
      observer.observe(next)
      color()
      theme.disconnect()
      const provider = document.querySelector('.app-provider')
      if (provider) theme.observe(provider, { attributeFilter: ['data-theme', 'data-color-scheme'] })
    }
    hover = wide
    clearTimeout(timer)
    if (!hover && !drag) timer = window.setTimeout(hide, 1000)
    update()
  }
  const scroll = (event: Event) => {
    const target = event.target
    if (target instanceof HTMLElement && target.matches(areas) && (!drag || target === area)) {
      show(target, target === area && hover)
    } else if (area) update()
  }
  const pointer = (event: PointerEvent) => {
    if (drag && area) {
      if (event.pointerId === drag.id) area.scrollTop = drag.top + (event.clientY - drag.y) * drag.ratio
      return
    }
    if (event.pointerType === 'touch' || !(event.target instanceof Element)) return
    let next = event.target.closest<HTMLElement>(areas)
    while (next && next.scrollHeight <= next.clientHeight) next = next.parentElement?.closest<HTMLElement>(areas) ?? null
    if (next) {
      const rect = next.getBoundingClientRect()
      if (event.clientX >= rect.right - 12 && event.clientX <= rect.right) {
        if (area !== next || !hover) show(next, true)
        if (event.type === 'pointerdown' && event.button === 0) {
          const height = next.clientHeight
          const size = thumbSize(height, next.scrollHeight)
          if (size >= height) return
          try { next.setPointerCapture(event.pointerId) } catch { return hide() }
          const ratio = (next.scrollHeight - height) / (height - size)
          const y = event.clientY - rect.top - next.clientTop
          const offset = y - next.scrollTop / ratio
          if (offset < 0 || offset > size) next.scrollTop = (y - size / 2) * ratio
          drag = { id: event.pointerId, y: event.clientY, top: next.scrollTop, ratio }
          event.preventDefault()
          event.stopPropagation()
        }
        return
      }
    }
    if (area && hover) show(area, false)
  }
  const release = (event: PointerEvent) => {
    if (drag?.id !== event.pointerId) return
    if (event.type === 'pointercancel' || !area?.isConnected) return hide()
    drag = undefined
    if (area) {
      const rect = area.getBoundingClientRect()
      show(area, event.clientX >= rect.right - 12 && event.clientX <= rect.right &&
        event.clientY >= rect.top && event.clientY <= rect.bottom)
    }
  }
  const leave = () => { if (area && !drag) show(area, false) }
  const events = new AbortController()
  const options = { capture: true, signal: events.signal }
  document.addEventListener('scroll', scroll, options)
  document.addEventListener('pointermove', pointer, { ...options, passive: true })
  document.addEventListener('pointerdown', pointer, options)
  document.addEventListener('lostpointercapture', release, options)
  document.addEventListener('pointerup', release, options)
  document.addEventListener('pointercancel', release, options)
  document.addEventListener('keydown', event => { if (event.key === 'Escape') hide() }, options)
  window.addEventListener('blur', hide, { signal: events.signal })
  document.documentElement.addEventListener('pointerleave', leave, { signal: events.signal })
  return () => {
    events.abort()
    hide()
    clearTimeout(timer)
    cancelAnimationFrame(frame)
    thumb.remove()
    document.body.classList.remove('ui-overlay-scroll')
  }
}
