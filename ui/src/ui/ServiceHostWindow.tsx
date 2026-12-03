import { useCallback, useId, useState } from 'react'
import { Button } from './Button'
import { Input } from '@fluentui/react-components'
import { hostMessage, type FrontendHost, type HostCommand } from './host'
import { ConfigPortOverride, ServiceDashboard, ServiceWindow, ServiceStatusNotice, serviceStatusContent, serviceStatusLabel, type ServiceIssue, type ServiceStatus, type SettingsTab } from './ServiceShell'
import { ConfigurationPage, ConfigurationDialog, useConfigurationDialog, useProfileUpdate } from './ProfileConfiguration'
import { ApplicationSettings, StartupSettings } from './ApplicationSettings'
import { SettingsRow, SettingsSwitch } from './SettingsLayout'
import { ApplicationLogs } from './ApplicationLogs'
import { InboundOverrideSettings } from './InboundOverrideSettings'
import { uiText } from './text'
import { useHost } from './useHost'
import { WindowCaptionButtons } from './WindowTitleBar'
import { useLanguage } from './LanguageProvider'
import type { useAppearance } from './useAppearance'
import type { Status } from './types'
import { AppUpdateDialog, UpdateProgress, useUpdatePrompt, type VersionInfo } from './UpdateAction'
import type { UpdateTarget } from './host'

type AppearancePreferences = Pick<ReturnType<typeof useAppearance>, 'theme' | 'scheme' | 'language' | 'locale' | 'onTheme' | 'onScheme' | 'onLanguage' | 'ready' | 'error'>
const serviceIssues: Partial<Record<Status, ServiceIssue>> = {
  standby: 'standby', coreMissing: 'coreMissing', configMissing: 'configMissing', error: 'startFailed',
  recoveryFailed: 'recoveryFailed', permissionRequired: 'permissionRequired', networkTimeout: 'networkTimeout',
}

