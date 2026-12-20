import { ProgressBar, Spinner } from '@fluentui/react-components'
import { CheckmarkCircle16Regular, Dismiss16Regular } from '@fluentui/react-icons'
import { Button, IconButton, SettingsAction } from './Button'
import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react'
import { useLanguage } from './LanguageProvider'
import { ProductDialog } from './ProductDialog'

export type UpdateState = 'idle' | 'checking' | 'available' | 'updating' | 'success' | 'latest' | 'checkError' | 'installError'

export function UpdateProgress({ kind, progress, onCancel }: { kind: 'program' | 'kernel'; progress: number; onCancel?: () => void }) {
  const { t } = useLanguage()
  return <div className="progress-action"><div><span role="status">{progress === 100 ? t('Installing…') : `${progress}%`}</span>
    <ProgressBar aria-label={t(kind === 'program' ? 'Application download' : 'Kernel download')} className="progress-action-bar"
      value={progress === 100 ? undefined : progress / 100} />
    </div>
    {progress < 100 && onCancel && <IconButton label={t('Cancel download')} icon={<Dismiss16Regular />} onClick={onCancel} />}
  </div>
}

export function useUpdatePrompt(version: string | undefined, blocked: boolean) {
  const [shown, setShown] = useState<string>()
  const open = Boolean(shown && shown === version)
  const retry = useRef(false)
  const prompted = useRef(new Set<string>())
  const show = () => {
    if (version) prompted.current.add(version)
    setShown(version)
  }
  useEffect(() => {
    if (shown && shown !== version) setShown(undefined)
    if (!version && !blocked) retry.current = false
    if (!version || blocked || open || (!retry.current && prompted.current.has(version))) return
    const showWhenClear = () => {
      if (document.hidden || document.querySelector('[role="dialog"]:not([inert])')) return
      if (!retry.current && prompted.current.has(version)) return
      retry.current = false
      prompted.current.add(version)
      setShown(version)
    }
    const observer = new MutationObserver(showWhenClear)
    observer.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['inert', 'aria-modal'] })
    document.addEventListener('visibilitychange', showWhenClear)
    showWhenClear()
    return () => {
      observer.disconnect()
      document.removeEventListener('visibilitychange', showWhenClear)
    }
  }, [version, blocked, open, shown])
  return { open, setOpen: (value: boolean) => setShown(value ? version : undefined), show, allowRetry: () => { retry.current = true } }
}

export function AppUpdateDialog({ open, onOpenChange, version, nextVersion, notes, disabled, onUpdate }: {
  open: boolean
  onOpenChange(open: boolean): void
  version: string
  nextVersion?: string
  notes?: string
  disabled?: boolean
  onUpdate(): void
}) {
  const { t } = useLanguage()
  const [renderer, setRenderer] = useState<typeof import('./changelog')>()
  useEffect(() => {
    if (open && notes?.trim() && !renderer) {
      // An older tab can outlive the chunk on the server. Keep plain text usable.
      void import('./changelog').then(setRenderer).catch(() => undefined)
    }
  }, [open, notes, renderer])
  const changelog = useMemo(() => open && notes?.trim() ? renderer?.renderChangelog(notes) : '', [open, notes, renderer])
  return <ProductDialog open={open} onOpenChange={onOpenChange} title={t('Update Sing Man')} closeLabel={t('Close')}
    footer={<>
      <Button appearance="secondary" onClick={() => onOpenChange(false)}>{t('Later')}</Button>
      <Button appearance="primary" disabled={disabled} onClick={onUpdate}>{t('Update now')}</Button>
    </>}>
    <p>{version} → {nextVersion}</p>
    <p>{t('Sing Man will restart after the update.')}</p>
    {notes?.trim() ? <div key={nextVersion} className="update-release-notes" role="region" aria-label={t('Release notes')} tabIndex={0}>
      {changelog ? <div className="markdown-body" dangerouslySetInnerHTML={{ __html: changelog }} onClick={event => {
        const link = (event.target as Element).closest('a')
        if (!link) return
        event.preventDefault()
        const url = renderer?.httpURL(link.getAttribute('href') ?? '')
        if (url) window.open(url.href, '_blank', 'noopener,noreferrer')
      }} /> : notes}
    </div> : <p>{t('Release notes unavailable')}</p>}
  </ProductDialog>
}

