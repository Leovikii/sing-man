import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import {
  Button,
  Checkbox,
  Dropdown,
  MessageBar,
  MessageBarBody,
  Option,
  ProgressBar,
  Spinner,
  SwatchPicker,
  Tab,
  TabList,
  Text,
  Textarea,
  ColorSwatch,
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
import { luminance } from 'sing-ui/theme'
import { SettingsCard, SettingsLayout, SettingsRow as SettingRow } from 'sing-ui/settings'
import { useLanguage } from 'sing-ui/language'

interface SettingsPageProps {
  showUwpModal: boolean
  onOpenUwp: () => void
  onCloseUwp: () => void
  onOpenChangelog: (kind: 'program' | 'kernel') => void
}

const settingsLabels = { about: 'About', platform: 'Platform', appVersion: 'App version', core: 'Kernel version', general: 'General', appearance: 'Appearance' }

const themeModes = [
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
  { value: 'system', label: 'System' },
]

const languageOptions = [
  { value: 'system', label: 'System' },
  { value: 'zh-Hans', label: '简体中文' },
  { value: 'en', label: 'English' },
]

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
  { value: '', label: 'Default' },
  { value: 'trace', label: 'Trace' },
  { value: 'debug', label: 'Debug' },
  { value: 'info', label: 'Info' },
  { value: 'warn', label: 'Warn' },
  { value: 'error', label: 'Error' },
  { value: 'fatal', label: 'Fatal' },
  { value: 'panic', label: 'Panic' },
]

const accentColors = [
  { name: 'Blue', value: '#0090FF' },
  { name: 'Green', value: '#30A46C' },
  { name: 'Pink', value: '#D6409F' },
  { name: 'Purple', value: '#8E4EC6' },
  { name: 'Red', value: '#E54D2E' },
]

function SelectSetting({ label, value, options, onChange, disabled = false }: { label: string; value: string; options: { value: string; label: string }[]; onChange: (value: string) => void; disabled?: boolean }) {
  const { t } = useLanguage()
  return (
                <Dropdown
                  appearance="outline"
      className="winbox-dropdown setting-select"
      size="small"
                  button={{ className: 'winbox-dropdown-button' }}
      listbox={{ className: 'winbox-dropdown-listbox' }}
      value={t(options.find((option) => option.value === value)?.label || value)}
      selectedOptions={[value]}
      onOptionSelect={(_, data) => { if (data.optionValue !== undefined) onChange(data.optionValue) }}
      disabled={disabled}
      aria-label={label}
    >
      {options.map((option) => <Option className="winbox-option" key={option.value} value={option.value} checkIcon={{ className: 'winbox-option-marker', children: <span className="winbox-selection-bar" /> }}>{t(option.label)}</Option>)}
    </Dropdown>
  )
}

function StartupSetting() {
  const app = useApp()
  const { t } = useLanguage()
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

  return <SettingRow label={t("Run at startup")}><Switch aria-label={t("Run at startup")} checked={enabled === true} disabled={busy || enabled === null} aria-busy={busy} onChange={() => void toggle()} /></SettingRow>
}

