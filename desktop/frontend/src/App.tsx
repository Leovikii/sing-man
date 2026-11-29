import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Button, Checkbox, MessageBar, MessageBarBody, Spinner, Toast, ToastBody, Toaster, ToastTitle, Tooltip, useToastController } from '@fluentui/react-components'
import { Dismiss16Regular, Shield16Regular } from '@fluentui/react-icons'
import { getCurrentWindow } from '@tauri-apps/api/window'
import { renderChangelog } from './utils/changelog'
import * as Backend from './api/backend'
import { useApp } from './state/AppContext'
import DesktopDashboard, { updatedLabel } from './components/DesktopDashboard'
import { ConfigurationContent, ServiceControls, SettingsWorkspace, textFor, type SettingsView } from 'sing-ui/service-shell'
import { useLanguage } from 'sing-ui/language'
import { AppLogs } from './components/AppLogsDialog'
import { ManageProfiles } from './components/ManageProfilesDialog'
import { ConfigurationBack, DesktopConfiguration, useDesktopPortOverride } from './components/DesktopConfiguration'
import SettingsPage, { EditorDialogs } from './components/SettingsPage'
import { ScrollArea } from './components/ScrollArea'
import { ProductDialog } from 'sing-ui/dialog'
import { WindowCaptionButtons, WindowTitleBar } from 'sing-ui/chrome'
import { brandButtonStyle } from 'sing-ui/theme'

