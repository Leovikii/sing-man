import { useEffect, useState, type ReactNode } from 'react'
import { Button, ProgressBar } from '@fluentui/react-components'
import type { DashboardStatus } from 'sing-ui'
import { DashboardPanel, serviceStatusContent, type ServiceStatus } from 'sing-ui/service-shell'
import { useLanguage } from 'sing-ui/language'
import * as Backend from '../api/backend'
import { useApp } from '../state/AppContext'

export function updatedLabel(locale: string, updated?: string) {
  if (!updated) return ''
  const date = updated.trim().replace(/^(\d{4}-\d{2}-\d{2}) /, '$1T')
  const time = /^\d{10}$/.test(date) ? Number(date) * 1000 : /^\d{13}$/.test(date) ? Number(date) : Date.parse(date)
  return Number.isFinite(time) ? new Intl.DateTimeFormat(locale, { dateStyle: 'short' }).format(time) : updated
}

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

export default function DesktopDashboard({ active, portOverridePending, status, action, notice }: {
  active: boolean
  portOverridePending: boolean
  status: ServiceStatus
  action?: ReactNode
  notice?: ReactNode
}) {
  const app = useApp()
  const { t } = useLanguage()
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
    let count = 0
    setPanel(previous => previous.state === 'ready' ? previous : { state: 'loading' })
    const load = async () => {
      const next = await Backend.GetDashboardPanel().catch((): DashboardStatus => ({ state: 'unavailable', canOpenInBrowser: false }))
      if (cancelled) return
      const limit = next.state === 'loading' ? 13 : next.state === 'unavailable' ? 3 : 0
      if (++count < limit) retry = window.setTimeout(load, 1200)
      else setPanel(next.state === 'loading' ? { state: 'unavailable', canOpenInBrowser: true } : next)
    }
    void load()
    return () => { cancelled = true; window.clearTimeout(retry) }
  }, [app.running, preservePanel, transitioning, profile, attempt])

  const report = (error: unknown) => app.setErrorAlert(error instanceof Error ? error.message : String(error))
  const ready = panel.state === 'ready' ? panel : null
  if ((preservePanel && ready) || (status.state === 'running' && !transitioning)) {
    const loading = panel.state === 'loading'
    const canOpen = panel.state === 'browserOnly' || (panel.state === 'unavailable' && panel.canOpenInBrowser)
    return <DashboardPanel active={active} url={ready?.url ?? null} loading={loading} notice={notice}
      tools={ready?.managed && <ManagedDashboardTools key={ready.url} url={ready.url} />}
      message={t(loading ? 'Loading dashboard…' : panel.state === 'disabled' ? 'Dashboard disabled' : panel.state === 'browserOnly' ? 'Dashboard in browser' : 'Dashboard unavailable')}
      description={!loading ? t('sing-box is running.') : undefined}
      action={(panel.state === 'unavailable' || canOpen) && <div className="service-settings-actions">
        {panel.state === 'unavailable' && <Button appearance="primary" onClick={() => setAttempt(current => current + 1)}>{t("Retry dashboard")}</Button>}
        {canOpen && <Button appearance={panel.state === 'browserOnly' ? 'primary' : 'secondary'} onClick={() => void Backend.OpenDashboard().catch(report)}>{t("Open in browser")}</Button>}
      </div>} />
  }
  const { title, description, loading } = serviceStatusContent(status)
  const installing = status.operation === 'installingCore'
  const copy = status.issue === 'coreMissing' && !status.operation && app.updateState === 'installError' ? 'Download failed' : description
  return <DashboardPanel active={active} url={null} loading={Boolean(loading)} message={t(title)} description={copy && t(copy)}
    action={installing ? <div className="progress-action">
      <span>{app.downloadProgress === 100 ? t('Installing…') : `${app.downloadProgress}%`}</span>
      <ProgressBar aria-label={t('Kernel download')} value={app.downloadProgress === 100 ? undefined : app.downloadProgress / 100} />
    </div> : action} />
}
