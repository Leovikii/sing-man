import { useServiceLogs } from './useServiceLogs'
import { useServiceUpdates } from './useServiceUpdates'
import { useCallback, useEffect, useState } from 'react'
import { Spinner, useEventCallback } from '@fluentui/react-components'
import { Button, IconButton, SettingsAction } from './Button'
import { Delete16Regular } from '@fluentui/react-icons'
import { profileFailure, hostMessage, type FrontendHost, type HostCommand } from './host'
import { ModeSelector, ConfigPortOverride, ServiceDashboard, ServiceWindow, ServiceStatusNotice, serviceStatusContent, serviceStatusLabel, type ServiceIssue, type ServiceStatus, type SettingsTab } from './ServiceShell'
import { powerActionState, settingsActivity, updateLocksActions } from './serviceStatus'
import { ConfigurationPage, ConfigurationDialog, useConfigurationDialog } from './ProfileConfiguration'
import { ApplicationSettings, StartupSettings } from './ApplicationSettings'
import { SettingsRow, SettingsSwitch } from './SettingsLayout'
import { SettingsSelect } from './AppearanceSettings'
import { ApplicationLogs } from './ApplicationLogs'
import { uiText } from './text'
import { useHost } from './useHost'
import { WindowCaptionButtons } from './WindowTitleBar'
import { ProductDialog } from './ProductDialog'
import { useLanguage } from './LanguageProvider'
import type { useAppearance } from './useAppearance'
import type { Status } from './types'
import { AppUpdateDialog, UpdateProgress } from './UpdateAction'
import { LoopbackSettings } from './LoopbackSettings'

type AppearancePreferences = Pick<ReturnType<typeof useAppearance>, 'theme' | 'scheme' | 'language' | 'locale' | 'onTheme' | 'onScheme' | 'onLanguage' | 'ready' | 'error'>
const serviceIssues: Partial<Record<Status, ServiceIssue>> = {
  standby: 'standby', coreMissing: 'coreMissing', configMissing: 'configMissing', error: 'startFailed', coreExited: 'coreExited',
  recoveryFailed: 'recoveryFailed', kernelServiceUnavailable: 'kernelServiceUnavailable', networkTimeout: 'networkTimeout',
  detecting: 'detecting', networkUnverified: 'networkUnverified',
}

