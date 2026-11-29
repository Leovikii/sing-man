import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Button, Checkbox, Spinner, Toast, ToastBody, Toaster, ToastTitle, Tooltip, useToastController } from '@fluentui/react-components'
import { Dismiss16Regular, Shield16Regular } from '@fluentui/react-icons'
import { getCurrentWindow } from '@tauri-apps/api/window'
import { renderChangelog } from './utils/changelog'
import * as Backend from './api/backend'
import { useApp } from './state/AppContext'
import DesktopDashboard, { updatedLabel } from './components/DesktopDashboard'
import { ServiceWindow, ServiceStatusNotice, serviceStatusContent, serviceStatusLabel, type SettingsTab } from 'sing-ui/service-shell'
import { ConfigurationDialog, useConfigurationDialog } from 'sing-ui/profile-configuration'
import { useLanguage } from 'sing-ui/language'
import { AppLogs } from './components/AppLogsDialog'
import { DesktopConfiguration, useDesktopPortOverride } from './components/DesktopConfiguration'
import SettingsPage, { EditorDialogs } from './components/SettingsPage'
import { ScrollArea } from './components/ScrollArea'
import { ProductDialog } from 'sing-ui/dialog'
import { WindowCaptionButtons } from 'sing-ui/chrome'
import { brandButtonStyle } from 'sing-ui/theme'
import { desktopServiceStatus } from './state/serviceStatus'

const modes = [{ value: 'proxy', label: 'Proxy' }, { value: 'tun', label: 'TUN' }, { value: 'mixed', label: 'Mixed' }]
const modeValue = (tun: boolean, proxy: boolean) => tun ? (proxy ? 'mixed' : 'tun') : 'proxy'

