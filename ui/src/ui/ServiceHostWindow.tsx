import { useCallback, useState } from 'react'
import { Button, Input, MessageBar, MessageBarBody } from '@fluentui/react-components'
import { hostMessage, type FrontendHost } from './host'
import { DashboardPanel, ServiceControls, SettingsWorkspace, type SettingsView } from './ServiceShell'
import { ConfigurationContent } from './ConfigurationContent'
import { ProfileManager } from './ProfileManager'
import { SettingsPage } from './SettingsPage'
import { desktopModes, portModes, statusLabel, textFor } from './text'
import { useHost } from './useHost'
import { WindowCaptionButtons, WindowTitleBar } from './WindowTitleBar'
import { useLanguage } from './LanguageProvider'
import type { useAppearance } from './useAppearance'

type AppearancePreferences = Pick<ReturnType<typeof useAppearance>, 'theme' | 'scheme' | 'language' | 'locale' | 'onTheme' | 'onScheme' | 'onLanguage'>

export function ServiceHostWindow({ client, active = true, theme, scheme, language, locale, onTheme, onScheme, onLanguage }: AppearancePreferences & {
  client: FrontendHost
  active?: boolean
}) {
  const { t } = useLanguage()
  const text = textFor(client.kind, locale)
  const { snapshot, status, pending, execute, notice, setNotice } = useHost(client, active)
  const [settings, setSettings] = useState<SettingsView | null>(null)
  const [source, setSource] = useState<string>()
  const profileId = snapshot.activeProfileId
  const load = useCallback((signal: AbortSignal) => client.readConfiguration(profileId, signal), [client, profileId])
  const date = snapshot.updatedAt ? new Date(snapshot.updatedAt) : null
  const updated = date && !Number.isNaN(date.valueOf()) ? new Intl.DateTimeFormat(locale, { dateStyle: 'short' }).format(date) : ''
  const busy = status === 'loading' || status === 'unavailable' || Boolean(pending)
  const changeSettings = (view: SettingsView | null) => { setSource(undefined); setSettings(view) }
  const windowControls = client.windowControls
  const reportWindowError = () => setNotice({ intent: 'error', message: { key: 'operationFailed' } })
  const modes = client.kind === 'desktop'
    ? desktopModes.map(value => ({ value, label: text.modeLabels[value] }))
    : portModes.map(value => ({ value, label: text.portLabels[value] }))
  const canRetry = status === 'unavailable' || status === 'recoveryFailed'

  return <div className="winbox-shell service-host-window" lang={locale}>
    <WindowTitleBar>
      <ServiceControls running={status === 'running'} busy={busy} modePending={pending?.kind === 'mode'} status={statusLabel(text, client.kind, status, snapshot.mode, pending)}
        profiles={snapshot.profiles} profileId={profileId ?? ''} updated={updated}
        source={client.kind === 'web' ? snapshot.source : undefined} profileLabel={client.kind === 'web' ? text.profile : undefined}
        modes={modes} mode={snapshot.mode} modeLabel={client.kind === 'web' ? text.mode : undefined}
        onToggle={() => void execute({ kind: status === 'running' ? 'stop' : 'start' })}
        onRestart={() => void execute({ kind: 'restart' })} onUpdate={() => void execute({ kind: 'update' })}
        onProfile={id => void execute({ kind: 'selectProfile', id })}
        onMode={value => { const mode = modes.find(option => option.value === value); if (mode) void execute({ kind: 'mode', value: mode.value }) }}
        onSettings={changeSettings} />
      {windowControls && <WindowCaptionButtons label={t('Window controls')}
        minimize={{ label: text.minimize, onClick: () => void windowControls.minimize().catch(reportWindowError) }}
        close={{ label: text.close, onClick: () => void windowControls.close().catch(reportWindowError) }} />}
    </WindowTitleBar>
    <div className="service-host-content">
      <DashboardPanel active={!settings} url={status === 'running' ? snapshot.dashboardUrl ?? null : null} loading={status === 'loading'}
        message={status === 'running' ? t('Dashboard unavailable') : statusLabel(text, client.kind, status, snapshot.mode, pending)}
        action={canRetry ? <Button disabled={Boolean(pending)} onClick={() => void execute({ kind: 'retry' })}>{text.retry}</Button>
          : status === 'running' && snapshot.canOpenDashboard
            ? <Button disabled={busy} onClick={() => void execute({ kind: 'dashboard' })}>{t('Open in browser')}</Button> : null} />
      {settings && <SettingsWorkspace view={settings} onTab={changeSettings} onBack={() => changeSettings(null)}>
        {settings === 'app' ? <SettingsPage host={client.kind} locale={locale} language={language} platform={client.platform} appVersion={client.appVersion}
          coreVersion={snapshot.coreVersion ?? '—'} theme={theme} scheme={scheme} settings={snapshot.settings} onTheme={onTheme} onScheme={onScheme}
          onLanguage={onLanguage} onSettings={settings => void execute({ kind: 'saveSettings', settings })} disabled={busy} />
          : <div className="service-settings-page">
            {settings === 'logs' ? <pre className="dialog-log">{snapshot.logs.map(log =>
              `${log.time ? `[${log.time}] ` : ''}[${log.level}] ${hostMessage(log.message, text)}`).join('\n') || text.emptyLogs}</pre>
              : settings === 'preview' ? <ConfigurationContent open loadConfiguration={load} text={text} />
                : settings === 'edit' && snapshot.canManageProfiles ? <ProfileManager text={text} profiles={snapshot.profiles}
                  selected={snapshot.profiles.find(profile => profile.id === profileId)} canManage locked={busy}
                  onSelect={id => void execute({ kind: 'selectProfile', id })} onChange={execute} />
                : <><h2>{text.profile}</h2>
                  {client.kind === 'web' && <form className="service-settings-actions" onSubmit={event => {
                    event.preventDefault(); void execute({ kind: 'saveSource', address: source ?? snapshot.source })
                  }}><Input aria-label={t("Configuration URL")} type="url" value={source ?? snapshot.source} onChange={(_, data) => setSource(data.value)} />
                    <Button type="submit" disabled={busy}>{text.save}</Button></form>}
                  <div className="service-settings-actions"><Button onClick={() => changeSettings('preview')}>{t("Preview")}</Button>
                    {snapshot.canRestoreConfiguration && <Button disabled={busy} onClick={() => void execute({ kind: 'restore' })}>{text.restore}</Button>}</div>
                </>}
          </div>}
      </SettingsWorkspace>}
      {notice && <div className="dashboard-notice"><MessageBar intent={notice.intent}><MessageBarBody>{hostMessage(notice.message, text)}</MessageBarBody></MessageBar></div>}
    </div>
  </div>
}