export function ServiceHostWindow({ client, theme, scheme, language, locale, onTheme, onScheme, onLanguage, ready, error }: AppearancePreferences & {
  client: FrontendHost
}) {
  const { t } = useLanguage()
  const text = uiText[locale]
  const { snapshot, dashboardReady, status, pending, execute, notice, noticeProfile, setNotice } = useHost(client)
  const [settings, setSettings] = useState<SettingsTab | null>(null)
  const [serviceControlsOpen, setServiceControlsOpen] = useState(false)
  const [confirmRemoveCore, setConfirmRemoveCore] = useState(false)
  const [signingOut, setSigningOut] = useState(false)
  const removingCore = pending?.kind === 'removeCore' || Boolean(snapshot.coreRemovalPending)
  const profileId = snapshot.activeProfileId ?? ''
  const load = useCallback<FrontendHost['readConfiguration']>((id, signal, preview) => client.readConfiguration(id, signal, preview), [client])
  const [rejected, setRejected] = useState<string>()
  useEffect(() => { setRejected(undefined) }, [profileId])
  const active = snapshot.profiles.find(profile => profile.id === profileId)
  const selectedProfile = snapshot.profiles.find(profile => profile.id === rejected) ?? active
  const selectedId = selectedProfile?.id ?? ''
  const inactive = selectedId !== profileId
  const selectProfile = async (id: string) => {
    if (id === profileId) { setNotice(null); setRejected(undefined); return }
    const next = await execute({ kind: 'selectProfile', id })
    setRejected(next ? undefined : id)
  }
  const diagnostic = notice?.intent === 'error' && 'text' in notice.message ? notice.message.text : ''
  const code = notice && 'text' in notice.message ? notice.message.code : undefined
  const profileProblem = profileFailure(diagnostic, code)
  const actionMessage = client.windowControls && diagnostic.startsWith('sing-box startup failed: ') ? diagnostic
    : diagnostic === 'the active profile changed before the update started' ? t('The active profile changed. Try again.') : undefined
  const profileError = notice?.intent === 'error' && noticeProfile !== undefined && noticeProfile === selectedId
  const noticeMessage = !notice ? undefined : notice.intent === 'success' || 'key' in notice.message
    ? hostMessage(notice.message, text)
    : actionMessage ?? (profileProblem ? t(profileProblem) : profileError ? t('Configuration update failed.') : text.messages.operationFailed)
  const profileUpdate = {
    inactive, activeName: active?.name,
    pending: pending?.kind === 'update' && pending.id === selectedId,
    failed: profileError,
    onUpdate: () => void execute({ kind: 'update', id: selectedId }),
  }
  const configuration = useConfigurationDialog(selectedProfile)
  const profileControls = { profiles: snapshot.profiles, profileId: selectedId, canManageProfiles: snapshot.canManageProfiles,
    profileUpdate, onProfile: selectProfile }
  const settingProblem = notice?.intent === 'error' && (inactive || noticeProfile !== undefined || (profileProblem && code !== 'listen'))
  const activity = settingsActivity(pending)
  const unavailable = status === 'loading' || status === 'unavailable'
  const busy = unavailable || Boolean(pending)
  const portPending = activity === 'ports'
  const pendingMode = pending?.kind === 'mode' && !portPending ? pending.value : undefined
  const { canStart, powerBusy } = powerActionState(status, busy, pending?.kind === 'mode')
  const executeOrThrow = async (command: HostCommand) => {
    let failure = ''
    const next = await execute(command, message => { failure = message })
    if (!next) {
      throw new Error(failure || (command.kind === 'selectProfile' ? 'Could not switch profile'
        : command.kind === 'update' ? 'Configuration update failed.' : 'Operation failed'))
    }
    return next
  }
  const windowControls = client.windowControls
  const [confirmClose, setConfirmClose] = useState(false)
  const reportWindowError = () => setNotice({ intent: 'error', message: { key: 'operationFailed' } })
  const pendingDraft = () => document.querySelector('[data-pending-draft]') !== null
  const requestQuit = useEventCallback(() => {
    setConfirmClose(false)
    if (!pendingDraft()) void windowControls?.resolveClose(true).catch(reportWindowError)
  })
  const minimizeToTray = () => {
    setConfirmClose(false)
    void windowControls?.resolveClose(false).catch(reportWindowError)
  }
  const closeWindow = useEventCallback(() => {
    if (snapshot.settings.closeAction === 'quit') requestQuit()
    else if (snapshot.settings.closeAction === 'tray') minimizeToTray()
    else setConfirmClose(true)
  })
  useEffect(() => windowControls?.onQuitRequest?.(() => !pendingDraft()), [windowControls])
  useEffect(() => windowControls?.onNativeClose?.(closeWindow), [windowControls, closeWindow])
  const { inboundOverride } = snapshot
  const offeredMode = snapshot.modeControl ?? client.modeControl
  const modeControl = !offeredMode?.requiresInboundOverride || inboundOverride?.enabled ? offeredMode : undefined
  const modes = modeControl?.options ?? []
  const showInboundSettings = inboundOverride?.editable
  const { autostart, startupDelay, autoConnect, closeAction } = snapshot.settings
  const saveSettings = (settings: typeof snapshot.settings) => void execute({ kind: 'saveSettings', settings })
  const updates = Object.values(snapshot.updates ?? {})
  const installing = snapshot.coreRemovalPending || updates.some(update => update.state === 'updating')
  const updateBusy = Boolean(snapshot.coreRemovalPending) || updates.some(update => updateLocksActions(update.state))
  const profileLocked = !!activity && activity !== 'profile'
  const overrideBusy = unavailable || installing || activity === 'overrides'
  const generalBusy = unavailable || activity === 'general'
  const versionBusy = unavailable || updateBusy || activity === 'versions'
  const coreUpdate = snapshot.updates?.core
  const appUpdate = snapshot.updates?.app
  const logs = useServiceLogs(snapshot, settings === 'logs', text, diagnostic, reportWindowError)
  const { availableAppVersion, updateFailure, dismissUpdateFailure, updatePrompt, runUpdate, cancelDownload, versionInfo, selectedKernelPreview } =
    useServiceUpdates(snapshot, pending, execute, busy, versionBusy, updateBusy || serviceControlsOpen || Boolean(pending || configuration.request?.open), logs.retry)
  const onOpenLogs = () => { dismissUpdateFailure(); setSettings('logs') }
  const installingCore = status === 'coreMissing' && coreUpdate?.state === 'updating'
  const changePorts = useCallback((enabled: boolean) => void execute({ kind: 'mode', value: enabled ? 'all' : 'config' }), [execute])
  const portOverride = snapshot.portOverride === undefined ? undefined : {
    enabled: snapshot.portOverride, disabled: overrideBusy,
    busy: portPending, error: '', onChange: changePorts,
  }
  const service: ServiceStatus = {
    state: status === 'running' || status === 'loading' || status === 'unavailable' ? status : 'stopped',
    issue: serviceIssues[status],
    operation: pending?.kind === 'start' ? 'starting' : pending?.kind === 'stop' ? 'stopping'
      : pending?.kind === 'restart' ? 'restarting' : installingCore ? 'installingCore' : status === 'recovering' ? 'recovering' : undefined,
  }
  const content = serviceStatusContent(service)
  const action = status === 'unavailable' || status === 'recoveryFailed' || status === 'kernelServiceUnavailable'
    ? <Button appearance="primary" disabled={Boolean(pending)} onClick={() => void execute({ kind: 'retry' })}>{t('Retry')}</Button>
    : installingCore ? <UpdateProgress kind="kernel" progress={coreUpdate.progress ?? 0} onCancel={cancelDownload('core')} />
    : service.operation ? undefined : canStart
      ? <Button appearance="primary" disabled={powerBusy} onClick={() => void execute({ kind: 'start' })}>{t('Start')}</Button>
      : status === 'configMissing' ? <Button appearance="primary" disabled={busy} onClick={() => setSettings('profiles')}>{t('Open settings')}</Button>
        : status === 'coreMissing' && coreUpdate
          ? <Button appearance="primary" disabled={busy || updateBusy} onClick={() => runUpdate('core', 'installUpdate')}>
            {t(coreUpdate.state === 'installError' ? 'Retry download' : 'Download sing-box')}</Button> : undefined
  const persistent = status === 'unavailable' || status === 'kernelServiceUnavailable' || status === 'recoveryFailed' || status === 'error' || status === 'coreExited'
  const restart = snapshot.canRestart === false ? undefined : () => void execute({ kind: 'restart' })
  const restartNotice = status === 'running' && restart && inboundOverride?.restartRequired && <ServiceStatusNotice
    title="Restart to apply changes" intent="info" action={<Button disabled={busy} onClick={restart}>{t('Restart')}</Button>} />
  const duplicateStartFailure = status === 'error' && notice && 'key' in notice.message && notice.message.key === 'startFailed'
  const statusNotice = persistent ? <ServiceStatusNotice title={content.title} description={content.description} action={action} /> : restartNotice

  const [directory, setDirectory] = useState<{ kind: 'data' | 'work'; clean: boolean; open: boolean; error?: string }>()
  const closeDirectory = () => setDirectory(current => current && { ...current, open: false })
  const directoryLabel = (kind: 'data' | 'work') => t(kind === 'data' ? 'Data folder' : 'Working directory')
  const directoryRow = (kind: 'data' | 'work') => {
    const path = snapshot.directories?.[kind]
    if (!path) return null
    const label = directoryLabel(kind)
    const blocked = snapshot.status === 'running'
    return <SettingsRow label={label}>
      {kind === 'work' && <IconButton icon={<Delete16Regular />} label={t('Clean working directory')}
        disabled={versionBusy} disabledFocusable={blocked} description={blocked ? t('Stop sing-box before cleaning') : undefined}
        onClick={() => { if (!blocked) setDirectory({ kind, open: true, clean: true }) }} />}
      <SettingsAction aria-label={t('View') + ' ' + label} onClick={() => setDirectory({ kind, open: true, clean: false })}>{t('View')}</SettingsAction>
    </SettingsRow>
  }
  return <ServiceWindow controls={{
      running: snapshot.status === 'running', busy: busy || installing, powerBusy: powerBusy || installing,
      pendingMode, portOverride, status: t(serviceStatusLabel(service)),
      ...profileControls, profileLocked,
      modes, mode: snapshot.mode ?? '', modeLabel: modeControl ? t(modeControl.label) : undefined,
      onToggle: () => void execute({ kind: status === 'running' ? 'stop' : 'start' }),
      onRestart: restart,
      onMode: value => void execute({ kind: 'mode', value }),
      onConfiguration: configuration.open, onVisibilityChange: setServiceControlsOpen,
      updateAvailable: Boolean(availableAppVersion), error: notice?.intent === 'error' ? noticeMessage : undefined,
    }}
    caption={windowControls && <WindowCaptionButtons label={t('Window controls')}
      minimize={{ label: t('Minimize'), onClick: () => void windowControls.minimize().catch(reportWindowError) }}
      close={{ label: t('Close'), onClick: closeWindow }} />}
    dashboard={dashboardReady && <ServiceDashboard active={!settings} status={service} panel={snapshot.dashboard} action={action} notice={statusNotice}
        onOpenLogs={onOpenLogs}
        description={status === 'coreMissing' && coreUpdate?.state === 'installError' ? 'Download failed' : undefined}
        preservePanel={activity === 'general' || activity === 'overrides' || pending?.kind === 'setUpdatePreview' || pending?.kind === 'mode' || pending?.kind === 'restart' || pending?.kind === 'update'}
        onRetry={() => void execute({ kind: 'retry' })}
        onRetryDownload={restart}
        connect={client.connectDashboard}
        onOpen={url => {
          if (client.openDashboard && url) client.openDashboard(url)
          else void execute({ kind: 'dashboard' })
        }} />}
    tab={settings} onTab={setSettings}
    settingsNotice={statusNotice}
    settingsContent={tab => tab === 'app' ? <ApplicationSettings
          lockVersions={!!activity && activity !== 'versions'}
          lockGeneral={!!activity && activity !== 'general'}
          platform={client.platform === 'windows' ? 'Windows' : client.platform} appVersion={versionInfo('app', snapshot.appVersion ?? client.appVersion)}
          aboutExtra={appUpdate && <SettingsSwitch label={t('Include prereleases')} aria-label={t('Include Sing Man prereleases')} checked={Boolean(appUpdate.preview)} disabled={versionBusy}
            onChange={(_, data) => void execute({ kind: 'setUpdatePreview', target: 'app', corePreview: data.checked })} />}
          coreVersion={versionInfo('core', snapshot.coreVersion)}
          coreActions={snapshot.canRemoveCore && <IconButton icon={<Delete16Regular />} label={t('Uninstall sing-box')} disabled={versionBusy}
            onClick={() => setConfirmRemoveCore(true)} />}
          appearance={{ theme, scheme, language, onTheme, onScheme, onLanguage, disabled: !ready, error }}
          coreControls={<>{directoryRow('work')}{autoConnect === undefined && autostart !== undefined && <StartupSettings enabled={autostart} pendingConfig={snapshot.canRestart === false} disabled={generalBusy || activity === 'versions'} onChange={autostart => saveSettings({ autostart })}
              delay={startupDelay !== undefined ? { enabled: startupDelay, onChange: startupDelay => saveSettings({ startupDelay }) } : undefined} />}
            {coreUpdate && <>
              <SettingsSwitch label={t('Include prereleases')} aria-label={t('Include sing-box prereleases')} checked={selectedKernelPreview} disabled={versionBusy}
                onChange={(_, data) => void execute({ kind: 'setUpdatePreview', target: 'core', corePreview: data.checked })} />
            </>}
          </>}
          general={(snapshot.settings.accelerate !== undefined || autoConnect !== undefined || closeAction !== undefined || client.loopbackExemptions || client.signOut || snapshot.directories) && <>
            <SettingsSwitch label={t('Download acceleration')} checked={snapshot.settings.accelerate ?? false} disabled={generalBusy || updateBusy}
              onChange={(_, data) => void execute({ kind: 'setAccelerate', accelerate: data.checked })} />
            {autoConnect !== undefined && <>
              {autostart !== undefined && <StartupSettings enabled={autostart} disabled={generalBusy} onChange={autostart => saveSettings({ autostart })} />}
              <SettingsRow label={t('Auto connect')}>
                <SettingsSelect label={t('Auto connect')} value={autoConnect} disabled={generalBusy}
                  values={[["smart", t('Smart')], ["always", t('Always')], ["off", t('Off')]]}
                  onChange={autoConnect => saveSettings({ autoConnect })} />
              </SettingsRow>
            </>}
            {closeAction !== undefined && <SettingsRow label={t('On close action')}>
              <SettingsSelect label={t('On close action')} value={closeAction} disabled={generalBusy}
                values={[["ask", t('Ask')], ["tray", t('Minimize to tray')], ["quit", t('Quit')]]}
                onChange={closeAction => saveSettings({ closeAction })} />
            </SettingsRow>}
            {client.loopbackExemptions && <LoopbackSettings client={client.loopbackExemptions} disabled={generalBusy} />}
            {directoryRow('data')}
            {client.signOut && <SettingsRow label={t('Session')}>
              <SettingsAction disabled={generalBusy || signingOut} onClick={async () => {
                setSigningOut(true)
                try { await client.signOut?.() }
                catch { reportWindowError() }
                finally { setSigningOut(false) }
              }}>{t('Sign out')}</SettingsAction>
            </SettingsRow>}
          </>} />
          : tab === 'logs' ? <ApplicationLogs {...logs.props} />
            : <ConfigurationPage {...profileControls} running={snapshot.status === 'running' && !inactive}
                busy={unavailable || installing || activity === 'profile'} inert={profileLocked}
                lockOverrides={!!activity && activity !== 'overrides' && !portPending}
                onOpen={configuration.open} problem={settingProblem ? noticeMessage : undefined}
              notice={snapshot.externalConfigurationEdit && <ServiceStatusNotice title="Configuration changed on the device" intent="info" />}
              overrideSwitch={!inactive && snapshot.configOverrides !== undefined && <SettingsSwitch compact aria-label={t('Config override')} checked={snapshot.configOverrides}
                root={{ inert: portPending }} disabledFocusable={overrideBusy} onChange={(_, data) => void execute({ kind: 'setConfigOverrides', value: data.checked ? 'on' : 'off' })} />}
              overrides={!inactive && (portOverride || showInboundSettings || snapshot.ipv6Override !== undefined || snapshot.logLevelOverride !== undefined) && <>
                {portOverride && <ConfigPortOverride {...portOverride} />}
                {snapshot.logLevelOverride !== undefined && <SettingsRow inert={portPending} label={t('Log level')}>
                  <SettingsSelect label={t('Log level')} value={snapshot.logLevelOverride} disabled={overrideBusy}
                    values={[["", 'Default'], ...['trace', 'debug', 'info', 'warn', 'error', 'fatal', 'panic'].map(level => [level, level] as const)]}
                    onChange={value => void execute({ kind: 'setLogLevel', value })} />
                </SettingsRow>}
                {showInboundSettings && <SettingsSwitch label={t('Override inbounds')} root={{ inert: portPending }} checked={inboundOverride.enabled}
                  disabledFocusable={overrideBusy} aria-busy={pending?.kind === 'setInboundOverride' || undefined}
                  onChange={(_, data) => void execute({ kind: 'setInboundOverride', enabled: data.checked })} />}
                {showInboundSettings && inboundOverride.enabled && modeControl && modes.length > 0 && <SettingsRow label={t(modeControl.label)}>
                  <ModeSelector label={t(modeControl.label)} modes={modes} mode={snapshot.mode ?? ''} pendingMode={pendingMode}
                    busy={busy || !!installing} otherBusy={overrideBusy || busy && !pendingMode} quickChangePending={!!pendingMode || portPending}
                    onMode={value => void execute({ kind: 'mode', value })} />
                </SettingsRow>}
                {snapshot.ipv6Override !== undefined && <SettingsSwitch label="IPv6" checked={snapshot.ipv6Override} root={{ inert: portPending }} disabled={overrideBusy}
                  onChange={(_, data) => void execute({ kind: 'setIPv6Override', enabled: data.checked })} />}
              </>} />}
    notification={updateFailure ? { message: [t(updateFailure.title), updateFailure.detail !== updateFailure.title && updateFailure.detail?.split('\n')[0].slice(0, 160)].filter(Boolean).join(' · '), onOpenLogs, intent: 'error', timeout: 7000, onDismiss: dismissUpdateFailure }
      : notice && noticeMessage && !duplicateStartFailure && !configuration.request?.open &&
      !(notice.intent === 'error' && (serviceControlsOpen || settingProblem && settings === 'profiles'))
      ? { message: noticeMessage, intent: notice.intent, onDismiss: () => setNotice(null) } : undefined}>
    {directory && <ProductDialog open={directory.open} onOpenChange={open => { if (!open) closeDirectory() }}
      title={directoryLabel(directory.kind)} closeLabel={t('Close')} busy={busy}
      footer={directory.clean && <>
        <Button data-initial-focus disabled={busy} onClick={closeDirectory}>{t('Cancel')}</Button>
        <Button appearance="primary" className="ui-destructive-button" disabled={busy || updateBusy || removingCore || snapshot.status === 'running'} onClick={async () => {
          let reason = 'Operation failed'
          if (await execute({ kind: 'cleanDirectory', target: 'work' }, message => { reason = message })) closeDirectory()
          else setDirectory(current => current && { ...current, error: reason })
        }}>{t('Clean')}</Button>
      </>}>
      {directory.error && <p role="alert">{t(directory.error)}</p>}
      {directory.clean && t('Delete all files in the working directory?')}
      <div className="directory-path" dir="ltr">{snapshot.directories?.[directory.kind]}</div>
    </ProductDialog>}
    {configuration.request && <ConfigurationDialog key={configuration.request.id} request={configuration.request}
      profileId={profileId} running={snapshot.status === 'running'} read={load} previewDraft={client.previewDraft} onCommand={snapshot.canManageProfiles ? executeOrThrow : undefined}
      onClose={configuration.close}
      profiles={snapshot.profiles} desktop={!!windowControls} />}
    <ProductDialog open={confirmClose} onOpenChange={setConfirmClose} title={t('Minimize or quit?')} closeLabel={t('Close')}
      footer={<>
        <Button appearance="secondary" onClick={requestQuit}>{t('Quit')}</Button>
        <Button data-initial-focus appearance="primary" onClick={minimizeToTray}>{t('Minimize to tray')}</Button>
      </>}>
      {t('Minimizing to the tray keeps sing-box running.')}
    </ProductDialog>
    <ProductDialog open={confirmRemoveCore} onOpenChange={setConfirmRemoveCore} title={t('Uninstall sing-box?')} closeLabel={t('Close')} busy={removingCore}
      footer={<>
        <Button data-initial-focus disabled={removingCore} onClick={() => setConfirmRemoveCore(false)}>{t('Cancel')}</Button>
        <Button appearance="primary" className="ui-destructive-button" disabled={busy || updateBusy || removingCore} aria-busy={removingCore}
          icon={removingCore ? <Spinner size="tiny" aria-hidden="true" /> : undefined} onClick={async () => {
          if (await execute({ kind: 'removeCore' })) setConfirmRemoveCore(false)
        }}>{t('Uninstall sing-box')}</Button>
      </>}>
      <p>{t('Sing Man will stop and remove the installed kernel. Profiles are kept.')}</p>
    </ProductDialog>
    <AppUpdateDialog open={updatePrompt.open} onOpenChange={updatePrompt.setOpen}
      version={snapshot.appVersion ?? client.appVersion} nextVersion={availableAppVersion} notes={snapshot.updates?.app?.notes}
      disabled={busy || updateBusy || !availableAppVersion}
      onUpdate={() => { updatePrompt.setOpen(false); setSettings('app'); runUpdate('app', 'installUpdate') }} />
  </ServiceWindow>
}
