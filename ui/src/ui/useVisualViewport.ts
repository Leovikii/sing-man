import { useLayoutEffect, useRef } from 'react'

export function useVisualViewport(visible: boolean) {
  const surface = useRef<HTMLDivElement>(null)

  useLayoutEffect(() => {
    const viewport = window.visualViewport
    if (!visible || !viewport) return

    const update = () => {
      surface.current?.style.setProperty('--visual-viewport-height', `${viewport.height}px`)
      surface.current?.style.setProperty('--visual-viewport-top', `${viewport.offsetTop}px`)
    }
    update()
    viewport.addEventListener('resize', update)
    viewport.addEventListener('scroll', update)
    return () => {
      viewport.removeEventListener('resize', update)
      viewport.removeEventListener('scroll', update)
    }
  }, [visible])

  return surface
}
