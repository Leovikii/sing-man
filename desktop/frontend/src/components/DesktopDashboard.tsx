import { useEffect, useState, type ReactNode } from 'react'
import { Button } from 'sing-ui/button'
import type { DashboardStatus } from 'sing-ui'
import { ServiceDashboard, type ServiceStatus } from 'sing-ui/service-shell'
import { useLanguage } from 'sing-ui/language'
import { UpdateProgress } from 'sing-ui/update-action'
import * as Backend from '../api/backend'
import { useApp } from '../state/AppContext'

function ManagedDashboardTools({ url }: { url: string }) {
  const { t } = useLanguage()
  const [result, setResult] = useState('')
  const copy = async () => {
    try {
      const secret = await Backend.GetManagedDashboardSecret(url)
      await navigator.clipboard.writeText(secret)
      setResult('Copied!')
    } catch {
      setResult('Could not copy the dashboard key')
    }
  }
  return <>
    <span>{t('API address')} <code className="selectable">{new URL(url).origin}</code></span>
    <Button appearance="subtle" size="small" onClick={() => void copy()}>{t('Copy dashboard key')}</Button>
    <span role="status">{result && t(result)}</span>
  </>
}

export default function DesktopDashboard({ active, portOverridePending, status, action, notice, onOpenLogs }: {
  active: boolean
  portOverridePending: boolean
  status: ServiceStatus
  action?: ReactNode
  notice?: ReactNode
  onOpenLogs(): void
}) {
  const app = useApp()
  const profile = app.activeProfile?.id
  const transitioning = status.operation === 'starting' || status.operation === 'stopping' || status.operation === 'restarting'
  const preservePanel = Boolean(app.pendingMode) || portOverridePending
  const [panel, setPanel] = useState<DashboardStatus>({ state: 'loading' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (preservePanel) return
    if (!app.running || transitioning) {
      setPanel({ state: 'loading' })
      return
    }
    let cancelled = false
    let retry: number | undefined
    let failures = 0
    const started = Date.now()
    setPanel(previous => previous.state === 'ready' ? previous : { state: 'loading' })
    const load = async () => {
      const next = await Backend.GetDashboardPanel().catch((): DashboardStatus => ({ state: 'unavailable', canOpenInBrowser: false }))
      if (cancelled) return
      if (next.state === 'unavailable' && next.reason !== 'download') failures++
      else failures = 0
      if (failures !== 1) setPanel(next)
      if (next.state === 'loading' || next.state === 'downloading' || next.state === 'unavailable') {
        retry = window.setTimeout(load, failures === 1 || Date.now() - started < 15000 ? 1500 : 8000)
      }
    }
    void load()
    return () => { cancelled = true; window.clearTimeout(retry) }
  }, [app.running, preservePanel, transitioning, profile, attempt])

  const report = (error: unknown) => app.setErrorAlert(error instanceof Error ? error.message : String(error))
  const ready = panel.state === 'ready' ? panel : null
  const installing = status.operation === 'installingCore'
  return <ServiceDashboard active={active} status={status} panel={panel} preservePanel={preservePanel} notice={notice}
    tools={ready?.managed && <ManagedDashboardTools key={ready.session ?? ready.url} url={ready.url} />}
    description={status.issue === 'coreMissing' && !status.operation && app.updateState === 'installError' ? 'Download failed' : undefined}
    onRetry={() => setAttempt(current => current + 1)} onRetryDownload={() => void app.handleRestartCore()}
    onOpen={() => void Backend.OpenDashboard().catch(report)} onOpenLogs={onOpenLogs}
    action={installing ? <UpdateProgress kind="kernel" progress={app.downloadProgress} /> : action} />
}
