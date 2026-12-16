import { Button } from './Button'
import { useLayoutEffect, useRef, type RefObject } from 'react'
import { useLanguage } from './LanguageProvider'

export function ApplicationLogs({ position, text, onCopy, onClear, copied }: {
  position: RefObject<{ top: number; follow: boolean }>
  text: string
  onCopy?: () => void
  onClear?: () => void
  copied?: boolean
}) {
  const { t } = useLanguage()
  const frame = useRef<HTMLPreElement>(null)
  useLayoutEffect(() => {
    const node = frame.current
    if (node) node.scrollTop = position.current.follow ? node.scrollHeight : position.current.top
  }, [position, text])

  return <section className="service-settings-page" aria-label={t('App logs')}>
    <h2>{t('App logs')}</h2>
    {(onCopy || onClear) && <div className="service-settings-actions">
      {onCopy && <Button appearance="secondary" disabled={!text} onClick={onCopy}>{t('Copy')}</Button>}
      {onClear && <Button appearance="subtle" disabled={!text} onClick={onClear}>{t('Clear')}</Button>}
      {onCopy && <span role="status">{copied ? t('Copied!') : ''}</span>}
    </div>}
    <pre ref={frame} tabIndex={0} aria-label={t('App logs')} className="full-log-content"
      onScroll={event => {
        const { scrollTop, scrollHeight, clientHeight } = event.currentTarget
        position.current = { top: scrollTop, follow: scrollHeight - scrollTop - clientHeight <= 1 }
      }}>{text || t('No logs available.')}</pre>
  </section>
}
