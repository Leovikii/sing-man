import { useMemo } from 'react'
import { Dashboard } from 'sing-ui/dashboard'
import type { DashboardModel, Operation, Status } from 'sing-ui'
import * as Backend from '../api/backend'
import { useApp, useLogs, useTraffic } from '../state/AppContext'
import { AppLogsDialog } from './AppLogsDialog'
import { ManageProfilesDialog } from './ManageProfilesDialog'

const activities = {
  'Starting...': 'start', 'Stopping...': 'stop', 'Restarting...': 'restart', 'Updating...': 'update',
  'Downloading Config...': 'saveProfile',
} as const

function updatedLabel(updated?: string) {
  if (!updated) return ''
  const date = updated.trim().replace(/^(\d{4}-\d{2}-\d{2}) /, '$1T')
  const time = /^\d{10}$/.test(date) ? Number(date) * 1000 : /^\d{13}$/.test(date) ? Number(date) : Date.parse(date)
  if (!Number.isFinite(time)) return updated
  const minutes = Math.floor((Date.now() - time) / 60000)
  if (minutes < 1) return 'Just now'
  if (minutes < 60) return `${minutes} min${minutes === 1 ? '' : 's'} ago`
  return new Intl.DateTimeFormat('en', { dateStyle: 'short' }).format(time)
}

export default function DesktopDashboard({ onInstallCore }: { onInstallCore: () => void }) {
  const app = useApp()
  const { trafficHistory } = useTraffic()
  const { appLogContent, setShowLogModal } = useLogs()
  const profiles = useMemo(() => app.profiles.map(({ id, name, url }) => ({ id, name, address: url })), [app.profiles])
  const logs = useMemo(() => appLogContent.trimEnd().split(/\r?\n/).slice(-500), [appLogContent])
  const mode = app.tunMode ? (app.sysProxy ? 'mixed' : 'tun') : 'proxy'
  const active = app.activeProfile?.id ?? ''
  let status: Status
  if (!app.initialized) status = app.showErrorAlert ? 'unavailable' : 'loading'
  else if (app.running) status = 'running'
  else if (app.proxyError) status = 'recoveryFailed'
  else if (!app.coreExists) status = 'coreMissing'
  else if (app.permissionPending) status = 'permissionRequired'
  else if (!app.profileReady) status = 'configMissing'
  else if (app.msg === 'Detecting') status = 'loading'
  else if (app.msg === 'Standby') status = 'standby'
  else if (app.msg === 'Net Timeout') status = 'networkTimeout'
  else if (app.msg === 'Error') status = 'error'
  else status = 'stopped'
  const kind = activities[app.msg as keyof typeof activities]
  const pending: DashboardModel['pending'] = app.isModeSaving ? { kind: 'mode' }
    : (app.isProcessing && app.initialized && kind) ? { kind } : null

  const operate = async (operation: Operation) => {
    const { kind } = operation
    switch (kind) {
      case 'start': case 'stop': {
        if ((kind === 'start') !== app.running) {
          const result = await app.handleServiceToggle()
          if (result?.error === 'kernel-missing') onInstallCore()
          if (result?.error === 'config-missing') app.openManageProfiles()
        }
        break
      }
      case 'restart': await app.handleRestartCore(); break
      case 'update': await app.updateActiveProfile(); break
      case 'dashboard': await Backend.OpenDashboard(); break
      case 'retry':
        if (app.initialized) {
          await Backend.RecoverSystemProxy()
          await app.refreshData()
          app.setErrorAlert('')
        } else {
          app.setErrorAlert('')
          app.retryInitialization()
        }
        break
      case 'mode': {
        const result = await app.handleSwitchMode({ tunMode: operation.value !== 'proxy', sysProxy: operation.value !== 'tun' })
        if (result?.error === 'kernel-missing') onInstallCore()
        if (result?.error === 'config-missing') app.openManageProfiles()
        break
      }
    }
  }

  return <>
    <Dashboard host="desktop" appearance="desktop" language="en" dark={app.isDark}
      busy={app.initialized && (app.isProcessing || app.isModeSaving || app.isSavingProfiles)}
      model={{ status, pending, mode, profile: active, source: '', updated: updatedLabel(app.activeProfile?.updated),
        coreVersion: app.localVer, traffic: trafficHistory, logs }}
      profiles={profiles} canRestore={false} canOpenDashboard={app.running} canManageProfiles={app.coreExists}
      onProfile={id => { void app.switchProfile(id) }}
      onOperate={operation => { void operate(operation).catch(error => app.setErrorAlert(error instanceof Error ? error.message : String(error))) }}
      onManageProfiles={app.coreExists ? app.openManageProfiles : onInstallCore}
      onExpandLogs={() => setShowLogModal(true)} onInstallCore={onInstallCore}
      loadConfiguration={async signal => {
        signal.throwIfAborted()
        const result = active ? await Backend.ReadProfileConfiguration(active) : null
        signal.throwIfAborted()
        return result
      }} />
    <ManageProfilesDialog />
    <AppLogsDialog />
  </>
}
