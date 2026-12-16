import { Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle } from '@fluentui/react-components'
import { IconButton, showOverflowTitle } from './Button'
import { Dismiss16Regular } from '@fluentui/react-icons'
import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useVisualViewport } from './useVisualViewport'

import { useLanguage } from './LanguageProvider'

interface ProductDialogProps {
  open: boolean
  dirty?: boolean
  exitBlocked?: boolean
  title: string
  onOpenChange: (open: boolean) => void
  children: ReactNode
  footer?: ReactNode
  width?: 'md' | 'lg'
  className?: string
  busy?: boolean
  closeLabel?: string
  lang?: string
  returnFocusTo?: HTMLElement | null
}

export function ProductDialog({ open, title, dirty, exitBlocked, onOpenChange, children, footer, width = 'md', className = '', busy = false, closeLabel, lang, returnFocusTo }: ProductDialogProps) {
  const { t } = useLanguage()
  const [warn, setWarn] = useState(false)
  useLayoutEffect(() => { if (!open || !dirty) setWarn(false) }, [open, dirty])
  const restoreFocusRef = useRef<HTMLElement | null>(null)
  const wasOpenRef = useRef(false)
  const surfaceRef = useVisualViewport(open)

  useLayoutEffect(() => {
    if (open) {
      if (!wasOpenRef.current) {
        const activeElement = document.activeElement
        restoreFocusRef.current = returnFocusTo ?? (activeElement instanceof HTMLElement && activeElement !== document.body ? activeElement : null)
      }
      wasOpenRef.current = true
      return
    }

    wasOpenRef.current = false
  }, [open, returnFocusTo])

  return (
    <Dialog surfaceMotion={{
      duration: 250, exitDuration: 167, outScale: .95,
      easing: 'cubic-bezier(0,0,0,1)', exitEasing: 'cubic-bezier(1,0,1,1)',
      onMotionFinish: (_, data) => {
        const surface = surfaceRef.current
        if (data.direction === 'enter' && open && surface) {
          const initial = surface.querySelector<HTMLElement>('[data-initial-focus]')
          if (initial && (document.activeElement === surface || document.activeElement === surface.querySelector('.product-dialog-title-action button'))) initial.focus({ preventScroll: true })
          else if (!surface.contains(document.activeElement)) surface.focus({ preventScroll: true })
        }
        if (data.direction === 'exit' && !open) {
          const target = restoreFocusRef.current
          restoreFocusRef.current = null
          if (target?.isConnected && !target.closest('[inert]')) target.focus({ preventScroll: true })
        }
      },
    }} open={open} onOpenChange={(_, data) => { if (busy) return; if (!data.open && dirty) setWarn(true); else onOpenChange(data.open) }} modalType="modal">
      <DialogSurface ref={surfaceRef} lang={lang} backdropMotion={{ duration: 83, exitDuration: 83 }} className={`product-dialog product-dialog-${width} ${className}`}>
        <DialogBody className="product-dialog-body">
          <div className="product-dialog-header">
            <DialogTitle
              className="product-dialog-title"
              action={{ className: 'product-dialog-title-action', children: (
                <IconButton onClick={() => onOpenChange(false)} disabled={busy} appearance="subtle" icon={<Dismiss16Regular />} label={closeLabel ?? t('Close')} />
              ) }}
            >
              <span className="product-dialog-title-text" onMouseEnter={showOverflowTitle}>{title}</span>
              {(warn || exitBlocked) && dirty && <span className="dialog-unsaved" role="status">{t('Unsaved changes')}</span>}
            </DialogTitle>
          </div>
          <DialogContent className="product-dialog-content">{children}</DialogContent>
          {footer ? <DialogActions className="product-dialog-footer">{footer}</DialogActions> : null}
        </DialogBody>
      </DialogSurface>
    </Dialog>
  )
}
