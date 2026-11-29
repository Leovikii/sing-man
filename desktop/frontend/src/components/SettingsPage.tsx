import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import {
  Button,
  Checkbox,
  MessageBar,
  MessageBarBody,
  ProgressBar,
  Spinner,
  Tab,
  TabList,
  Text,
  Textarea,
  Switch,
  Tooltip,
} from '@fluentui/react-components'
import {
  Code16Regular,
  Edit16Regular,
  QuestionCircle16Regular,
  Info24Regular,
} from '@fluentui/react-icons'
import * as Backend from '../api/backend'
import { useApp, type UpdateState } from '../state/AppContext'
import { ProductDialog } from 'sing-ui/dialog'
import { ScrollArea } from './ScrollArea'
import { ExpandMotion, PageMotion } from 'sing-ui/motion'
import { ApplicationSettings, StartupSettings } from 'sing-ui/application-settings'
import { SettingsSelect } from 'sing-ui/appearance-settings'
import { InboundOverrideSettings } from 'sing-ui/inbound-override'
import { SettingsCard, SettingsRow as SettingRow, SettingsSwitch } from 'sing-ui/settings'
import { useLanguage } from 'sing-ui/language'

interface SettingsPageProps {
  showUwpModal: boolean
  onOpenUwp: () => void
  onCloseUwp: () => void
  onOpenChangelog: () => void
}

const autoConnectModes = [
  { value: 'smart', label: 'Smart' },
  { value: 'always', label: 'Always' },
  { value: 'off', label: 'Off' },
]

const closeModes = [
  { value: 'ask', label: 'Ask' },
  { value: 'tray', label: 'Minimize' },
  { value: 'quit', label: 'Quit' },
]

const logLevels = [
  ['', 'Default'],
  ...['trace', 'debug', 'info', 'warn', 'error', 'fatal', 'panic'].map(level => [level, level] as const),
] as const

function SelectSetting({ label, value, options, onChange, disabled = false }: { label: string; value: string; options: { value: string; label: string }[]; onChange: (value: string) => void; disabled?: boolean }) {
  const { t } = useLanguage()
  return <SettingsSelect label={label} value={value} values={options.map(option => [option.value, t(option.label)])} onChange={onChange} disabled={disabled} />
}

function StartupSetting() {
  const app = useApp()
  const [enabled, setEnabled] = useState<boolean | null>(null)
  const [busy, setBusy] = useState(false)
  const inFlight = useRef(false)
  const revision = useRef(0)

  useEffect(() => {
    if (inFlight.current) return
    const current = ++revision.current
    void Backend.GetStartOnBoot().then(value => {
      if (current === revision.current) setEnabled(value)
    }).catch(error => {
      if (current === revision.current) { setEnabled(null); app.setErrorAlert(error.message) }
    })
    return () => { revision.current++ }
  }, [app.setErrorAlert])

  const toggle = async () => {
    if (inFlight.current || enabled === null) return
    inFlight.current = true
    revision.current++
    setBusy(true)
    try {
      const actual = await Backend.SetStartOnBoot(!enabled)
      setEnabled(actual)
      if (actual && app.autoConnectState === 'off') await app.handleAutoConnectChange('smart')
    } catch (error) {
      app.setErrorAlert(error instanceof Error ? error.message : String(error))
      // A failed verification may follow a successful registration. Read reality.
      try { setEnabled(await Backend.GetStartOnBoot()) } catch { setEnabled(null) }
    } finally {
      inFlight.current = false
      setBusy(false)
    }
  }

  return <StartupSettings enabled={enabled === true} disabled={enabled === null} busy={busy} onChange={() => void toggle()} />
}