function UpdateAction({ kind, state, progress, onCheck, onUpdate, coreExists, disabled = false }: {
  kind: 'program' | 'kernel'
  state: UpdateState
  progress: number
  onCheck: () => void
  onUpdate: () => void
  coreExists?: boolean
  disabled?: boolean
}) {
  const { t } = useLanguage()
  const installMissingKernel = kind === 'kernel' && !coreExists
  const status = state === 'checking' ? 'Checking'
    : state === 'success' ? (kind === 'program' ? 'Restarting' : 'Updated')
      : state === 'latest' && !installMissingKernel ? 'Latest'
        : state === 'error' ? 'Failed' : null
  const needsUpdate = state === 'available' || installMissingKernel
  return <div className="update-control">
    {state === 'updating' ? <div className="progress-action"><span>{progress}%</span>
      <ProgressBar aria-label={t(kind === 'program' ? 'Application download' : 'Kernel download')} className="progress-action-bar" value={progress / 100} />
    </div> : <Button appearance="secondary" disabled={disabled || state === 'checking' || state === 'success'}
      onClick={needsUpdate ? onUpdate : onCheck}>{t(installMissingKernel ? 'Download' : needsUpdate ? 'Update' : 'Check')}</Button>}
    {status && <span role="status">{t(status)}</span>}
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
      width={isMirror ? 'md' : 'xl'}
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

function ThemeColorDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const app = useApp()
  const { t } = useLanguage()
  const [draft, setDraft] = useState(app.accentColor)
  useEffect(() => {
    if (open) setDraft(app.accentColor)
  }, [app.accentColor, open])
  return <ProductDialog open={open} title={t("Theme color")} closeLabel={t('Close')} onOpenChange={onOpenChange} width="md" footer={<div className="dialog-actions-right"><Button appearance="primary" className="winbox-primary-button winbox-dialog-button" onClick={() => { void app.setThemeColor(draft); onOpenChange(false) }} disabled={draft === app.accentColor}>{t("Apply")}</Button><Button appearance="secondary" className="winbox-secondary-button winbox-dialog-button" onClick={() => onOpenChange(false)}>{t("Cancel")}</Button></div>}>
    <Text weight="semibold">{t("Preset colors")}</Text>
    <SwatchPicker layout="row" shape="circular" size="medium" selectedValue={draft} onSelectionChange={(_, data) => setDraft(data.selectedValue)}>
      {accentColors.map((color) => <ColorSwatch key={color.value} value={color.value} color={color.value} aria-label={t(color.name)} />)}
    </SwatchPicker>
      <Text weight="semibold">{t("Custom color")}</Text>
      <div className="custom-color-row">
        <label className="custom-color-picker">
          <input aria-label={t("Choose custom theme color")} type="color" value={draft} onChange={(event) => setDraft(event.target.value)} />
          <span className="custom-color-preview" style={{ backgroundColor: draft, color: /^#[a-f\d]{6}$/i.test(draft) && luminance(draft) > .179 ? '#000000' : '#ffffff' }}><Edit16Regular /></span>
        </label>
        <div className="custom-color-copy">
          <code>{draft}</code>
        </div>
      </div>
  </ProductDialog>
}

export default function SettingsPage({ showUwpModal, onOpenUwp, onCloseUwp, onOpenChangelog }: SettingsPageProps) {
  const app = useApp()
  const { language, onLanguage, t } = useLanguage()
  const [showThemeModal, setShowThemeModal] = useState(false)
  const channelLocked = app.isChangingUpdateChannel || ['checking', 'updating'].includes(app.updateState) || ['checking', 'updating'].includes(app.programUpdateState)

  return <>
    <ScrollArea className="settings-scroll">
      <SettingsLayout className="settings-content" platform="Windows" labels={{
        about: t(settingsLabels.about), platform: t(settingsLabels.platform), appVersion: t(settingsLabels.appVersion),
        core: t(settingsLabels.core), general: t(settingsLabels.general), appearance: t(settingsLabels.appearance),
      }}
        appVersion={<div className="version-row"><span>{app.programLocalVer}</span>{app.programUpdatesEnabled && <UpdateAction kind="program" state={app.programUpdateState} progress={app.programDownloadProgress} onCheck={() => void app.checkProgramUpdate()} onUpdate={() => onOpenChangelog('program')} disabled={app.isChangingUpdateChannel || app.updateState === 'updating'} />}</div>}
        coreVersion={<div className="version-row"><span>{app.localVer}</span><UpdateAction kind="kernel" state={app.updateState} progress={app.downloadProgress} onCheck={() => void app.checkUpdate()} onUpdate={() => app.coreExists ? onOpenChangelog('kernel') : void app.performUpdate()} coreExists={app.coreExists} disabled={app.isChangingUpdateChannel || app.programUpdateState === 'updating'} /></div>}
        aboutAction={<Button appearance="secondary" size="small" className="winbox-secondary-button winbox-small-button setting-action-button" onClick={() => void Backend.BrowserOpenURL('https://github.com/Leovikii/sing-man').catch((error) => app.setErrorAlert(error instanceof Error ? error.message : String(error)))} icon={<span className="github-icon" aria-hidden="true" />} aria-label={t("GitHub repository")}>GitHub</Button>}
        aboutExtra={<>
          <SettingRow label={t("Pre-release updates")}><Switch aria-label={t("Pre-release updates")} checked={app.preRelease} disabled={channelLocked} onChange={() => void app.handlePreReleaseToggle()} /></SettingRow>
          <SettingRow label={t("Download proxy")}><div className="setting-inline mirror-controls"><div className={`mirror-edit ${app.mirrorEnabled ? 'mirror-edit-open' : ''}`} inert={!app.mirrorEnabled} aria-hidden={!app.mirrorEnabled}><Button appearance="secondary" size="small" className="winbox-secondary-button winbox-small-button winbox-icon-button" icon={<Edit16Regular />} onClick={() => void app.openEditor('mirror')} aria-label={t("Edit proxy URL")} /></div><Switch aria-label={t("Download proxy")} checked={app.mirrorEnabled} onChange={() => void app.handleMirrorToggle()} /></div></SettingRow>
        </>}
        general={<>
          <SettingRow label={t("UWP loopback")}><Button appearance="secondary" size="small" className="winbox-secondary-button winbox-small-button setting-action-button" icon={<Edit16Regular />} onClick={onOpenUwp}>{t("Edit")}</Button></SettingRow>
          <StartupSetting />
          <SettingRow label={<span className="setting-inline">{t("Auto connect")}<Tooltip content={t("TUN and Mixed need approval")} relationship="description"><Button appearance="transparent" size="small" icon={<QuestionCircle16Regular />} aria-label={t("About auto connect")} /></Tooltip></span>}><SelectSetting label={t("Auto connect")} value={app.autoConnectState} options={autoConnectModes} onChange={(value) => void app.handleAutoConnectChange(value)} /></SettingRow>
          <SettingRow label={t("On close action")}><SelectSetting label={t("On close action")} value={app.closeBehavior} options={closeModes} onChange={(value) => void app.handleCloseBehaviorChange(value)} /></SettingRow>
        </>}
        appearance={<>
          <SettingRow label={t("Theme")}><div className="setting-inline"><Button appearance="subtle" shape="circular" size="small" className="color-button" onClick={() => setShowThemeModal(true)} aria-label={t("Theme color")}><span className="theme-color-preview" style={{ backgroundColor: app.accentColor }} /></Button><SelectSetting label={t("Theme")} value={app.themeMode} options={themeModes} onChange={(value) => void app.setThemeMode(value)} /></div></SettingRow>
          <SettingRow label={t('Language')}><SelectSetting label={t('Language')} value={language} options={languageOptions}
            onChange={value => { if (value === 'system' || value === 'zh-Hans' || value === 'en') onLanguage(value) }} /></SettingRow>
        </>} />
    </ScrollArea>
    <UwpDialog open={showUwpModal} onOpenChange={open => open ? onOpenUwp() : onCloseUwp()} />
    <ThemeColorDialog open={showThemeModal} onOpenChange={setShowThemeModal} />
  </>
}

export function DesktopOverrides({ ports }: { ports: React.ReactNode }) {
  const app = useApp()
  const { t } = useLanguage()
  return <SettingsCard title={t("Config override")} icon={<Code16Regular aria-hidden="true" />}>
    {ports}
    <SettingRow label={t("Log level")}><SelectSetting label={t("Log level")} value={app.logLevel} options={logLevels} onChange={(value) => void app.handleLogLevelChange(value)} /></SettingRow>
    <SettingRow label={t("Log output")}><Switch aria-label={t("Log output")} checked={app.logToFile} onChange={() => void app.handleLogToFileToggle()} /></SettingRow>
    <SettingRow label="IPv6"><Switch aria-label="IPv6" checked={app.ipv6Enabled} onChange={() => void app.handleIPv6Toggle()} /></SettingRow>
    <SettingRow label={t("Inbound config")}><Button appearance="secondary" size="small" className="winbox-secondary-button winbox-small-button setting-action-button" icon={<Edit16Regular />} onClick={() => void app.openEditor('tun')}>{t("Edit")}</Button></SettingRow>
  </SettingsCard>
}