type VersionUpdate = {
  kind: 'program' | 'kernel'
  state: UpdateState
  checkError?: string
  progress: number
  awaitingInstaller?: boolean
  onCancel?: () => void
  onCheck: () => void
  onUpdate: () => void
  onRetry: () => void
  remoteVersion: string
  disabled?: boolean
  restartOnSuccess?: boolean
}

export type VersionInfo = { version: string | null; update?: VersionUpdate; unavailableReason?: string }

export function VersionRow({ label, version, update, unavailableReason, actions }: VersionInfo & { label: string; actions?: ReactNode }) {
  const { t } = useLanguage()
  const statusId = useId()
  const state = update?.state
  const program = update?.kind === 'program'
  const missingKernel = update?.kind === 'kernel' && !version
  const available = state === 'available'
  const remoteVersion = available ? update?.remoteVersion : undefined
  const checking = state === 'checking'
  const latest = state === 'latest' && !missingKernel
  const working = checking || (state === 'success' && (update?.restartOnSuccess ?? program))
  const failure = state === 'checkError' || state === 'installError'
  const updated = state === 'success' && !working
  const status = working ? t(checking ? 'Checking…' : 'Restarting…')
    : failure ? t(state === 'checkError' ? update?.checkError ?? 'Update check failed' : missingKernel ? 'Download failed' : 'Update failed')
      : available ? t('Update available')
        : state === 'success' ? t('Updated')
          : latest ? t('Latest') : ''
  const actionLabel = working || latest || updated ? status : failure ? t(state === 'checkError' ? 'Retry check' : missingKernel ? 'Retry download' : 'Retry update')
    : remoteVersion ? t(missingKernel ? 'Download {version}' : program ? 'View update {version}' : 'Update to {version}').replace('{version}', () => remoteVersion)
      : missingKernel ? t('Download') : available ? t(program ? 'View update' : 'Update') : t('Check for updates')
  const action = state === 'installError' ? update?.onRetry
    : state !== 'checkError' && (available || missingKernel) ? update?.onUpdate : update?.onCheck
  const checkAgain = latest || updated ? t('Check again') : undefined
  return <div className="setting-row version-row">
    <div className="version-details" id={statusId}>
      <div className="version-summary"><span className="setting-label">{label}</span><span>{version ?? '—'}</span></div>
      <span className="version-announcement" role={failure ? undefined : 'status'}>
        {remoteVersion ? t('{name} {version} is available').replace('{name}', program ? 'Sing Man' : 'sing-box').replace('{version}', () => remoteVersion) : status}
      </span>
      {unavailableReason && !update && <span>{unavailableReason}</span>}
      {checkAgain && <span id={`${statusId}-check`} hidden>{checkAgain}</span>}
    </div>
    {(update || actions) && <div className="version-action">
      {actions}
      {update && (update.awaitingInstaller ? <span role="status">{t('Waiting for installer')}</span> : state === 'updating' ? <UpdateProgress kind={update.kind} progress={update.progress} onCancel={update.onCancel} />
        : <SettingsAction
          aria-describedby={remoteVersion ? undefined : checkAgain ? `${statusId} ${statusId}-check` : statusId} title={checkAgain}
          disabled={update.disabled && !working} disabledFocusable={working} aria-busy={working || undefined}
          icon={working ? <Spinner size="tiny" aria-hidden="true" /> : latest ? <CheckmarkCircle16Regular aria-hidden="true" /> : undefined}
          onClick={action}>{actionLabel}</SettingsAction>)}
    </div>}
  </div>
}
