import { Button, ProgressBar } from '@fluentui/react-components'
import { useEffect, useMemo, useRef, useState, type ComponentProps } from 'react'
import { useLanguage } from './LanguageProvider'
import { ProductDialog } from './ProductDialog'
import { renderChangelog } from './changelog'

export type UpdateState = 'idle' | 'checking' | 'available' | 'updating' | 'success' | 'latest' | 'checkError' | 'installError'

export function UpdateProgress({ kind, progress }: { kind: 'program' | 'kernel'; progress: number }) {
  const { t } = useLanguage()
  return <div className="progress-action"><span role="status">{progress === 100 ? t('Installing…') : `${progress}%`}</span>
    <ProgressBar aria-label={t(kind === 'program' ? 'Application download' : 'Kernel download')} className="progress-action-bar"
      value={progress === 100 ? undefined : progress / 100} />
  </div>
}

export function VersionRow({ version, update, error }: {
  version: string | null
  update?: ComponentProps<typeof UpdateAction>
  error?: string
}) {
  return <div className="version-row"><span>{version ?? '—'}</span>
    {update && <UpdateAction {...update} />}
    {error && <span role="status">{error}</span>}
  </div>
}

export function useUpdatePrompt(version: string | undefined, blocked: boolean) {
  const [open, setOpen] = useState(false)
  const prompted = useRef(new Set<string>())
  const show = () => {
    if (version) prompted.current.add(version)
    setOpen(true)
  }
  useEffect(() => {
    if (!version || blocked || open || prompted.current.has(version)) return
    const showWhenClear = () => {
      if (document.hidden || prompted.current.has(version) || document.querySelector('[role="dialog"]:not([inert])')) return
      prompted.current.add(version)
      setOpen(true)
    }
    const observer = new MutationObserver(showWhenClear)
    observer.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['inert', 'aria-modal'] })
    document.addEventListener('visibilitychange', showWhenClear)
    showWhenClear()
    return () => {
      observer.disconnect()
      document.removeEventListener('visibilitychange', showWhenClear)
    }
  }, [version, blocked, open])
  return { open, setOpen, show }
}

export function AppUpdateDialog({ open, onOpenChange, version, nextVersion, notes, disabled, onUpdate, onOpenLink }: {
  open: boolean
  onOpenChange(open: boolean): void
  version: string
  nextVersion?: string
  notes?: string
  disabled?: boolean
  onUpdate(): void
  onOpenLink?(url: string): void
}) {
  const { t } = useLanguage()
  const changelog = useMemo(() => notes?.trim() ? renderChangelog(notes) : '', [notes])
  return <ProductDialog open={open} onOpenChange={onOpenChange} title={t('Update Sing Man')} closeLabel={t('Close')}
    footer={<div className="update-dialog-actions">
      <Button appearance="primary" disabled={disabled} onClick={onUpdate}>{t('Update now')}</Button>
      <Button appearance="secondary" onClick={() => onOpenChange(false)}>{t('Later')}</Button>
    </div>}>
    <p>{version} → {nextVersion}</p>
    <p>{t('Sing Man will restart after the update.')}</p>
    {changelog ? <div key={nextVersion} className="update-release-notes" tabIndex={0}>
      <div className="markdown-body" dangerouslySetInnerHTML={{ __html: changelog }} onClick={event => {
        const link = (event.target as Element).closest('a')
        if (!link) return
        event.preventDefault()
        if (onOpenLink) onOpenLink(link.href)
        else window.open(link.href, '_blank', 'noopener,noreferrer')
      }} />
    </div> : <p>{t('Release notes unavailable')}</p>}
  </ProductDialog>
}

export function UpdateAction({ kind, state, progress, onCheck, onUpdate, onRetry, coreExists, remoteVersion, running, disabled = false, restartOnSuccess = kind === 'program' }: {
  kind: 'program' | 'kernel'
  state: UpdateState
  progress: number
  onCheck: () => void
  onUpdate: () => void
  onRetry: () => void
  coreExists?: boolean
  remoteVersion: string
  running?: boolean
  disabled?: boolean
  restartOnSuccess?: boolean
}) {
  const { t } = useLanguage()
  const installMissingKernel = kind === 'kernel' && !coreExists
  const status = state === 'checking' ? 'Checking'
    : state === 'success' ? (restartOnSuccess ? 'Restarting' : 'Updated')
      : state === 'latest' && !installMissingKernel ? 'Latest'
        : state === 'checkError' ? 'Update check failed'
          : state === 'installError' ? 'Update failed'
            : state === 'available' ? 'Update available' : null
  const needsUpdate = state === 'available' || installMissingKernel
  const retry = state === 'checkError' || state === 'installError'
  const label = retry ? 'Retry' : installMissingKernel ? 'Download' : state === 'available' ? kind === 'program' ? 'View update' : 'Update' : 'Check'
  const action = state === 'installError' ? onRetry : needsUpdate ? onUpdate : onCheck
  return <div className="update-control">
    {state === 'updating' ? <UpdateProgress kind={kind} progress={progress} />
      : <Button appearance="secondary" disabled={disabled || state === 'checking' || (state === 'success' && restartOnSuccess)}
      onClick={action}>{t(label)}</Button>}
    {status && <span role="status">{t(status)}{state === 'available' && ` · ${remoteVersion}`}</span>}
    {kind === 'kernel' && running && (state === 'available' || state === 'installError') && <span>{t('Updating restarts sing-box.')}</span>}
  </div>
}