function UpdateAction({ kind, state, progress, onCheck, onUpdate, onRetry, coreExists, remoteVersion, running, disabled = false }: {
  kind: 'program' | 'kernel'
  state: UpdateState
  progress: number
  onCheck: () => void
  onUpdate: () => void
  onRetry: () => void
  coreExists?: boolean
  remoteVersion: string
  running?: boolean
  disabled?: boolean
}) {
  const { t } = useLanguage()
  const installMissingKernel = kind === 'kernel' && !coreExists
  const status = state === 'checking' ? 'Checking'
    : state === 'success' ? (kind === 'program' ? 'Restarting' : 'Updated')
      : state === 'latest' && !installMissingKernel ? 'Latest'
        : state === 'checkError' ? 'Update check failed'
          : state === 'installError' ? 'Update failed'
            : state === 'available' ? 'Update available' : null
  const needsUpdate = state === 'available' || installMissingKernel
  const retry = state === 'checkError' || state === 'installError'
  const label = retry ? 'Retry' : installMissingKernel ? 'Download' : state === 'available' ? kind === 'program' ? 'View update' : 'Update' : 'Check'
  const action = state === 'installError' ? onRetry : needsUpdate ? onUpdate : onCheck
  return <div className="update-control">
    {state === 'updating' ? <div className="progress-action"><span role="status">{progress === 100 ? t('Installing…') : `${progress}%`}</span>
      <ProgressBar aria-label={t(kind === 'program' ? 'Application download' : 'Kernel download')} className="progress-action-bar" value={progress === 100 ? undefined : progress / 100} />
    </div> : <Button appearance="secondary" disabled={disabled || state === 'checking' || state === 'success'}
      onClick={action}>{t(label)}</Button>}
    {status && <span role="status">{t(status)}{state === 'available' && ` · ${remoteVersion}`}</span>}
    {kind === 'kernel' && running && (state === 'available' || state === 'installError') && <span>{t('Updating restarts sing-box.')}</span>}
  </div>
}

function UwpDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const app = useApp()
  const { locale, t } = useLanguage()
  const sortedApps = [...app.uwpApps].sort((a, b) => a.displayName.localeCompare(b.displayName, locale))
  return (
    <ProductDialog
      open={open}
      closeLabel={t('Close')}
      title={t("UWP loopback exemption")}
      busy={app.uwpSaving}
      onOpenChange={onOpenChange}
      footer={(
        <div className="dialog-actions-right">
          <Button appearance="primary" className="winbox-primary-button winbox-dialog-button" onClick={() => { void app.saveExemptions().then((saved) => { if (saved) onOpenChange(false) }) }} disabled={app.uwpLoading || app.uwpSaving || !app.uwpHasChanges} icon={app.uwpSaving ? <Spinner size="tiny" /> : undefined}>{t(app.uwpSaving ? 'Saving…' : 'Save')}</Button>
          <Button appearance="secondary" className="winbox-secondary-button winbox-dialog-button" onClick={() => onOpenChange(false)} disabled={app.uwpSaving}>{t("Cancel")}</Button>
        </div>
      )}
    >
      <div className="uwp-header">
        <Text>{t('Selected')} <strong>{app.uwpSelectedSIDs.length}</strong> / {app.uwpApps.length}</Text>
        <div className="dialog-actions-right">
          <Button size="small" appearance="secondary" className="winbox-secondary-button winbox-small-button" onClick={app.selectAllUwp} disabled={app.uwpLoading || app.uwpSaving}>{t("All")}</Button>
          <Button size="small" appearance="secondary" className="winbox-secondary-button winbox-small-button" onClick={app.deselectAllUwp} disabled={app.uwpLoading || app.uwpSaving}>{t("None")}</Button>
        </div>
      </div>
      {app.uwpLoading ? <div className="loading-panel"><Spinner label={t("Loading UWP applications…")} /></div> : app.uwpApps.length === 0 ? <div className="empty-panel"><Info24Regular /><Text>{t("No UWP applications found")}</Text></div> : (
        <ScrollArea maxHeight="16rem" className="uwp-list">
          {sortedApps.map((uwp) => <div className="uwp-row" key={uwp.sid}>
            <Checkbox
              className="uwp-checkbox"
              disabled={app.uwpSaving}
              checked={app.uwpSelectedSIDs.includes(uwp.sid)}
              onChange={() => app.toggleUwpApp(uwp.sid)}
              label={{ className: 'uwp-checkbox-label', children: <span className="uwp-copy"><strong>{uwp.displayName}</strong>{uwp.packageName ? <small>{uwp.packageName}</small> : null}</span> }}
              aria-label={`${uwp.displayName}${uwp.packageName ? `, ${uwp.packageName}` : ''}`}
            />
          </div>)}
        </ScrollArea>
      )}
    </ProductDialog>
  )
}

