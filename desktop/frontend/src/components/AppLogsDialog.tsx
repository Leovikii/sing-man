import { useEffect, useRef } from 'react'
import { Button } from '@fluentui/react-components'
import { useLanguage } from 'sing-ui/language'
import { useLogs } from '../state/AppContext'
import { ScrollArea, type ScrollAreaRef } from './ScrollArea'

export function AppLogs() {
  const live = useLogs()
  const { t } = useLanguage()
  const scrollRef = useRef<ScrollAreaRef>(null)
  const follow = useRef(true)

  useEffect(() => {
    if (follow.current) scrollRef.current?.scrollToBottom()
  }, [live.appLogContent])

  return (
    <section className="service-settings-page" aria-label={t("App logs")}>
      <h2>{t("App logs")}</h2>
      <div className="service-settings-actions">
        <Button appearance="secondary" disabled={!live.appLogContent} onClick={() => void live.copyAppLog()}>{t("Copy")}</Button>
        <Button appearance="subtle" disabled={!live.appLogContent} onClick={() => void live.clearAppLog()}>{t("Clear")}</Button>
        <span role="status">{live.copyState === 'COPIED!' ? t('Copied!') : ''}</span>
      </div>
      <div className="full-log-frame">
        <ScrollArea ref={scrollRef} height="100%" onScrollPosition={atBottom => { follow.current = atBottom }}>
          <div className="full-log-content">{live.appLogContent || t('No logs available.')}</div>
        </ScrollArea>
      </div>
    </section>
  )
}