export function ServiceHostWindow({ client, theme, scheme, language, locale, onTheme, onScheme, onLanguage, ready, error }: AppearancePreferences & {
  client: FrontendHost
}) {
  const { t } = useLanguage()
  const text = uiText[locale]
  const { snapshot, status, pending, execute, notice, setNotice } = useHost(client)
  const [settings, setSettings] = useState<SettingsTab | null>(null)
  const [serviceControlsOpen, setServiceControlsOpen] = useState(false)
  const [clearedLogs, setClearedLogs] = useState<string[]>([])
  const [copiedLogs, setCopiedLogs] = useState(false)
  const availableAppVersion = snapshot.updates?.app?.state === 'available' ? snapshot.updates.app.version : undefined
  const profileId = snapshot.activeProfileId ?? ''
  const source = snapshot.source
  const load = useCallback<FrontendHost['readConfiguration']>((id, signal) => client.readConfiguration(id, signal), [client])
  const profileUpdate = useProfileUpdate(source ?? profileId, snapshot.updatedAt, () => execute({ kind: 'update' }))
  const configuration = useConfigurationDialog(snapshot.profiles.find(profile => profile.id === profileId), profileUpdate.updated)
  const busy = status === 'loading' || status === 'unavailable' || Boolean(pending)
  const pendingMode = pending?.kind === 'mode' ? pending.value : undefined
  const canStart = status === 'stopped' || status === 'standby' || status === 'error' || status === 'networkTimeout'
  const powerBusy = busy && !(pendingMode && canStart)
  const executeOrThrow = async (command: HostCommand) => {
    if (!await execute(command)) throw new Error(command.kind === 'selectProfile' ? 'Could not switch profile' : 'Operation failed')
  }
  const windowControls = client.windowControls
  const reportWindowError = () => setNotice({ intent: 'error', message: { key: 'operationFailed' } })
  const { inboundOverride } = snapshot
  const offeredMode = snapshot.modeControl ?? client.modeControl
  const modeControl = !offeredMode?.requiresInboundOverride || inboundOverride?.enabled ? offeredMode : undefined
  const modes = modeControl?.options ?? []
  const showInboundSettings = inboundOverride && (inboundOverride.editable || (inboundOverride.enabled && client.openInboundEditor))
  const { autostart, startupDelay } = snapshot.settings
  const saveSettings = (settings: typeof snapshot.settings) => void execute({ kind: 'saveSettings', settings: { ...snapshot.settings, ...settings } })
  const installing = Object.values(snapshot.updates ?? {}).some(update => update.state === 'updating')
  const coreUpdate = snapshot.updates?.core
  const [kernelConnection, setKernelConnection] = useState<string>()
  const [kernelPreview, setKernelPreview] = useState<boolean>()
  const kernelConnectionId = useId()
  const selectedKernelConnection = kernelConnection ?? coreUpdate?.mirror ?? ''
  const selectedKernelPreview = kernelPreview ?? coreUpdate?.preview ?? false
  const coreOptions = { coreConnection: selectedKernelConnection.trim(), corePreview: selectedKernelPreview }
  const changedCoreOptions = coreOptions.coreConnection !== (coreUpdate?.mirror ?? '') || coreOptions.corePreview !== (coreUpdate?.preview ?? false)
  const installingCore = status === 'coreMissing' && coreUpdate?.state === 'updating'
  const updatePrompt = useUpdatePrompt(availableAppVersion, installing || serviceControlsOpen || Boolean(pending || configuration.request?.open))
  const portOverride = snapshot.portOverride === undefined ? undefined : {
    enabled: snapshot.portOverride, disabled: status === 'unavailable' || installing || Boolean(pending && pending.kind !== 'mode'),
    busy: pending?.kind === 'mode', error: '', onChange: (enabled: boolean) => void execute({ kind: 'mode', value: enabled ? 'all' : 'config' }),
  }
  const versionInfo = (target: UpdateTarget, version: string | null): VersionInfo => {
    const update = snapshot.updates?.[target]
    const options = target === 'core' ? coreOptions : {}
    const install = () => void execute({ kind: 'installUpdate', target, ...options })
    return { version, error: update?.error,
      unavailableReason: target === 'app' && !update && status !== 'loading' && status !== 'unavailable' ? t('Program updates require a release public key.') : undefined,
      update: update && {
      kind: target === 'app' ? 'program' : 'kernel',
      state: pending?.kind === 'checkUpdate' && pending.target === target ? 'checking'
        : target === 'core' && changedCoreOptions && !installing ? 'idle' : update.state,
      progress: update.progress ?? 0, remoteVersion: update.version ?? '', onUpdate: target === 'app' ? updatePrompt.show : install,
      onRetry: install, onCheck: () => void execute({ kind: 'checkUpdate', target, ...options }),
      disabled: busy || installing, restartOnSuccess: false,
    } }
  }
  const logLines = snapshot.logs.map(log => [
    log.time ? '[' + log.time + '] ' : '',
    '[' + log.level + '] ',
    hostMessage(log.message, text),
  ].join(''))
  const logText = logLines.filter(line => !clearedLogs.includes(line)).join('\n')
  const service: ServiceStatus = {
    state: status === 'running' || status === 'loading' || status === 'unavailable' ? status : 'stopped',
    issue: serviceIssues[status],
    operation: pending?.kind === 'start' ? 'starting' : pending?.kind === 'stop' ? 'stopping'
      : pending?.kind === 'restart' ? 'restarting' : installingCore ? 'installingCore' : status === 'recovering' ? 'recovering' : undefined,
  }
  const content = serviceStatusContent(service)
  const action = status === 'unavailable' || status === 'recoveryFailed'
    ? <Button appearance="primary" disabled={Boolean(pending)} onClick={() => void execute({ kind: 'retry' })}>{text.retry}</Button>
    : installingCore ? <UpdateProgress kind="kernel" progress={coreUpdate.progress ?? 0} />
    : service.operation ? undefined : canStart
      ? <Button appearance="primary" disabled={powerBusy} onClick={() => void execute({ kind: 'start' })}>{t('Start')}</Button>
      : status === 'configMissing' ? <Button appearance="primary" disabled={busy} onClick={() => setSettings('profiles')}>{t('Open settings')}</Button>
        : status === 'coreMissing' && coreUpdate
          ? <Button appearance="primary" disabled={busy || installing} onClick={() => void execute({ kind: 'installUpdate', target: 'core', ...coreOptions })}>
            {t(coreUpdate.state === 'installError' ? 'Retry download' : 'Download sing-box')}</Button> : undefined
  const persistent = status === 'unavailable' || status === 'permissionRequired' || status === 'recoveryFailed' || status === 'error'
  const restartNotice = status === 'running' && inboundOverride?.restartRequired && <ServiceStatusNotice
    title="Restart to apply changes" intent="info" action={<Button disabled={busy} onClick={() => void execute({ kind: 'restart' })}>{t('Restart')}</Button>} />
  const duplicateStartFailure = status === 'error' && notice && 'key' in notice.message && notice.message.key === 'startFailed'
  const statusNotice = persistent ? <ServiceStatusNotice title={content.title} description={content.description} action={action} /> : restartNotice

  return <ServiceWindow controls={{
      running: snapshot.status === 'running', busy: busy || installing, powerBusy: powerBusy || installing,
      pendingMode: portOverride ? undefined : pendingMode, portOverride, status: t(serviceStatusLabel(service)),
      profiles: snapshot.profiles, profileId, canManageProfiles: snapshot.canManageProfiles, profileUpdate,
      source,
      modes, mode: snapshot.mode ?? '', modeLabel: modeControl ? t(modeControl.label) : undefined,
      onToggle: () => void execute({ kind: status === 'running' ? 'stop' : 'start' }),
      onRestart: () => void execute({ kind: 'restart' }),
      onProfile: id => void execute({ kind: 'selectProfile', id }),
      onMode: value => void execute({ kind: 'mode', value }),
      onConfiguration: configuration.open, onVisibilityChange: setServiceControlsOpen,
      updateAvailable: Boolean(availableAppVersion), error: notice?.intent === 'error' ? hostMessage(notice.message, text) : undefined,
    }}
    caption={windowControls && <WindowCaptionButtons label={t('Window controls')}
      minimize={{ label: t('Minimize'), onClick: () => void windowControls.minimize().catch(reportWindowError) }}
      close={{ label: t('Close'), onClick: () => void windowControls.close().catch(reportWindowError) }} />}
    dashboard={<ServiceDashboard active={!settings} status={service} panel={snapshot.dashboard} action={action} notice={statusNotice}
        onOpenLogs={() => setSettings('logs')}
        description={status === 'coreMissing' && coreUpdate?.state === 'installError' ? 'Download failed' : undefined}
        preservePanel={pending?.kind === 'mode'} onRetry={() => void execute({ kind: 'retry' })}
        onRetryDownload={() => void execute({ kind: 'restart' })}
        onOpen={() => void execute({ kind: 'dashboard' })} />}
    tab={settings} onTab={setSettings}
    settingsNotice={statusNotice}
    settingsContent={tab => tab === 'app' ? <ApplicationSettings platform={client.platform} appVersion={versionInfo('app', snapshot.appVersion ?? client.appVersion)}
          coreVersion={versionInfo('core', snapshot.coreVersion)}
          appearance={{ theme, scheme, language, onTheme, onScheme, onLanguage, disabled: !ready, error }}
          general={(snapshot.canAdoptCore || autostart !== undefined || coreUpdate) && <>{snapshot.canAdoptCore ? <Button disabled={busy} onClick={() => void execute({ kind: 'adoptCore' })}>{t('Manage existing sing-box')}</Button>
            : autostart !== undefined && <StartupSettings enabled={autostart} disabled={busy} onChange={autostart => saveSettings({ autostart })}
              delay={startupDelay !== undefined ? { enabled: startupDelay, onChange: startupDelay => saveSettings({ startupDelay }) } : undefined} />}
            {coreUpdate && <>
              <SettingsSwitch label={t('Kernel preview releases')} checked={selectedKernelPreview} disabled={busy || installing}
                onChange={(_, data) => setKernelPreview(data.checked)} />
              <SettingsRow label={t('Kernel download proxy or relay')} htmlFor={kernelConnectionId}>
                <Input id={kernelConnectionId} value={selectedKernelConnection} placeholder={t('Direct connection')} disabled={busy || installing}
                  onChange={(_, data) => setKernelConnection(data.value)} />
              </SettingsRow>
            </>}
          </>} />
          : tab === 'logs' ? <ApplicationLogs text={logText} copied={copiedLogs}
            onCopy={() => void navigator.clipboard.writeText(logText).then(() => setCopiedLogs(true)).catch(reportWindowError)}
            onClear={() => { setClearedLogs(logLines); setCopiedLogs(false) }} />
            : <ConfigurationPage profiles={snapshot.profiles} profileId={profileId} source={source} profileUpdate={profileUpdate}
                running={snapshot.status === 'running'} busy={busy || installing}
                canManage={source !== undefined || snapshot.canManageProfiles} onSelect={id => executeOrThrow({ kind: 'selectProfile', id })}
                onOpen={configuration.open}
              notice={snapshot.externalConfigurationEdit && <ServiceStatusNotice title="Configuration changed on the device" intent="info"
                action={<Button disabled={busy} onClick={() => void execute({ kind: 'adoptCore' })}>{t('Use device configuration')}</Button>} />}
              overrides={(portOverride || showInboundSettings) && <>
                {portOverride && <ConfigPortOverride {...portOverride} />}
                {showInboundSettings && <InboundOverrideSettings state={inboundOverride} disabled={busy} busy={pending?.kind === 'setInboundOverride'}
                  onChange={enabled => void execute({ kind: 'setInboundOverride', enabled })}
                  onEdit={client.openInboundEditor ? () => void client.openInboundEditor?.().catch(reportWindowError) : undefined} />}
              </>} />}
    notification={notice && !duplicateStartFailure && !configuration.request?.open && !(notice.intent === 'error' && serviceControlsOpen)
      ? { message: hostMessage(notice.message, text), intent: notice.intent, onDismiss: () => setNotice(null) } : undefined}>
    {configuration.request && <ConfigurationDialog key={configuration.request.id} request={configuration.request}
      profileId={profileId} running={snapshot.status === 'running'} source={source} read={load} onCommand={snapshot.canManageProfiles ? executeOrThrow : undefined}
      onSaveSource={source !== undefined ? address => executeOrThrow({ kind: 'saveSource', address }) : undefined} onClose={configuration.close} />}
    <AppUpdateDialog open={updatePrompt.open} onOpenChange={updatePrompt.setOpen}
      version={snapshot.appVersion ?? client.appVersion} nextVersion={availableAppVersion} notes={snapshot.updates?.app?.notes}
      disabled={busy || installing || !availableAppVersion}
      onUpdate={() => { updatePrompt.setOpen(false); setSettings('app'); void execute({ kind: 'installUpdate', target: 'app' }) }} />
  </ServiceWindow>
}