const modes = [{ value: 'proxy', label: 'Proxy' }, { value: 'tun', label: 'TUN' }, { value: 'mixed', label: 'Mixed' }]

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
  const [settingsView, setSettingsView] = useState<SettingsView | null>(null)
  const [pendingView, setPendingView] = useState<{ view: SettingsView | null } | null>(null)
  const activeProfile = app.activeProfile?.id ?? ''
  const loadConfiguration = useCallback(async (signal: AbortSignal) => {
    signal.throwIfAborted()
    const file = activeProfile ? await Backend.ReadProfileConfiguration(activeProfile) : null
    signal.throwIfAborted()
    return file
  }, [activeProfile])
  const changeSettings = (view: SettingsView | null, discard = false) => {
    if (view === settingsView) return
    if (settingsView === 'edit') {
      if (app.isSavingProfiles) return
      if (app.isManageProfilesChanged && !discard) { setPendingView({ view }); return }
      app.setShowManageProfilesModal(false)
    }
    if (view === 'edit') app.openManageProfiles()
    setPendingView(null)
    setSettingsView(view)
  }
  const openSettings = () => changeSettings('app')
  const openProfiles = () => changeSettings('edit')
  useEffect(() => {
    if (settingsView === 'edit' && !app.showManageProfilesModal) setSettingsView('profiles')
  }, [settingsView, app.showManageProfilesModal])
  const [showQuitConfirm, setShowQuitConfirm] = useState(false)
  const [showUwpModal, setShowUwpModal] = useState(false)
  const [updateDialog, setUpdateDialog] = useState<'program' | 'kernel'>('program')
  const [showUpdateDialog, setShowUpdateDialog] = useState(false)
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
        {!app.initialized ? <Button onClick={() => { app.setErrorAlert(''); app.retryInitialization() }}>{t("Retry initialization")}</Button> : null}
      </ToastBody>
    </Toast>
    if (errorToastId.current) updateToast({ toastId: errorToastId.current, content })
    else {
      errorToastId.current = `app-error-${++toastSequence.current}`
      dispatchToast(content, { toastId: errorToastId.current, intent: 'error', timeout: -1 })
    }
  }, [app.showErrorAlert, app.errorAlertMessage, app.setErrorAlert, app.initialized, app.retryInitialization, dispatchToast, updateToast, dismissToast, serviceControlsOpen, t])

  const reportBackendError = (error: unknown) => {
    app.setErrorAlert(error instanceof Error ? error.message : String(error))
  }

  const serviceResult = (result?: { error: string }) => {
    if (result?.error === 'kernel-missing') openSettings()
    if (result?.error === 'config-missing') openProfiles()
  }

  useEffect(() => {
    if (app.initialized && !app.showErrorAlert && !app.initialHandoff && !updateCheckStarted.current) {
      updateCheckStarted.current = true
      void app.checkProgramUpdate()
    }
  }, [app.checkProgramUpdate, app.initialized, app.initialHandoff, app.showErrorAlert])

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

  const kernelDialog = updateDialog === 'kernel'
  const changelog = useMemo(() => renderChangelog(kernelDialog ? app.kernelChangelog : app.programChangelog), [kernelDialog, app.kernelChangelog, app.programChangelog])

  return (
    <div className="winbox-shell host-desktop" data-appearance="desktop">
      <WindowTitleBar nativeDrag active={windowActive} indicator={app.elevated && <Tooltip content={t("Running as administrator")} relationship="label"><span className="winbox-admin-status" role="img" tabIndex={0} aria-label={t("Running as administrator")}><Shield16Regular /></span></Tooltip>}>
          <ServiceControls running={app.running} busy={!app.initialized || app.isProcessing || app.isModeSaving || app.isSavingProfiles || portOverride.busy}
            modePending={app.isModeSaving} portOverride={portOverride}
            status={t(!app.initialized ? 'Loading…' : app.isProcessing ? app.msg : app.running ? 'Running' : 'Stopped')}
            profiles={app.profiles} profileId={activeProfile} updated={updatedLabel(locale, app.activeProfile?.updated)}
            modes={modes} mode={app.tunMode ? app.sysProxy ? 'mixed' : 'tun' : 'proxy'}
            onToggle={() => void app.handleServiceToggle().then(serviceResult).catch(reportBackendError)}
            onRestart={() => void app.handleRestartCore()} onProfile={id => void app.switchProfile(id)}
            onUpdate={() => void app.updateActiveProfile()}
            onMode={mode => void app.handleSwitchMode({ tunMode: mode !== 'proxy', sysProxy: mode !== 'tun' }).then(serviceResult).catch(reportBackendError)}
            onSettings={changeSettings} onVisibilityChange={setServiceControlsOpen}
            updateAvailable={app.programUpdateState === 'available'} error={app.showErrorAlert ? app.errorAlertMessage : undefined}
            permissionPending={app.permissionDialog !== null} />
          <WindowCaptionButtons label={t('Window controls')}
            minimize={{ label: t('Minimize'), onClick: () => void Backend.Minimize().catch(reportBackendError) }}
            maximize={{ label: t(maximized ? 'Restore window' : 'Maximize'), maximized,
              onClick: () => void nativeWindow.toggleMaximize().then(() => nativeWindow.isMaximized()).then(setMaximized).catch(reportBackendError) }}
            close={{ label: t('Close'), onClick: requestQuit }} />
      </WindowTitleBar>

      <Toaster toasterId="app-notifications" position="top" limit={1} offset={{ vertical: 48 }} style={{ width: 'min(360px, calc(100vw - 32px))' }} />

      <main className="winbox-page-frame desktop-service-frame">
        <DesktopDashboard active={settingsView === null} portOverridePending={portOverride.busy} onInstallCore={openSettings} onConfigure={openProfiles} />
        {settingsView && <SettingsWorkspace view={settingsView} onBack={() => changeSettings(null)} onTab={changeSettings}>
          {pendingView && <div className="service-settings-page"><MessageBar intent="warning" layout="multiline">
            <MessageBarBody>{t("Unsaved changes")}
              <div className="service-settings-actions">
                <Button size="small" onClick={() => setPendingView(null)}>{t("Keep editing")}</Button>
                <Button size="small" onClick={() => changeSettings(pendingView.view, true)}>{t("Discard and leave")}</Button>
              </div>
            </MessageBarBody>
          </MessageBar></div>}
          {settingsView === 'profiles' && <DesktopConfiguration onPreview={() => changeSettings('preview')} onEdit={openProfiles} portOverride={portOverride} />}
          {settingsView === 'preview' && <section className="service-settings-page" aria-label={t("Profile preview")}>
            <ConfigurationBack onBack={() => changeSettings('profiles')} />
            <h2>{t("Profile preview")}</h2>
            <ConfigurationContent open loadConfiguration={loadConfiguration} text={textFor('desktop', locale)} />
          </section>}
          {settingsView === 'edit' && <ManageProfiles onCancel={() => changeSettings('profiles')} />}
          {settingsView === 'logs' && <AppLogs />}
          {settingsView === 'app' && <SettingsPage showUwpModal={showUwpModal && app.permissionDialog !== 'uwp'}
            onOpenUwp={() => { setShowUwpModal(true); void app.loadUwpApps() }}
            onCloseUwp={() => setShowUwpModal(false)} onOpenChangelog={kind => { setUpdateDialog(kind); setShowUpdateDialog(true) }} />}
        </SettingsWorkspace>}
      </main>
      <EditorDialogs />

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
        title={t(kernelDialog ? 'Update sing-box' : 'Update Sing Man')}
        onOpenChange={setShowUpdateDialog}
        width="md"
        footer={(
          <div className="dialog-actions-stretch">
            <Button appearance="primary" className="winbox-primary-button winbox-dialog-button" disabled={app.isChangingUpdateChannel || ['checking', 'updating'].includes(app.updateState) || ['checking', 'updating'].includes(app.programUpdateState)} onClick={() => { setShowUpdateDialog(false); openSettings(); void (kernelDialog ? app.performUpdate() : app.performProgramUpdate()) }}>
              {t("Update now")}
            </Button>
            <Button appearance="secondary" className="winbox-secondary-button winbox-dialog-button" onClick={() => setShowUpdateDialog(false)}>{t("Later")}</Button>
          </div>
        )}
      >
        <p>{kernelDialog ? app.localVer : app.programLocalVer} → {kernelDialog ? app.remoteVer : app.programRemoteVer}</p>
        <ScrollArea key={updateDialog} maxHeight="45vh" style={{ minHeight: 0 }}><div className="markdown-body" onClick={(event) => {
          const link = (event.target as Element).closest('a')
          if (!link) return
          event.preventDefault()
          void Backend.BrowserOpenURL(link.href).catch(reportBackendError)
        }} dangerouslySetInnerHTML={{ __html: changelog }} /></ScrollArea>
      </ProductDialog>
    </div>
  )
}
