import { useEffect, useState } from 'react'
import { Button } from '@fluentui/react-components'
import { DashboardPanel } from 'sing-ui/service-shell'
import { useLanguage } from 'sing-ui/language'
import * as Backend from '../api/backend'
import { useApp } from '../state/AppContext'

export function updatedLabel(locale: string, updated?: string) {
  if (!updated) return ''
  const date = updated.trim().replace(/^(\d{4}-\d{2}-\d{2}) /, '$1T')
  const time = /^\d{10}$/.test(date) ? Number(date) * 1000 : /^\d{13}$/.test(date) ? Number(date) : Date.parse(date)
  return Number.isFinite(time) ? new Intl.DateTimeFormat(locale, { dateStyle: 'short' }).format(time) : updated
}

export default function DesktopDashboard({ active, portOverridePending, onInstallCore, onConfigure }: {
  active: boolean
  portOverridePending: boolean
  onInstallCore(): void
  onConfigure(): void
}) {
  const app = useApp()
  const { t } = useLanguage()
  const profile = app.activeProfile?.id
  const transitioning = app.isProcessing && ['Starting...', 'Stopping...', 'Restarting...'].includes(app.msg)
  const preservePanel = app.isModeSaving || portOverridePending
  const [panel, setPanel] = useState<{ url: string | null; message: string; loading: boolean }>({ url: null, message: '', loading: true })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (preservePanel) return
    if (!app.running || transitioning) {
      setPanel({ url: null, message: '', loading: true })
      return
    }
    let cancelled = false
    let retry: number | undefined
    let count = 0
    setPanel(previous => previous.url ? previous : { url: null, message: 'Loading dashboard…', loading: true })
    const load = () => {
      void Backend.GetDashboardPanel().then(url => {
        if (!cancelled) setPanel({ url, message: 'No local dashboard in this profile', loading: false })
      }).catch((error: unknown) => {
        if (cancelled) return
        if (++count < 3) retry = window.setTimeout(load, 1200)
        else setPanel({ url: null, message: error instanceof Error ? error.message : String(error), loading: false })
      })
    }
    load()
    return () => { cancelled = true; window.clearTimeout(retry) }
  }, [app.running, preservePanel, transitioning, profile, attempt])

  const report = (error: unknown) => app.setErrorAlert(error instanceof Error ? error.message : String(error))
  if (preservePanel && panel.url) return <DashboardPanel active={active} url={panel.url} loading={false} message="" />
  const waiting = !app.initialized || transitioning || app.msg === 'Detecting'
  if (waiting) return <DashboardPanel active={active} url={null} loading={!app.showErrorAlert}
    message={t(app.initialized ? app.msg : app.showErrorAlert ? 'Service status unavailable' : 'Loading Sing Man…')} />
  if (app.running) return <DashboardPanel active={active} url={panel.url} loading={panel.loading} message={t(panel.message)}
    action={!panel.loading && <div className="service-settings-actions">
      <Button appearance="primary" onClick={() => setAttempt(current => current + 1)}>{t("Retry dashboard")}</Button>
      <Button appearance="secondary" onClick={() => void Backend.OpenDashboard().catch(report)}>{t("Open in browser")}</Button>
    </div>} />
  if (app.proxyError) return <DashboardPanel active={active} loading={false} url={null} message="System proxy recovery required"
    action={<Button onClick={() => void Backend.RecoverSystemProxy().then(app.refreshData).catch(report)}>{t("Recover system proxy")}</Button>} />
  if (!app.coreExists) return <DashboardPanel active={active} loading={false} url={null} message="sing-box is not installed"
    action={<Button appearance="primary" onClick={onInstallCore}>{t("Set up sing-box")}</Button>} />
  if (!app.profileReady) return <DashboardPanel active={active} loading={false} url={null} message="Select or add a profile"
    action={<Button appearance="primary" onClick={onConfigure}>{t("Manage profiles")}</Button>} />
  return <DashboardPanel active={active} loading={false} url={null} message="Start sing-box to open the dashboard" />
}