export function EditorDialogs() {
  const app = useApp()
  const { t } = useLanguage()
  const previousEditor = useRef({ open: app.showEditor, type: app.editingType })
  const switchingTab = previousEditor.current.open && previousEditor.current.type !== app.editingType
  useEffect(() => { previousEditor.current = { open: app.showEditor, type: app.editingType } }, [app.showEditor, app.editingType])
  const isMirror = app.editingType === 'mirror'
  const title = t(isMirror ? 'Edit mirror' : 'Edit inbound')
  const resetButton = useRef<HTMLButtonElement>(null)
  const cancelReset = useRef<HTMLButtonElement>(null)
  const wasConfirming = useRef(false)
  useLayoutEffect(() => {
    if (app.showResetConfirm) cancelReset.current?.focus()
    if (wasConfirming.current && !app.showResetConfirm && !app.editorBusy) resetButton.current?.focus()
    wasConfirming.current = app.showResetConfirm
  }, [app.showResetConfirm, app.editorBusy])
  return (
    <ProductDialog
      open={app.showEditor}
      closeLabel={t('Close')}
      title={title}
      onOpenChange={app.setShowEditor}
      width={isMirror ? 'md' : 'lg'}
      className={isMirror ? 'mirror-dialog' : 'editor-dialog'}
      footer={(
        <div className="dialog-actions-right">
          <Button appearance={app.saveBtnText === 'Saved' ? 'secondary' : 'primary'} className="winbox-dialog-button" onClick={() => void app.saveEditor()} disabled={!app.isEditorChanged || app.editorBusy || app.showResetConfirm}>{t(app.saveBtnText === 'Saved' ? 'Saved!' : 'Save')}</Button>
          {app.editorContent !== app.editorDefaultContent ? <Button ref={resetButton} appearance="secondary" className="winbox-dialog-button" disabled={app.editorBusy || app.showResetConfirm} onClick={() => app.setShowResetConfirm(true)}>{t("Reset")}</Button> : null}
          <Button appearance="secondary" className="winbox-secondary-button winbox-dialog-button" onClick={() => app.setShowEditor(false)}>{t("Cancel")}</Button>
        </div>
      )}
    >
      <ExpandMotion visible={!!app.editorError} unmountOnExit><div className="expand-content"><MessageBar intent="error" layout="multiline"><MessageBarBody>{app.editorError}</MessageBarBody></MessageBar></div></ExpandMotion>
      {app.showResetConfirm && <MessageBar className="editor-reset-confirm" intent="warning" layout="multiline" onKeyDown={event => {
        if (event.key !== 'Escape') return
        event.stopPropagation()
        app.setShowResetConfirm(false)
      }}>
        <MessageBarBody>{t("Reset to default configuration?")}
          <div className="service-settings-actions editor-reset-actions">
            <Button appearance="secondary" onClick={() => void app.confirmReset()}>{t("Reset")}</Button>
            <Button ref={cancelReset} appearance="secondary" onClick={() => app.setShowResetConfirm(false)}>{t("Cancel")}</Button>
          </div>
        </MessageBarBody>
      </MessageBar>}
      {/* Native disabled suppresses Fluent's indicator motion. The command guard
          blocks busy selections; aria-disabled preserves focus and selection. */}
      {!isMirror ? <TabList aria-label={t("Inbound type")} selectedValue={app.editingType} onTabSelect={(_, data) => {
        if (!app.showResetConfirm) void app.switchEditorTab(data.value as 'tun' | 'mixed')
      }} className="editor-tabs"><Tab id="inbound-tab-tun" aria-controls="inbound-panel" aria-disabled={app.editorBusy || app.showResetConfirm} value="tun">TUN</Tab><Tab id="inbound-tab-mixed" aria-controls="inbound-panel" aria-disabled={app.editorBusy || app.showResetConfirm} value="mixed">{t("Mixed")}</Tab></TabList> : null}
      <PageMotion key={app.editingType} visible appear={switchingTab}>
        <div className="editor-panel" role={isMirror ? undefined : 'tabpanel'} id={isMirror ? undefined : 'inbound-panel'} aria-labelledby={isMirror ? undefined : `inbound-tab-${app.editingType}`} aria-busy={app.editorBusy}>
          <Textarea disabled={app.editorBusy} textarea={{ className: 'editor-input' }} aria-label={t(isMirror ? 'Mirror URL' : 'Configuration JSON')} className="editor-textarea" value={app.editorContent} onChange={(_, data) => app.setEditorContent(data.value)} resize="none" spellCheck={false} />
        </div>
      </PageMotion>
    </ProductDialog>
  )
}