export default function App() {
  const app = useApp()
  const portOverride = useDesktopPortOverride()
  const { locale, t } = useLanguage()
  const nativeWindow = useMemo(getCurrentWindow, [])
  const [maximized, setMaximized] = useState(false)
  const [windowActive, setWindowActive] = useState(true)
  const [serviceControlsOpen, setServiceControlsOpen] = useState(false)
  useEffect(() => {
    let active = true
    const sync = () => { void nativeWindow.isMaximized().then(value => { if (active) setMaximized(value) }).catch(() => {}) }
    const syncFocus = () => { void nativeWindow.isFocused().then(value => { if (active) setWindowActive(value) }).catch(() => {}) }
    sync()
    syncFocus()
    window.addEventListener('resize', sync)
    window.addEventListener('focus', syncFocus)
    window.addEventListener('blur', syncFocus)
    return () => {
      active = false
      window.removeEventListener('resize', sync)
      window.removeEventListener('focus', syncFocus)
      window.removeEventListener('blur', syncFocus)
    }
  }, [nativeWindow])
  const dangerStyle = useMemo(() => brandButtonStyle('#d13438', app.isDark), [app.isDark])
  const [settingsView, setSettingsView] = useState<SettingsTab | null>(null)
  const activeProfile = app.activeProfile?.id ?? ''
  const profiles = useMemo(() => app.profiles.map(profile => ({ id: profile.id, name: profile.name, address: profile.url })), [app.profiles])
  const updated = updatedLabel(locale, app.activeProfile?.updated)
  const configuration = useConfigurationDialog(profiles.find(profile => profile.id === activeProfile), updated)
  const loadConfiguration = useCallback(async (id: string | null, signal: AbortSignal) => {
    signal.throwIfAborted()
    const file = id ? await Backend.ReadProfileConfiguration(id) : null
    signal.throwIfAborted()
    return file
  }, [])
  const openSettings = () => setSettingsView('app')
  const addProfile = () => configuration.open('add', document.activeElement instanceof HTMLElement ? document.activeElement : null)
  const [showQuitConfirm, setShowQuitConfirm] = useState(false)
  const [showUwpModal, setShowUwpModal] = useState(false)
  const [showUpdateDialog, setShowUpdateDialog] = useState(false)
  const promptedVersions = useRef(new Set<string>())
  const [recoveringProxy, setRecoveringProxy] = useState(false)
  const [rememberCloseChoice, setRememberCloseChoice] = useState(false)
  const updateCheckStarted = useRef(false)
  const handoffStarted = useRef(false)
  const errorToastId = useRef<string | null>(null)
  const toastSequence = useRef(0)
  const { dispatchToast, updateToast, dismissToast } = useToastController('app-notifications')

  useEffect(() => {
    if (!app.showErrorAlert || serviceControlsOpen) {
      if (errorToastId.current) dismissToast(errorToastId.current)
      errorToastId.current = null
      return
    }
    const content = <Toast>
      <ToastTitle action={<Button appearance="transparent" size="small" icon={<Dismiss16Regular />} onClick={() => app.setErrorAlert('')} aria-label={t("Dismiss error")} />}>{t("Error")}</ToastTitle>
      <ToastBody className="app-toast-body" tabIndex={0} aria-label={t("Error details")}>{t(app.errorAlertMessage)}
      </ToastBody>
    </Toast>
    if (errorToastId.current) updateToast({ toastId: errorToastId.current, content })
    else {
      errorToastId.current = `app-error-${++toastSequence.current}`
      dispatchToast(content, { toastId: errorToastId.current, intent: 'error', timeout: -1 })
    }
  }, [app.showErrorAlert, app.errorAlertMessage, app.setErrorAlert, dispatchToast, updateToast, dismissToast, serviceControlsOpen, t])

  const reportBackendError = (error: unknown) => {
    app.setErrorAlert(error instanceof Error ? error.message : String(error))
  }

  const serviceResult = (result?: { error: string }) => {
    if (result?.error === 'kernel-missing') openSettings()
    if (result?.error === 'config-missing') setSettingsView('profiles')
  }

  useEffect(() => {
    if (app.initialized && app.programUpdatesEnabled && !app.initialHandoff && !updateCheckStarted.current) {
      updateCheckStarted.current = true
      void app.checkProgramUpdate(true)
    }
  }, [app.checkProgramUpdate, app.initialized, app.initialHandoff, app.programUpdatesEnabled])

  const canShowUpdate = app.programUpdateState === 'available' && !showUpdateDialog && windowActive
    && !serviceControlsOpen && !configuration.request?.open && !app.permissionDialog && !app.showEditor && !showUwpModal && !showQuitConfirm
  useEffect(() => {
    const version = app.programRemoteVer
    if (!canShowUpdate || promptedVersions.current.has(version)) return
    const showWhenClear = () => {
      if (promptedVersions.current.has(version) || document.querySelector('[role="dialog"][aria-modal="true"]')) return
      promptedVersions.current.add(version)
      setShowUpdateDialog(true)
    }
    // Wait for any existing Fluent dialog, including its exit motion.
    const observer = new MutationObserver(showWhenClear)
    observer.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['aria-modal'] })
    showWhenClear()
    return () => observer.disconnect()
  }, [app.programRemoteVer, canShowUpdate])

  useEffect(() => {
    if (!app.initialized || !app.initialHandoff || handoffStarted.current) return
    handoffStarted.current = true
    if (app.initialHandoff.kind === 'uwp') {
      openSettings()
      setShowUwpModal(true)
      void app.loadUwpApps(app.initialHandoff.selected).then(() => app.continueHandoff()).catch(reportBackendError)
    } else {
      if (app.initialHandoff.kind === 'update') openSettings()
      void app.continueHandoff()
    }
  }, [app.initialized, app.initialHandoff])

  const requestQuit = () => {
    if (app.closeBehavior === 'tray') {
      void Backend.MinimizeToTray().catch(reportBackendError)
    } else if (app.closeBehavior === 'quit') {
      void Backend.Quit().catch(reportBackendError)
    } else {
      setShowQuitConfirm(true)
    }
  }

  useEffect(() => {
    if (!app.windowCloseRequested) return
    app.setWindowCloseRequested(false)
    const modal = document.querySelector('[aria-modal="true"]')
    if (modal) {
      const target = modal.contains(document.activeElement) ? document.activeElement : modal
      target?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
      return
    }
    requestQuit()
  }, [app.windowCloseRequested])

  const confirmMinimize = async () => {
    try {
      if (rememberCloseChoice) await app.handleCloseBehaviorChange('tray')
      await Backend.MinimizeToTray()
      setShowQuitConfirm(false)
    } catch (error) {
      reportBackendError(error)
    }
  }

  const confirmQuit = async () => {
    try {
      if (rememberCloseChoice) await app.handleCloseBehaviorChange('quit')
      await Backend.Quit()
      setShowQuitConfirm(false)
    } catch (error) {
      reportBackendError(error)
    }
  }

  const changelog = useMemo(() => renderChangelog(app.programChangelog), [app.programChangelog])
  const kernelUpdating = app.updateState === 'updating'
  const operation = recoveringProxy ? 'recovering' : !app.coreExists && kernelUpdating ? 'installingCore'
    : app.serviceOperation ?? (app.isProcessing ? 'working' : undefined)
  const status = desktopServiceStatus(app, operation)
  const powerBusy = app.isProcessing || app.isSavingProfiles || app.savingInboundOverride || portOverride.busy || recoveringProxy || kernelUpdating
    || app.programUpdateState === 'updating' || (Boolean(app.pendingMode) && (status.issue === 'permissionRequired' || status.issue === 'recoveryFailed'))
  const serviceBusy = powerBusy || Boolean(app.pendingMode)
  const installLocked = app.isChangingUpdateChannel || app.programUpdateState === 'updating'
  const start = () => void app.handleServiceToggle().then(serviceResult).catch(reportBackendError)
  const recoverProxy = async () => {
    setRecoveringProxy(true)
    try { await Backend.RecoverSystemProxy() } catch { /* The recovery event supplies the persistent error. */ }
    finally {
      await app.refreshData().catch(reportBackendError)
      setRecoveringProxy(false)
    }
  }
  const primary = (label: string, onClick: () => void, disabled = false) => <Button appearance="primary" onClick={onClick} disabled={disabled}>{t(label)}</Button>
  const statusAction = () => {
    if (status.state === 'unavailable') return primary('Retry', app.retryInitialization)
    if (status.state === 'loading' || status.operation) return undefined
    switch (status.issue) {
      case 'coreMissing': return primary(app.updateState === 'installError' ? 'Retry download' : 'Download sing-box', () => void app.performUpdate(), installLocked)
      case 'configMissing': return app.activeProfile
        ? primary('Update profile', () => void app.updateActiveProfile(), serviceBusy)
        : profiles.length ? primary('Choose a profile', () => setSettingsView('profiles'), serviceBusy)
          : primary('Add profile', addProfile, serviceBusy)
      case 'permissionRequired': return primary('Authorize', () => app.setPermissionDialog('connect'), serviceBusy)
      case 'recoveryFailed': return primary('Recover system proxy', () => void recoverProxy(), serviceBusy || app.running)
      default: return status.state === 'stopped' ? primary('Start', start, powerBusy) : undefined
    }
  }
  const action = statusAction()
  const restartNotice = app.running && (app.restartRequired || app.inboundOverride.restartRequired) && <ServiceStatusNotice title="Restart to apply changes" intent="info"
    action={<Button disabled={serviceBusy} onClick={() => void app.handleRestartCore()}>{t('Restart')}</Button>} />
  const issueNeedsNotice = status.state === 'unavailable' || status.issue && !status.operation
    && ['permissionRequired', 'recoveryFailed', 'coreExited', 'startupFailed', 'startFailed', 'networkTimeout', 'networkUnverified'].includes(status.issue)
  const statusNotice = issueNeedsNotice ? <ServiceStatusNotice {...serviceStatusContent(status)} action={action} /> : restartNotice

  return (
    <ServiceWindow
      chrome={{ nativeDrag: true, active: windowActive, indicator: app.elevated && <Tooltip content={t("Running as administrator")} relationship="label"><span className="winbox-admin-status" role="img" tabIndex={0} aria-label={t("Running as administrator")}><Shield16Regular /></span></Tooltip> }}
      controls={{
        running: app.running, busy: serviceBusy, powerBusy,
        pendingMode: app.pendingMode && modeValue(app.pendingMode.tunMode, app.pendingMode.sysProxy), portOverride,
        status: t(serviceStatusLabel(status)), profiles, profileId: activeProfile, updated,
        modes: app.inboundOverride.enabled ? modes : [], mode: modeValue(app.tunMode, app.sysProxy),
        onToggle: () => {
          if (!app.running && status.issue === 'permissionRequired') app.setPermissionDialog('connect')
          else if (!app.running && status.issue === 'recoveryFailed') void recoverProxy()
          else start()
        },
        onRestart: () => void app.handleRestartCore(), onProfile: id => void app.switchProfile(id).catch(reportBackendError),
        onUpdate: () => void app.updateActiveProfile(),
        onMode: mode => void app.handleSwitchMode({ tunMode: mode !== 'proxy', sysProxy: mode !== 'tun' }).then(serviceResult).catch(reportBackendError),
        onConfiguration: configuration.open, onVisibilityChange: setServiceControlsOpen,
        updateAvailable: app.programUpdateState === 'available', error: app.showErrorAlert ? app.errorAlertMessage : undefined,
        permissionPending: app.permissionDialog !== null,
      }}
      caption={<WindowCaptionButtons label={t('Window controls')}
            minimize={{ label: t('Minimize'), onClick: () => void Backend.Minimize().catch(reportBackendError) }}
            maximize={{ label: t(maximized ? 'Restore window' : 'Maximize'), maximized,
              onClick: () => void nativeWindow.toggleMaximize().then(() => nativeWindow.isMaximized()).then(setMaximized).catch(reportBackendError) }}
            close={{ label: t('Close'), onClick: requestQuit }} />}
      dashboard={<DesktopDashboard active={settingsView === null} portOverridePending={portOverride.busy} status={status} action={action} notice={statusNotice} />}
      tab={settingsView} onTab={setSettingsView} settingsNotice={statusNotice}
      settingsContent={tab => {
        switch (tab) {
          case 'profiles': return <DesktopConfiguration profiles={profiles} profileId={activeProfile} updated={updated} running={app.running} busy={serviceBusy}
            onOpen={configuration.open} portOverride={portOverride} />
          case 'logs': return <AppLogs />
          case 'app': return <SettingsPage showUwpModal={showUwpModal && app.permissionDialog !== 'uwp'}
            onOpenUwp={() => { setShowUwpModal(true); void app.loadUwpApps() }}
            onCloseUwp={() => setShowUwpModal(false)} onOpenChangelog={() => { promptedVersions.current.add(app.programRemoteVer); setShowUpdateDialog(true) }} />
        }
      }}>
      <Toaster toasterId="app-notifications" position="top" limit={1} offset={{ vertical: 48 }} style={{ width: 'min(360px, calc(100vw - 32px))' }} />
      <EditorDialogs />
      {configuration.request && <ConfigurationDialog key={configuration.request.id} request={configuration.request} profileId={activeProfile} running={app.running}
        read={loadConfiguration} onCommand={app.mutateProfile} acceptsHttp onClose={configuration.close} />}

      <ProductDialog
        open={app.permissionDialog !== null}
        closeLabel={t('Close')}
        title={t("Administrator permission")}
        busy={app.authorizing}
        onOpenChange={open => { if (!open && !app.authorizing) app.setPermissionDialog(null) }}
        footer={<div className="dialog-actions-stretch">
          <Button appearance="primary" disabled={app.authorizing} icon={app.authorizing ? <Spinner size="tiny" /> : undefined} onClick={() => void app.authorize()}>
            {t(app.authorizing ? 'Authorizing' : 'Continue')}
          </Button>
          <Button appearance="secondary" disabled={app.authorizing} onClick={() => app.setPermissionDialog(null)}>{t("Cancel")}</Button>
        </div>}
      >
        <span>{t(app.permissionDialog === 'uwp' ? 'Restart as administrator to edit UWP exemptions' : 'TUN and Mixed require administrator access')}</span>
      </ProductDialog>

      <ProductDialog
        open={showQuitConfirm}
        closeLabel={t('Close')}
        title={t("Exit options")}
        onOpenChange={setShowQuitConfirm}
        width="md"
        footer={(
          <div className="dialog-actions-stretch">
            <Button appearance="primary" style={dangerStyle} className="winbox-danger-button winbox-dialog-button" onClick={() => void confirmQuit()}>{t("Quit")}</Button>
            <Button appearance="secondary" className="winbox-secondary-button winbox-dialog-button" onClick={() => void confirmMinimize()}>{t("Minimize")}</Button>
            <Button appearance="secondary" className="winbox-secondary-button winbox-dialog-button" onClick={() => setShowQuitConfirm(false)}>{t("Cancel")}</Button>
          </div>
        )}
      >
        <p>{t("Minimize or quit?")}</p>
        <Checkbox
          checked={rememberCloseChoice}
          onChange={(_, data) => setRememberCloseChoice(Boolean(data.checked))}
          label={t("Remember my choice")}
        />
      </ProductDialog>

      <ProductDialog
        open={showUpdateDialog}
        closeLabel={t('Close')}
        title={t('Update Sing Man')}
        onOpenChange={setShowUpdateDialog}
        width="md"
        footer={(
          <div className="dialog-actions-stretch">
            <Button appearance="primary" className="winbox-primary-button winbox-dialog-button" disabled={app.isChangingUpdateChannel || kernelUpdating || app.programUpdateState !== 'available'}
              onClick={() => { setShowUpdateDialog(false); openSettings(); void app.performProgramUpdate() }}>
              {t("Update now")}
            </Button>
            <Button appearance="secondary" className="winbox-secondary-button winbox-dialog-button" onClick={() => setShowUpdateDialog(false)}>{t("Later")}</Button>
          </div>
        )}
      >
        <p>{app.programLocalVer} → {app.programRemoteVer}</p>
        <p>{t('Sing Man will restart after the update.')}</p>
        {changelog ? <ScrollArea key={app.programRemoteVer} maxHeight="45vh" style={{ minHeight: 0 }}><div className="markdown-body" onClick={(event) => {
          const link = (event.target as Element).closest('a')
          if (!link) return
          event.preventDefault()
          void Backend.BrowserOpenURL(link.href).catch(reportBackendError)
        }} dangerouslySetInnerHTML={{ __html: changelog }} /></ScrollArea> : <p>{t('Release notes unavailable')}</p>}
      </ProductDialog>
    </ServiceWindow>
  )
}
