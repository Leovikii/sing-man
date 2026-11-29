import { useCallback, useState } from 'react'
import { Button, MessageBar, MessageBarBody } from '@fluentui/react-components'
import { hostMessage, type FrontendHost, type HostCommand } from './host'
import { DashboardPanel, ServiceWindow, ServiceStatusNotice, serviceStatusContent, serviceStatusLabel, type ServiceIssue, type ServiceStatus, type SettingsTab } from './ServiceShell'
import { ConfigurationCard, ConfigurationDialog, useConfigurationDialog } from './ProfileConfiguration'
import { ApplicationSettings, StartupSettings } from './ApplicationSettings'
import { ApplicationLogs } from './ApplicationLogs'
import { InboundOverrideSettings } from './InboundOverrideSettings'
import { Code16Regular } from '@fluentui/react-icons'
import { SettingsCard } from './SettingsLayout'
import { uiText } from './text'
import { useHost } from './useHost'
import { WindowCaptionButtons } from './WindowTitleBar'
import { useLanguage } from './LanguageProvider'
import type { useAppearance } from './useAppearance'
import type { Status } from './types'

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
  const profileId = snapshot.activeProfileId ?? ''
  const source = snapshot.source
  const load = useCallback<FrontendHost['readConfiguration']>((id, signal) => client.readConfiguration(id, signal), [client])
  const date = snapshot.updatedAt ? new Date(snapshot.updatedAt) : null
  const updated = date && !Number.isNaN(date.valueOf()) ? new Intl.DateTimeFormat(locale, { dateStyle: 'short' }).format(date) : ''
  const configuration = useConfigurationDialog(snapshot.profiles.find(profile => profile.id === profileId), updated)
  const busy = status === 'loading' || status === 'unavailable' || Boolean(pending)
  const pendingMode = pending?.kind === 'mode' ? pending.value : undefined
  const canStart = status === 'stopped' || status === 'standby' || status === 'error' || status === 'networkTimeout'
  const powerBusy = busy && !(pendingMode && canStart)
  const executeOrThrow = async (command: HostCommand) => {
    if (!await execute(command)) throw new Error(command.kind === 'selectProfile' ? 'Could not switch profile' : 'Operation failed')
  }
  const windowControls = client.windowControls
  const reportWindowError = () => setNotice({ intent: 'error', message: { key: 'operationFailed' } })
  const modeLabels = { ...text.modeLabels, ...text.portLabels }
  const { inboundOverride } = snapshot
  const modeControl = !client.modeControl?.requiresInboundOverride || inboundOverride?.enabled ? client.modeControl : undefined
  const modes = modeControl?.options.map(value => ({ value, label: modeLabels[value] })) ?? []
  const showInboundSettings = inboundOverride && (inboundOverride.editable || (inboundOverride.enabled && client.openInboundEditor))
  const { autostart, startupDelay } = snapshot.settings
  const saveSettings = (settings: typeof snapshot.settings) => void execute({ kind: 'saveSettings', settings: { ...snapshot.settings, ...settings } })
  const service: ServiceStatus = {
    state: status === 'running' || status === 'loading' || status === 'unavailable' ? status : 'stopped',
    issue: serviceIssues[status],
    operation: pending?.kind === 'start' ? 'starting' : pending?.kind === 'stop' ? 'stopping'
      : pending?.kind === 'restart' ? 'restarting' : status === 'recovering' ? 'recovering' : undefined,
  }
  const panel = snapshot.dashboard
  const panelUrl = service.state === 'running' && panel.state === 'ready' ? panel.url : null
  const dashboardUnavailable = service.state === 'running' && !service.operation && !panelUrl
  const dashboardLoading = dashboardUnavailable && panel.state === 'loading'
  const canOpenDashboard = panel.state === 'browserOnly' || (panel.state === 'unavailable' && panel.canOpenInBrowser)
  const content = serviceStatusContent(service)
  const action = status === 'unavailable' || status === 'recoveryFailed'
    ? <Button appearance="primary" disabled={Boolean(pending)} onClick={() => void execute({ kind: 'retry' })}>{text.retry}</Button>
    : service.operation ? undefined : canStart
      ? <Button appearance="primary" disabled={powerBusy} onClick={() => void execute({ kind: 'start' })}>{t('Start')}</Button>
      : status === 'configMissing' ? <Button appearance="primary" disabled={busy} onClick={() => setSettings('profiles')}>{t('Open settings')}</Button>
        : dashboardUnavailable && canOpenDashboard
          ? <Button disabled={busy} onClick={() => void execute({ kind: 'dashboard' })}>{t('Open in browser')}</Button> : undefined
  const persistent = status === 'unavailable' || status === 'permissionRequired' || status === 'recoveryFailed' || status === 'error'
  const restartNotice = status === 'running' && inboundOverride?.restartRequired && <ServiceStatusNotice
    title="Restart to apply changes" intent="info" action={<Button disabled={busy} onClick={() => void execute({ kind: 'restart' })}>{t('Restart')}</Button>} />
  const duplicateStartFailure = status === 'error' && notice && 'key' in notice.message && notice.message.key === 'startFailed'

  return <ServiceWindow controls={{
      running: snapshot.status === 'running', busy, powerBusy, pendingMode, status: t(serviceStatusLabel(service)),
      profiles: snapshot.profiles, profileId, canManageProfiles: snapshot.canManageProfiles, updated,
      source, profileLabel: source !== undefined ? t('Remote configuration') : undefined,
      modes, mode: snapshot.mode ?? '', modeLabel: modeControl ? t(modeControl.label) : undefined,
      onToggle: () => void execute({ kind: status === 'running' ? 'stop' : 'start' }),
      onRestart: () => void execute({ kind: 'restart' }), onUpdate: () => void execute({ kind: 'update' }),
      onProfile: id => void execute({ kind: 'selectProfile', id }),
      onMode: value => { const mode = modes.find(option => option.value === value); if (mode) void execute({ kind: 'mode', value: mode.value }) },
      onConfiguration: configuration.open,
    }}
    caption={windowControls && <WindowCaptionButtons label={t('Window controls')}
      minimize={{ label: t('Minimize'), onClick: () => void windowControls.minimize().catch(reportWindowError) }}
      close={{ label: t('Close'), onClick: () => void windowControls.close().catch(reportWindowError) }} />}
    dashboard={<DashboardPanel active={!settings} url={panelUrl} loading={dashboardLoading || Boolean(content.loading)}
        message={t(!dashboardUnavailable ? content.title : dashboardLoading ? 'Loading dashboard…' : panel.state === 'disabled' ? 'Dashboard disabled' : panel.state === 'browserOnly' ? 'Dashboard in browser' : 'Dashboard unavailable')}
        description={dashboardUnavailable ? t('sing-box is running.') : content.description && t(content.description)} action={action} notice={restartNotice} />}
    tab={settings} onTab={setSettings}
    settingsNotice={persistent ? <ServiceStatusNotice title={content.title} description={content.description} action={action} /> : restartNotice}
    settingsContent={tab => tab === 'app' ? <ApplicationSettings platform={client.platform} appVersion={client.appVersion}
          coreVersion={snapshot.coreVersion ?? '—'}
          appearance={{ theme, scheme, language, onTheme, onScheme, onLanguage, disabled: !ready, error }}
          general={autostart !== undefined && <StartupSettings enabled={autostart} disabled={busy} onChange={autostart => saveSettings({ autostart })}
            delay={startupDelay !== undefined ? { enabled: startupDelay, onChange: startupDelay => saveSettings({ startupDelay }) } : undefined} />} />
          : tab === 'logs' ? <ApplicationLogs text={snapshot.logs.map(log =>
            `${log.time ? `[${log.time}] ` : ''}[${log.level}] ${hostMessage(log.message, text)}`).join('\n')} />
            : <div className="service-settings-page">
              <ConfigurationCard profiles={snapshot.profiles} profileId={profileId} source={source} updated={updated} running={snapshot.status === 'running'} busy={busy}
                canManage={source !== undefined || snapshot.canManageProfiles} onSelect={id => executeOrThrow({ kind: 'selectProfile', id })}
                onOpen={configuration.open} onRestore={snapshot.canRestoreConfiguration ? () => void execute({ kind: 'restore' }) : undefined} />
              {showInboundSettings && <SettingsCard title={t('Config override')} icon={<Code16Regular aria-hidden="true" />}>
                <InboundOverrideSettings state={inboundOverride} disabled={busy} busy={pending?.kind === 'setInboundOverride'}
                  onChange={enabled => void execute({ kind: 'setInboundOverride', enabled })}
                  onEdit={client.openInboundEditor ? () => void client.openInboundEditor?.().catch(reportWindowError) : undefined} />
              </SettingsCard>}
            </div>}
    panelOverlay={notice && !duplicateStartFailure && !configuration.request?.open && <div className="dashboard-notice"><MessageBar intent={notice.intent}><MessageBarBody>{hostMessage(notice.message, text)}</MessageBarBody></MessageBar></div>}>
    {configuration.request && <ConfigurationDialog key={configuration.request.id} request={configuration.request}
      profileId={profileId} running={snapshot.status === 'running'} source={source} read={load} onCommand={snapshot.canManageProfiles ? executeOrThrow : undefined}
      onSaveSource={source !== undefined ? address => executeOrThrow({ kind: 'saveSource', address }) : undefined} onClose={configuration.close} />}
  </ServiceWindow>
}
