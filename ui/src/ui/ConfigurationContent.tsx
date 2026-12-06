import { Button } from './Button'
import { FolderOpen16Regular } from '@fluentui/react-icons'
import { useEffect, useRef, useState } from 'react'
import { HostError, type FrontendHost } from './host'
import { useLanguage } from './LanguageProvider'
import type { UiMessage, UiText } from './text'
import type { ConfigurationPreview } from './types'

type RemoteConfiguration = { state: 'loading' } | { state: 'ready'; file: ConfigurationPreview | null } | { state: 'error'; key?: UiMessage }

export function ConfigurationContent({ loadConfiguration, text, open, profileName, updated }: {
  loadConfiguration: (signal: AbortSignal) => ReturnType<FrontendHost['readConfiguration']>
  text: UiText
  open: boolean
  profileName?: string
  updated?: string
}) {
  const { t } = useLanguage()
  const input = useRef<HTMLInputElement>(null)
  const openFile = useRef<HTMLButtonElement>(null)
  const code = useRef<HTMLPreElement>(null)
  const [local, setLocal] = useState<ConfigurationPreview>()
  const [reading, setReading] = useState(false)
  const [readFailed, setReadFailed] = useState(false)
  const [remote, setRemote] = useState<RemoteConfiguration>({ state: 'loading' })
  const [attempt, setAttempt] = useState(0)
  const visible = local ?? (remote.state === 'ready' ? remote.file : null)

  useEffect(() => {
    if (!open) return
    const request = new AbortController()
    setRemote({ state: 'loading' })
    void loadConfiguration(request.signal).then(file => {
      if (!request.signal.aborted) setRemote({ state: 'ready', file })
    }).catch((error: unknown) => {
      if (!request.signal.aborted) setRemote({ state: 'error', key: error instanceof HostError ? error.key : undefined })
    })
    return () => request.abort()
  }, [open, loadConfiguration, attempt])

  useEffect(() => {
    if (open && local) code.current?.focus({ preventScroll: true })
  }, [local, open])

  const readFile = async (file: File) => {
    setReading(true)
    setReadFailed(false)
    try {
      if (file.size > 4 * 1024 * 1024) throw new Error()
      setLocal({ filename: file.name, content: await file.text() })
    } catch {
      setReadFailed(true)
    } finally {
      setReading(false)
    }
  }

  const visibleName = local?.filename ?? profileName ?? visible?.filename
  return <>
    <div className="config-caption">
      {visible && <div className="config-file">
        {(!profileName || local) && <bdi>{visibleName}</bdi>}
        {local && <span className="secondary-text">{t('Local file')}</span>}
        {!local && visible.sample && <span className="secondary-text">{text.sampleConfig}</span>}
        {!local && profileName && <span className="secondary-text">{t('Subscription file')}</span>}
        {!local && updated && <span className="secondary-text">{t('Last updated')} {updated}</span>}
      </div>}
      <Button ref={openFile} appearance="secondary" size="small" icon={<FolderOpen16Regular />} disabledFocusable={reading}
        onClick={() => { if (!reading) input.current?.click() }}>{text.openConfigFile}</Button>
    </div>
    <input ref={input} hidden type="file" accept=".json,application/json" aria-label={text.openConfigFile} onChange={event => {
      const file = event.currentTarget.files?.[0]
      event.currentTarget.value = ''
      if (file) void readFile(file)
    }} />
    {readFailed && <p className="config-read-error" role="alert">{text.configReadError}</p>}
    {visible ? <pre className="dialog-log config-code" ref={code} tabIndex={0} dir="ltr" aria-label={visibleName}><code>{visible.content}</code></pre>
      : remote.state === 'error' ? <div className="config-state">
        <p role="alert">{remote.key ? text.messages[remote.key] : text.configReadError}</p>
        <Button appearance="secondary" onClick={() => {
          openFile.current?.focus({ preventScroll: true })
          setAttempt(current => current + 1)
        }}>{text.retry}</Button>
      </div> : <p className="config-state" role="status">{remote.state === 'loading' ? text.loadingConfig : text.configMissing}</p>}
  </>
}
