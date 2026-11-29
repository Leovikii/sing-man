import { memo, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import {
  Button, Dialog, DialogBody, DialogContent, DialogSurface, DialogTitle, DialogTrigger,
  Dropdown, MessageBar, MessageBarBody, Option, Popover, PopoverSurface, PopoverTrigger,
  Radio, RadioGroup, Spinner, Switch, Tab, TabList, Tooltip, useEventCallback,
} from '@fluentui/react-components'
import { ArrowClockwise16Regular, ArrowLeft16Regular, Code16Regular, Dismiss16Regular, DocumentSettings16Regular, Edit16Regular, Settings16Regular } from '@fluentui/react-icons'
import './service-shell.css'
import { SettingsRow } from './SettingsLayout'
import { useLanguage } from './LanguageProvider'
import { BottomSheetMotion } from './motion'

export { ConfigurationContent } from './ConfigurationContent'
export { textFor } from './text'

export type SettingsTab = 'profiles' | 'logs' | 'app'
export type SettingsView = SettingsTab | 'preview' | 'edit'

export interface ConfigPortOverrideProps {
  enabled: boolean | null | undefined
  busy: boolean
  disabled: boolean
  error: string
  onChange(enabled: boolean): void
}

export const ConfigPortOverride = memo(function ConfigPortOverride({ enabled, busy, disabled, error, onChange }: ConfigPortOverrideProps) {
  const { t } = useLanguage()
  const label = t("Proxy all ports")
  return <>
    {typeof enabled === 'boolean' && <SettingsRow label={label}>
      <Switch className="port-override-switch" aria-label={label} aria-description={t('When off, use the profile’s port rules.')}
        checked={enabled} disabled={disabled} aria-disabled={busy || undefined} aria-busy={busy}
        onChange={(_, data) => { if (!busy) onChange(data.checked) }} />
    </SettingsRow>}
    {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
  </>
})

export interface ServiceControlsProps {
  running: boolean
  busy: boolean
  modePending?: boolean
  status: string
  profiles: readonly { id: string; name: string }[]
  profileId: string
  source?: string
  profileLabel?: string
  updated: string
  modes: readonly { value: string; label: string }[]
  mode: string
  modeLabel?: string
  portOverride?: ConfigPortOverrideProps
  onToggle(): void
  onRestart(): void
  onProfile(id: string): void
  onUpdate(): void
  onMode(mode: string): void
  onSettings(view: SettingsView): void
  onVisibilityChange?(open: boolean): void
  updateAvailable?: boolean
  error?: string
  permissionPending?: boolean
}

const QuickProfileCard = memo(function QuickProfileCard({ id, busy, profiles, profileId, source, profileLabel, updated, onProfile, onUpdate, goTo }: Pick<ServiceControlsProps, 'busy' | 'profiles' | 'profileId' | 'source' | 'profileLabel' | 'updated' | 'onProfile' | 'onUpdate'> & {
  id: string
  goTo(view: SettingsView): void
}) {
  const { t } = useLanguage()
  const selected = profiles.find(profile => profile.id === profileId)
  const hasSource = source === undefined ? Boolean(selected) : Boolean(source)
  return <section className="service-card" aria-labelledby={id}>
    <div className="service-card-heading">
      <h3 id={id}><DocumentSettings16Regular aria-hidden="true" />{profileLabel ?? t("Profile")}</h3>
      <div className="service-card-actions">
        <Tooltip content={t("Preview profile")} relationship="label"><Button appearance="subtle" icon={<Code16Regular />} aria-label={t("Preview profile")} disabled={!hasSource} onClick={() => goTo('preview')} /></Tooltip>
        <Tooltip content={t("Edit profiles")} relationship="label"><Button appearance="subtle" icon={<Edit16Regular />} aria-label={t("Edit profiles")} disabled={busy} onClick={() => goTo('edit')} /></Tooltip>
      </div>
    </div>
    <div className="service-profile-row">
      {source === undefined ? <Dropdown className="service-profile-select" aria-label={t("Profile")} aria-describedby={id + '-selection'}
        button={{ className: 'service-profile-select-button', children: (
          <span id={id + '-selection'} className="service-profile-value" title={selected?.name}>{selected?.name ?? t("Choose a profile")}</span>
        ) }} expandIcon={{ className: 'service-profile-chevron' }}
        value={selected?.name ?? ''} selectedOptions={selected ? [profileId] : []} disabled={busy || !profiles.length}
        onOptionSelect={(_, data) => { if (data.optionValue) onProfile(data.optionValue) }}>
        {profiles.map(profile => <Option key={profile.id} value={profile.id} text={profile.name}>{profile.name}</Option>)}
      </Dropdown> : <bdi className="service-profile-value" title={source}>{source || t('No address saved')}</bdi>}
      <Button appearance="secondary" icon={<ArrowClockwise16Regular />} aria-label={t("Update profile")}
        disabled={busy || !hasSource} onClick={onUpdate}>{t('Update')}</Button>
    </div>
    {updated && <p className="service-profile-updated">{t('Last updated')}{' '}{updated}</p>}
  </section>
})

export function ServiceControls({ running, busy, modePending = false, status, profiles, profileId, source, profileLabel, updated, modes, mode, modeLabel, portOverride, onToggle, onRestart, onProfile, onUpdate, onMode, onSettings, onVisibilityChange, updateAvailable, error, permissionPending }: ServiceControlsProps) {
  const { t } = useLanguage()
  const titleId = useId()
  const statusId = useId()
  const [narrow, setNarrow] = useState(() => window.matchMedia('(max-width: 640px)').matches)
  const [open, setOpen] = useState(false)
  const gear = useRef<HTMLButtonElement>(null)
  const body = useRef<HTMLDivElement>(null)
  const focusContent = useRef(false)
  const restoreModeFocus = useRef(false)
  const restoreAfterDismiss = useRef(false)
  const restoreAfterPermission = useRef(false)
  const visible = open && !permissionPending
  useLayoutEffect(() => { onVisibilityChange?.(visible) }, [visible, onVisibilityChange])
  useEffect(() => {
    const media = window.matchMedia('(max-width: 640px)')
    const resize = () => {
      focusContent.current = Boolean(body.current?.contains(document.activeElement))
      setNarrow(media.matches)
    }
    media.addEventListener('change', resize)
    return () => media.removeEventListener('change', resize)
  }, [])
  useEffect(() => {
    if (permissionPending && open) {
      restoreAfterPermission.current = true
      setOpen(false)
    }
    if (!permissionPending && restoreAfterPermission.current) {
      restoreAfterPermission.current = false
      gear.current?.focus()
    }
  }, [permissionPending, open])
  useLayoutEffect(() => {
    if (visible && (narrow || focusContent.current)) {
      const target = body.current?.querySelector<HTMLElement>('[role="combobox"]:not(:disabled), .service-profile-row button:enabled, .service-mode-input:checked:not(:disabled)') ?? body.current
      target?.focus({ preventScroll: true })
    }
    if (!visible) restoreModeFocus.current = false
  }, [visible, narrow])
  useLayoutEffect(() => {
    if (busy || modePending || !restoreModeFocus.current) return
    restoreModeFocus.current = false
    const active = document.activeElement
    if (visible && (active === document.body || active?.matches('.service-mode-input'))) {
      body.current?.querySelector<HTMLElement>('.service-mode-input:checked')?.focus({ preventScroll: true })
    }
  }, [busy, modePending, visible])
  const selectedMode = modes.findIndex(option => option.value === mode)
  const modeOptions = useMemo(() => modes.map(option => <Radio key={option.value} className="service-mode" value={option.value}
    input={{ className: 'service-mode-input' }} label={{ className: 'service-mode-label', children: t(option.label) }}
    indicator={{ className: 'service-mode-indicator' }} />), [modes, t])
  const goTo = useEventCallback((view: SettingsView) => { setOpen(false); onSettings(view) })
  const selectProfile = useEventCallback(onProfile)
  const updateProfile = useEventCallback(onUpdate)
  const quickChangePending = modePending || Boolean(portOverride?.busy)
  const otherBusy = busy && !quickChangePending
  const trigger = (
    <Button ref={gear} appearance="subtle" className="service-tool" icon={<Settings16Regular />} aria-label={t("Service controls")}
      aria-expanded={visible} title={t("Service controls")} aria-describedby={updateAvailable ? titleId + '-update' : undefined}>
      {updateAvailable && <span className="service-update-dot" aria-hidden="true" />}
    </Button>
  )
  const settings = <Button appearance="secondary" className="service-settings-link" onClick={() => goTo('profiles')}>{t("Settings")}</Button>
  const cards = (
    <div ref={body} className="service-sheet-content" tabIndex={-1}>
      {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
      <div inert={quickChangePending}>
        <QuickProfileCard id={titleId + '-profile'} busy={otherBusy} profiles={profiles} profileId={profileId} source={source} profileLabel={profileLabel} updated={updated}
          onProfile={selectProfile} onUpdate={updateProfile} goTo={goTo} />
      </div>
      {modes.length > 0 && <section className="service-card" aria-labelledby={titleId + '-mode'}>
        {portOverride && (typeof portOverride.enabled === 'boolean' || portOverride.error) && <div className="service-port-row" inert={modePending}>
          <ConfigPortOverride {...portOverride} disabled={portOverride.disabled || otherBusy} />
        </div>}
        <div className="service-card-heading service-mode-row">
          <h3 id={titleId + '-mode'}>{modeLabel ?? t("Mode")}</h3>
          <RadioGroup layout="horizontal" className="service-modes" aria-labelledby={titleId + '-mode'} value={mode} disabled={otherBusy}
            aria-disabled={quickChangePending || undefined} aria-busy={modePending || undefined}
            data-selected={selectedMode >= 0 ? selectedMode : undefined}
            style={{ '--mode-count': modes.length, '--mode-index': selectedMode } as CSSProperties}
            onClickCapture={event => { if (quickChangePending) event.preventDefault() }}
            onKeyDownCapture={event => {
              if (quickChangePending && (event.key.startsWith('Arrow') || event.key === ' ')) event.preventDefault()
            }}
            onChange={(_, data) => {
              if (busy) return
              restoreModeFocus.current = Boolean(body.current?.contains(document.activeElement))
              onMode(data.value)
            }}>
            {modeOptions}
          </RadioGroup>
        </div>
      </section>}
    </div>
  )

  return <div className="service-tools" role="group" aria-label={t("Service controls")}>
    <div className="service-power">
      <Switch aria-label={t("sing-box service")} aria-describedby={statusId} checked={running} disabled={busy} onChange={onToggle} />
      <span id={statusId} role="status" className="service-power-status">{status}</span>
    </div>
    <Tooltip content={t("Restart")} relationship="label">
      <Button appearance="subtle" className="service-tool" icon={<ArrowClockwise16Regular />} disabled={!running || busy} onClick={onRestart} aria-label={t("Restart")} />
    </Tooltip>
    {updateAvailable && <span hidden id={titleId + '-update'}>{t('Update available')}</span>}
    {narrow ? (
      <Dialog open={visible} onOpenChange={(_, data) => {
        if (!data.open) restoreAfterDismiss.current = true
        setOpen(data.open)
      }} surfaceMotion={{
        children: (_, { children, ...motion }) => <BottomSheetMotion {...motion}>{children}</BottomSheetMotion>,
        onMotionFinish: (_, data) => {
          if (data.direction !== 'exit' || !restoreAfterDismiss.current) return
          restoreAfterDismiss.current = false
          gear.current?.focus({ preventScroll: true })
        },
      }}>
        <DialogTrigger disableButtonEnhancement>{trigger}</DialogTrigger>
        <DialogSurface className="service-sheet service-sheet-bottom" inert={!visible} backdropMotion={{ exitDuration: 167 }}>
          <DialogBody className="service-sheet-body">
            <div className="service-sheet-heading">
              <DialogTitle>{t("Service controls")}</DialogTitle>
              <div className="service-sheet-actions">
                {settings}
                <DialogTrigger action="close" disableButtonEnhancement>
                  <Button appearance="subtle" icon={<Dismiss16Regular />} aria-label={t("Close service controls")} />
                </DialogTrigger>
              </div>
            </div>
            <DialogContent className="service-sheet-dialog-content">{cards}</DialogContent>
          </DialogBody>
        </DialogSurface>
      </Dialog>
    ) : (
      <Popover open={visible} unstable_disableAutoFocus closeOnIframeFocus positioning={{ position: 'below', align: 'end', offset: 8 }}
        onOpenChange={(event, data) => {
          if (data.open) focusContent.current = event.type === 'keydown' || ('detail' in event && event.detail === 0)
          if (!data.open && event.type === 'keydown') gear.current?.focus()
          setOpen(data.open)
        }}>
        <PopoverTrigger disableButtonEnhancement>{trigger}</PopoverTrigger>
        <PopoverSurface className="service-sheet service-sheet-flyout" inert={!visible} role="dialog" aria-labelledby={titleId}>
          <div className="service-sheet-heading"><h2 id={titleId}>{t("Service controls")}</h2>{settings}</div>
          {cards}
        </PopoverSurface>
      </Popover>
    )}
  </div>
}

export function DashboardPanel({ url, active, loading, message, action }: {
  url: string | null
  active: boolean
  loading: boolean
  message: string
  action?: ReactNode
}) {
  const { t } = useLanguage()
  return <section className="service-dashboard" hidden={!active} aria-label={t("sing-box dashboard")}>
    {url ? <iframe title={t("sing-box Dashboard")} src={url} sandbox="allow-scripts allow-same-origin allow-forms allow-downloads" referrerPolicy="no-referrer" />
      : <div className="service-dashboard-state">
        {loading && <Spinner size="small" />}
        <h1>{message}</h1>
        {action}
      </div>}
  </section>
}

export function SettingsWorkspace({ view, onTab, onBack, children }: {
  view: SettingsView
  onTab(tab: SettingsTab): void
  onBack(): void
  children: ReactNode
}) {
  const { t } = useLanguage()
  const tab = view === 'edit' || view === 'preview' ? 'profiles' : view
  const panelId = useId()
  const panel = useRef<HTMLDivElement>(null)
  const previous = useRef<SettingsView | null>(null)
  useLayoutEffect(() => {
    const from = previous.current
    previous.current = view
    if (from === null || from === 'preview' || from === 'edit' || view === 'preview' || view === 'edit') {
      if (!(document.activeElement instanceof HTMLElement && document.activeElement.getAttribute('role') === 'tab')) {
        panel.current?.focus({ preventScroll: true })
      }
    }
  }, [view])
  return <section aria-label={t("Sing Man settings")} className="service-settings">
    <div className="service-settings-header">
      <Button appearance="subtle" icon={<ArrowLeft16Regular />} onClick={onBack}>{t("Back to dashboard")}</Button>
      <TabList selectedValue={tab} onTabSelect={(_, data) => {
        if (data.value === 'profiles' || data.value === 'logs' || data.value === 'app') onTab(data.value)
      }} aria-label={t("Settings sections")}>
        <Tab value="profiles" id={panelId + '-profiles'} aria-controls={panelId}>{t("Configuration")}</Tab>
        <Tab value="logs" id={panelId + '-logs'} aria-controls={panelId}>{t("Logs")}</Tab>
        <Tab value="app" id={panelId + '-app'} aria-controls={panelId}>{t("Application")}</Tab>
      </TabList>
    </div>
    <div ref={panel} tabIndex={-1} id={panelId} className="service-settings-content" role="tabpanel"
      aria-labelledby={view === 'edit' || view === 'preview' ? undefined : panelId + '-' + tab}
      aria-label={view === 'edit' ? t('Manage profiles') : view === 'preview' ? t('Profile preview') : undefined}>{children}</div>
  </section>
}