export default function SettingsPage({ showUwpModal, onOpenUwp, onCloseUwp, onOpenChangelog }: SettingsPageProps) {
  const app = useApp()
  const { language, onLanguage, t } = useLanguage()
  const proxySwitch = useId()
  const channelLocked = app.isChangingUpdateChannel || ['checking', 'updating'].includes(app.updateState) || ['checking', 'updating'].includes(app.programUpdateState)

  return <>
      <ApplicationSettings platform="Windows"
        appVersion={<div className="version-row"><span>{app.programLocalVer}</span>{app.programUpdatesEnabled && <UpdateAction kind="program" state={app.programUpdateState} progress={app.programDownloadProgress} remoteVersion={app.programRemoteVer} onCheck={() => void app.checkProgramUpdate()} onUpdate={onOpenChangelog} onRetry={() => void app.performProgramUpdate()} disabled={app.isChangingUpdateChannel || app.updateState === 'updating'} />}</div>}
        coreVersion={<div className="version-row"><span>{app.coreExists ? app.localVer : '—'}</span><UpdateAction kind="kernel" state={app.updateState} progress={app.downloadProgress} remoteVersion={app.remoteVer} onCheck={() => void app.checkUpdate()} onUpdate={() => void app.performUpdate()} onRetry={() => void app.performUpdate()} coreExists={app.coreExists} running={app.running} disabled={app.isChangingUpdateChannel || app.programUpdateState === 'updating'} /></div>}
        aboutAction={<Button appearance="secondary" size="small" className="winbox-secondary-button winbox-small-button setting-action-button" onClick={() => void Backend.BrowserOpenURL('https://github.com/Leovikii/sing-man').catch((error) => app.setErrorAlert(error instanceof Error ? error.message : String(error)))} icon={<span className="github-icon" aria-hidden="true" />} aria-label={t("GitHub repository")}>GitHub</Button>}
        aboutExtra={<>
          <SettingsSwitch label={t("Pre-release updates")} checked={app.preRelease} disabled={channelLocked} onChange={() => void app.handlePreReleaseToggle()} />
          <SettingRow label={t("Download proxy")} htmlFor={proxySwitch}>
            <div className="setting-inline mirror-controls">
              <div className={`mirror-edit ${app.mirrorEnabled ? 'mirror-edit-open' : ''}`} inert={!app.mirrorEnabled} aria-hidden={!app.mirrorEnabled}>
                <Button appearance="secondary" className="ui-icon-button" icon={<Edit16Regular />} onClick={() => void app.openEditor('mirror')} aria-label={t("Edit proxy URL")} />
              </div>
              <Switch id={proxySwitch} checked={app.mirrorEnabled} onChange={() => void app.handleMirrorToggle()} />
            </div>
          </SettingRow>
        </>}
        general={<>
          <SettingRow label={t("UWP loopback")}><Button appearance="secondary" size="small" className="winbox-secondary-button winbox-small-button setting-action-button" icon={<Edit16Regular />} onClick={onOpenUwp}>{t("Edit")}</Button></SettingRow>
          <StartupSetting />
          <SettingRow label={<span className="setting-inline">{t("Auto connect")}<Tooltip content={t("TUN and Mixed need approval")} relationship="description"><Button appearance="transparent" className="ui-icon-button" icon={<QuestionCircle16Regular />} aria-label={t("About auto connect")} /></Tooltip></span>}><SelectSetting label={t("Auto connect")} value={app.autoConnectState} options={autoConnectModes} onChange={(value) => void app.handleAutoConnectChange(value)} /></SettingRow>
          <SettingRow label={t("On close action")}><SelectSetting label={t("On close action")} value={app.closeBehavior} options={closeModes} onChange={(value) => void app.handleCloseBehaviorChange(value)} /></SettingRow>
        </>}
        appearance={{ theme: app.themeMode, scheme: app.colorScheme, language,
          onTheme: app.setThemeMode, onScheme: app.setColorScheme, onLanguage, disabled: !app.appearanceReady, error: app.appearanceError }} />
    <UwpDialog open={showUwpModal} onOpenChange={open => open ? onOpenUwp() : onCloseUwp()} />
  </>
}

export function DesktopOverrides({ ports, busy }: { ports: React.ReactNode; busy: boolean }) {
  const app = useApp()
  const { t } = useLanguage()
  return <SettingsCard title={t("Config override")} icon={<Code16Regular aria-hidden="true" />}>
    {ports}
    <SettingRow label={t("Log level")}><SettingsSelect label={t("Log level")} value={app.logLevel} values={logLevels} onChange={(value) => void app.handleLogLevelChange(value)} /></SettingRow>
    <SettingsSwitch label={t("Log output")} checked={app.logToFile} onChange={() => void app.handleLogToFileToggle()} />
    <InboundOverrideSettings state={app.inboundOverride} disabled={busy} busy={app.savingInboundOverride}
      onChange={enabled => void app.changeInboundOverride(enabled)} onEdit={() => void app.openEditor('tun')}>
      <SettingsSwitch label="IPv6" checked={app.ipv6Enabled} disabled={busy} onChange={() => void app.handleIPv6Toggle()} />
    </InboundOverrideSettings>
  </SettingsCard>
}
