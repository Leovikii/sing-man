import { memo, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import {
  Dialog, DialogBody, DialogContent, DialogSurface, DialogTitle, DialogTrigger,
  Menu, MenuItem, MenuList, MenuPopover, MenuTrigger, MessageBar, MessageBarBody, Popover, PopoverSurface, PopoverTrigger,
  Radio, RadioGroup, Spinner, Switch, Tab, TabList, Toast, ToastBody, Toaster, ToastTitle, useEventCallback, useToastController,
} from '@fluentui/react-components'
import { Button, IconButton } from './Button'
import { ArrowClockwise16Regular, ArrowLeft16Regular, Dismiss16Regular, DocumentSettings16Regular, MoreHorizontal16Regular, Settings16Regular } from '@fluentui/react-icons'
import './service-shell.css'
import { SettingsSwitch } from './SettingsLayout'
import { useLanguage } from './LanguageProvider'
import { BottomSheetMotion, SettingsMotion } from './motion'
import { ProfileActions, ProfileAddButton, ProfilePicker, type ConfigurationAction, type ProfileAction, type ProfileUpdate } from './ProfileConfiguration'
import { WindowTitleBar } from './WindowTitleBar'
import { useVisualViewport } from './useVisualViewport'
import type { DashboardStatus } from './host'
import { serviceStatusContent, type ServiceStatus } from './serviceStatus'
import { uiText } from './text'
import type { Mode } from './types'

export { ConfigurationContent } from './ConfigurationContent'
export { serviceStatusContent, serviceStatusLabel } from './serviceStatus'
export type { ServiceIssue, ServiceOperation, ServiceStatus } from './serviceStatus'

export type SettingsTab = 'profiles' | 'logs' | 'app'

export function ServiceWindow({ controls, caption, dashboard, tab, onTab, settingsNotice, settingsContent, notification, announceProfileUpdate, children }: {
  controls: Omit<ServiceControlsProps, 'onSettings'>
  caption?: ReactNode
  dashboard: ReactNode
  tab: SettingsTab | null
  onTab(tab: SettingsTab | null): void
  settingsNotice?: ReactNode
  settingsContent(tab: SettingsTab): ReactNode
  notification?: { message: string; intent: 'error' | 'success'; timeout?: number; onDismiss(): void }
  announceProfileUpdate?: boolean
  children?: ReactNode
}) {
  const lastTab = useRef<SettingsTab>('profiles')
  useLayoutEffect(() => { if (tab) lastTab.current = tab }, [tab])
  const visibleTab = tab ?? lastTab.current
  return <div className="app-shell">
    <WindowTitleBar><ServiceControls {...controls} onSettings={onTab} />{caption}</WindowTitleBar>
    <ProfileUpdateAnnouncement state={announceProfileUpdate ? controls.profileUpdate.state : 'idle'} running={controls.running}
      announceFailure={tab !== 'profiles' && notification?.intent !== 'error'} />
    <main className="app-content" aria-label="Sing Man">
      {dashboard}
      <SettingsMotion visible={tab !== null} unmountOnExit>
        <div className="service-settings-layer" inert={!tab} aria-hidden={!tab || undefined}>
          <SettingsWorkspace view={visibleTab} onTab={onTab} onBack={() => onTab(null)} notice={settingsNotice}>
            {settingsContent(visibleTab)}
          </SettingsWorkspace>
        </div>
      </SettingsMotion>
    </main>
    <ServiceNotification notification={notification} />
    {children}
  </div>
}

function ProfileUpdateAnnouncement({ state, running, announceFailure = false }: { state: ProfileUpdate['state']; running: boolean; announceFailure?: boolean }) {
  const { t } = useLanguage()
  const message = state === 'updating' ? 'Updating…'
    : state === 'success' ? running ? 'Configuration updated' : 'Saved. Applies on next start.'
      : state === 'failed' && announceFailure ? 'Configuration update failed.' : ''
  return <span className="profile-update-announcement" role="status">{message && t(message)}</span>
}

function ServiceNotification({ notification }: { notification?: { message: string; intent: 'error' | 'success'; timeout?: number; onDismiss(): void } }) {
  const { t } = useLanguage()
  const toasterId = useId()
  const id = useRef<string | null>(null)
  const sequence = useRef(0)
  const { dispatchToast, updateToast, dismissToast } = useToastController(toasterId)
  const { message, intent, timeout } = notification ?? {}
  const onDismiss = useEventCallback(() => notification?.onDismiss())
  useEffect(() => {
    if (!message || !intent) {
      if (id.current) dismissToast(id.current)
      id.current = null
      return
    }
    const label = intent === 'error' ? 'Dismiss error' : 'Close'
    const title = intent === 'error' ? 'Error' : 'Success'
    const content = <Toast>
      <ToastTitle action={<Button appearance="transparent" size="small" icon={<Dismiss16Regular />} onClick={onDismiss} aria-label={t(label)} />}>
        {t(title)}
      </ToastTitle>
      <ToastBody className="app-toast-body" tabIndex={0} aria-label={intent === 'error' ? t('Error details') : undefined}>{t(message)}</ToastBody>
    </Toast>
    const options = { intent, timeout: timeout ?? (intent === 'error' ? -1 : 3000),
      onStatusChange: (_, data) => {
        if (data.status === 'dismissed' && data.toastId === id.current) {
          id.current = null
          onDismiss?.()
        }
      } } satisfies Parameters<typeof dispatchToast>[1]
    if (id.current) updateToast({ toastId: id.current, content, ...options })
    else {
      id.current = toasterId + '-' + ++sequence.current
      dispatchToast(content, { toastId: id.current, ...options })
    }
  }, [message, intent, timeout, onDismiss, toasterId, dispatchToast, updateToast, dismissToast, t])
  return <Toaster toasterId={toasterId} position="bottom" limit={1} offset={{ vertical: 16 }} style={{ width: 'min(360px, calc(100vw - 32px))' }} />
}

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
    {typeof enabled === 'boolean' && <SettingsSwitch label={label} aria-description={t('When off, use the profile’s port rules.')}
        checked={enabled} disabled={disabled} aria-disabled={busy || undefined} aria-busy={busy}
        onChange={(_, data) => { if (!busy) onChange(data.checked) }} />}
    {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
  </>
})

export interface ServiceControlsProps {
  running: boolean
  busy: boolean
  powerBusy?: boolean
  pendingMode?: string
  status: string
  profiles: readonly { id: string; name: string }[]
  profileId: string
  canManageProfiles?: boolean
  profileUpdate: ProfileUpdate
  modes: readonly Mode[]
  mode: string
  modeLabel?: string
  portOverride?: ConfigPortOverrideProps
  onToggle(): void
  onRestart(): void
  onProfile(id: string): void
  onMode(mode: Mode): void
  onSettings(view: SettingsTab): void
  onConfiguration(action: ConfigurationAction, trigger: HTMLElement | null): void
  onVisibilityChange?(open: boolean): void
  updateAvailable?: boolean
  error?: string
}

const QuickProfileCard = memo(function QuickProfileCard({ id, running, busy, profiles, profileId, canManageProfiles, profileUpdate, onProfile, openConfiguration }: Pick<ServiceControlsProps, 'running' | 'busy' | 'profiles' | 'profileId' | 'canManageProfiles' | 'profileUpdate' | 'onProfile'> & {
  id: string
  openConfiguration(action: ConfigurationAction): void
}) {
  const { t } = useLanguage()
  const selected = profiles.some(profile => profile.id === profileId)
  const actions: ProfileAction[] = []
  if (canManageProfiles) actions.push('edit')
  if (canManageProfiles) actions.push('delete')
  return <section className="service-card" aria-labelledby={id}>
    <div className="service-card-heading">
      <h3 id={id}><DocumentSettings16Regular aria-hidden="true" />{t('Profile')}</h3>
      {canManageProfiles && <ProfileAddButton disabled={busy} onClick={() => openConfiguration('add')} />}
    </div>
    <div className="configuration-selector">
      <ProfilePicker profiles={profiles} profileId={profileId} disabled={busy} onProfile={onProfile} />
      <ProfileActions actions={actions} update={profileUpdate} busy={busy} available={selected}
        canOpen={selected} running={running} onOpen={openConfiguration} />
    </div>
  </section>
})

export function ServiceControls({ running, busy, powerBusy = busy, pendingMode, status, profiles, profileId, canManageProfiles = true, profileUpdate, modes, mode, modeLabel, portOverride, onToggle, onRestart, onProfile, onMode, onSettings, onConfiguration, onVisibilityChange, updateAvailable, error }: ServiceControlsProps) {
  const { t, locale } = useLanguage()
  const { modeLabels, modeNames, portLabels } = uiText[locale]
  const titleId = useId()
  const statusId = useId()
  const [narrow, setNarrow] = useState(() => window.matchMedia('(max-width: 640px)').matches)
  const [toolLayout, setToolLayout] = useState<'full' | 'no-status' | 'menu'>('full')
  const compact = toolLayout === 'menu'
  const compactLayout = useRef(compact)
  useLayoutEffect(() => { compactLayout.current = compact }, [compact])
  const tools = useRef<HTMLDivElement>(null)
  const powerSwitch = useRef<HTMLDivElement>(null)
  const powerStatus = useRef<HTMLSpanElement>(null)
  const restart = useRef<HTMLButtonElement>(null)
  const settingsButton = useRef<HTMLButtonElement>(null)
  const restoreToolFocus = useRef<'panel' | 'settings'>(null)
  const [open, setOpen] = useState(false)
  const gear = useRef<HTMLButtonElement>(null)
  const menuAnchor = useMemo(() => ({ getBoundingClientRect: () => gear.current?.getBoundingClientRect() ?? new DOMRect() }), [])
  const body = useRef<HTMLDivElement>(null)
  const focusContent = useRef(false)
  const restoreModeFocus = useRef(false)
  const restoreAfterDismiss = useRef(false)
  const pendingConfiguration = useRef<ConfigurationAction>(undefined)
  const modePending = pendingMode !== undefined
  const visible = open
  const sheet = useVisualViewport(visible && narrow)
  useLayoutEffect(() => { onVisibilityChange?.(visible || Boolean(pendingConfiguration.current)) }, [visible, onVisibilityChange])
  useLayoutEffect(() => {
    const group = tools.current
    const title = group?.closest('.winbox-titlebar')?.querySelector<HTMLElement>('.winbox-title')
    const power = powerSwitch.current?.querySelector<HTMLElement>('.fui-Switch')
    const label = powerStatus.current
    const command = restart.current
    const powerRow = powerSwitch.current
    if (!group || !title || !powerRow || !power || !label || !command) return
    const measure = () => {
      const style = getComputedStyle(group)
      const brandGap = parseFloat(getComputedStyle(title).columnGap)
      const brand = Array.from(title.children).reduce((width, child, index) => {
        if (getComputedStyle(child).position === 'absolute') return width
        return width + (index ? brandGap : 0) + Math.max(child.scrollWidth, child.getBoundingClientRect().width)
      }, 0)
      const available = group.getBoundingClientRect().width + title.getBoundingClientRect().width - brand
      const commandWidth = command.getBoundingClientRect().width
      const bare = power.getBoundingClientRect().width + 3 * (commandWidth + parseFloat(style.columnGap))
        + parseFloat(style.paddingInlineStart) + parseFloat(style.paddingInlineEnd)
      const full = bare + label.getBoundingClientRect().width + parseFloat(getComputedStyle(powerRow).columnGap)
      const next = available >= full ? 'full' : available >= bare ? 'no-status' : 'menu'
      if ((next === 'menu') !== compactLayout.current) {
        if (document.activeElement === gear.current) restoreToolFocus.current = 'panel'
        if (document.activeElement === settingsButton.current) restoreToolFocus.current = 'settings'
      }
      setToolLayout(next)
    }
    measure()
    const observer = new ResizeObserver(measure)
    for (const element of [group, title, label, power, command]) observer.observe(element)
    return () => observer.disconnect()
  }, [])
  useLayoutEffect(() => {
    if (!restoreToolFocus.current) return
    const target = !compact && restoreToolFocus.current === 'settings' ? settingsButton.current : gear.current
    restoreToolFocus.current = null
    target?.focus({ preventScroll: true })
  }, [compact])
  useEffect(() => {
    const media = window.matchMedia('(max-width: 640px)')
    const resize = () => {
      focusContent.current = Boolean(body.current?.contains(document.activeElement))
      setNarrow(media.matches)
    }
    media.addEventListener('change', resize)
    return () => {
      media.removeEventListener('change', resize)
    }
  }, [])
  useEffect(() => {
    if (visible && (narrow || focusContent.current)) {
      const target = body.current?.querySelector<HTMLElement>('.configuration-selector button:enabled:not([aria-disabled="true"])')
        ?? body.current?.querySelector<HTMLElement>('[data-add-profile]:enabled, .service-mode-input:checked:not(:disabled)') ?? body.current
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
  const shownMode = pendingMode ?? mode
  const selectedMode = modes.findIndex(value => value === shownMode)
  const hasModes = modes.length > 0
  const portControl = portOverride && (typeof portOverride.enabled === 'boolean' || portOverride.error) ? portOverride : undefined
  const modeOptions = useMemo(() => {
    const labels = { ...modeLabels, ...portLabels }
    const names: Partial<Record<Mode, string>> = modeNames
    return modes.map(value => <Radio key={value} className="service-mode" value={value}
      input={{ className: 'service-mode-input', 'aria-label': value === 'mixed' ? `${labels[value]} (${modeNames.mixed})` : names[value] }}
      label={{ className: 'service-mode-label', children: labels[value] }}
      indicator={{ className: 'service-mode-indicator' }} />)
  }, [modes, modeLabels, modeNames, portLabels])
  const openSettings = useEventCallback(() => { setOpen(false); onSettings(updateAvailable ? 'app' : 'profiles') })
  const openConfiguration = useEventCallback((action: ConfigurationAction) => {
    setOpen(false)
    // Only the modal bottom sheet needs to finish exiting before another dialog opens.
    if (narrow) pendingConfiguration.current = action
    else onConfiguration(action, gear.current)
  })
  const finishConfiguration = useEventCallback(() => {
    const action = pendingConfiguration.current
    if (!action) return false
    pendingConfiguration.current = undefined
    onConfiguration(action, gear.current)
    onVisibilityChange?.(false)
    return true
  })
  useLayoutEffect(() => {
    // Resizing can unmount the sheet before its exit callback runs.
    if (!narrow && !visible) finishConfiguration()
  }, [narrow, visible, finishConfiguration])
  const selectProfile = useEventCallback(onProfile)
  const quickChangePending = modePending || Boolean(portOverride?.busy)
  const otherBusy = busy && !quickChangePending
  const runningBeforeChange = useRef(running)
  useLayoutEffect(() => {
    // A mode or port change can briefly stop the core during its restart.
    if (!quickChangePending) runningBeforeChange.current = running
  }, [quickChangePending, running])
  const shownRunning = quickChangePending ? runningBeforeChange.current : running
  const trigger = (
    <IconButton ref={gear} appearance="subtle" className="service-tool" icon={<DocumentSettings16Regular />} label={t('Control panel')}
      aria-expanded={visible} onKeyDown={event => {
        // The trigger tooltip can consume Escape in the document capture phase.
        if (!narrow && visible && event.key === 'Escape') {
          event.preventDefault()
          setOpen(false)
        }
      }} />
  )
  const updateDescription = updateAvailable ? titleId + '-update' : undefined
  const updateDot = updateAvailable && <span className="service-update-dot" aria-hidden="true" />
  const settings = <IconButton ref={settingsButton} appearance="subtle" className="service-tool" icon={<Settings16Regular />} label={t('Settings')}
    aria-describedby={updateDescription} onClick={openSettings}>{updateDot}</IconButton>
  const more = <Menu>
    <MenuTrigger disableButtonEnhancement>
      <IconButton ref={gear} appearance="subtle" className="service-tool" icon={<MoreHorizontal16Regular />}
        label={t('More actions')} aria-describedby={updateDescription}>{updateDot}</IconButton>
    </MenuTrigger>
    <MenuPopover><MenuList>
      <MenuItem icon={<DocumentSettings16Regular />} onClick={event => {
        focusContent.current = event.detail === 0
        setOpen(true)
      }}>{t('Control panel')}</MenuItem>
      <MenuItem icon={<Settings16Regular />} onClick={openSettings} aria-describedby={updateDescription}>{t('Settings')}</MenuItem>
    </MenuList></MenuPopover>
  </Menu>
  const cards = (
    <div ref={body} className="service-sheet-content" tabIndex={-1}>
      <ProfileUpdateAnnouncement state={visible ? profileUpdate.state : 'idle'} running={running} />
      {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
      <div inert={quickChangePending}>
        <QuickProfileCard id={titleId + '-profile'} running={shownRunning}
          busy={otherBusy} profiles={profiles} profileId={profileId} canManageProfiles={canManageProfiles}
          onProfile={selectProfile} profileUpdate={profileUpdate} openConfiguration={openConfiguration} />
      </div>
      {(hasModes || portControl) && <section className="service-card" aria-labelledby={hasModes ? titleId + '-mode' : undefined}
        aria-label={hasModes ? undefined : t('Ports')}>
        {portControl && <div className="service-port-row" inert={modePending}>
          <ConfigPortOverride {...portControl} disabled={portControl.disabled || otherBusy} />
        </div>}
        {hasModes && <div className="service-card-heading service-mode-row">
          <h3 id={titleId + '-mode'}>{modeLabel ?? t("Mode")}</h3>
          <RadioGroup layout="horizontal" className="service-modes" aria-labelledby={titleId + '-mode'} value={shownMode} disabled={otherBusy}
            aria-disabled={quickChangePending || undefined} aria-busy={modePending || undefined}
            data-selected={selectedMode >= 0 ? selectedMode : undefined}
            style={{ '--mode-count': modes.length, '--mode-index': selectedMode } as CSSProperties}
            onClickCapture={event => { if (quickChangePending) event.preventDefault() }}
            onKeyDownCapture={event => {
              if (quickChangePending && (event.key.startsWith('Arrow') || event.key === ' ')) event.preventDefault()
            }}
            onChange={(_, data) => {
              const nextMode = modes.find(value => value === data.value)
              if (busy || !nextMode) return
              restoreModeFocus.current = Boolean(body.current?.contains(document.activeElement))
              onMode(nextMode)
            }}>
            {modeOptions}
          </RadioGroup>
        </div>}
      </section>}
    </div>
  )

  return <div ref={tools} className="service-tools" data-tool-layout={toolLayout} role="group" aria-label={t("Service controls")}>
    <div ref={powerSwitch} className="service-power">
      {/* Closing the flyout can reset the controlled input before its change event. */}
      <Switch aria-label={t("sing-box service")} aria-describedby={statusId} checked={shownRunning} disabled={powerBusy} onClick={onToggle} />
      <span ref={powerStatus} id={statusId} title={status} className="service-power-status">{status}</span>
    </div>
    <IconButton ref={restart} appearance="subtle" icon={<ArrowClockwise16Regular />} disabled={!shownRunning || busy} onClick={onRestart} label={t("Restart")} />
    {updateAvailable && <span hidden id={titleId + '-update'}>{t('Update available')}</span>}
    {narrow ? (
      <Dialog open={visible} onOpenChange={(_, data) => {
        if (!data.open) restoreAfterDismiss.current = true
        setOpen(data.open)
      }} surfaceMotion={{
        children: (_, { children, ...motion }) => <BottomSheetMotion {...motion}>{children}</BottomSheetMotion>,
        onMotionFinish: (_, data) => {
          if (data.direction !== 'exit' || finishConfiguration() || !restoreAfterDismiss.current) return
          restoreAfterDismiss.current = false
          gear.current?.focus({ preventScroll: true })
        },
      }}>
        {compact ? more : <DialogTrigger disableButtonEnhancement>{trigger}</DialogTrigger>}
        <DialogSurface ref={sheet} className="service-sheet service-sheet-bottom" inert={!visible} backdropMotion={{ exitDuration: 167 }}>
          <DialogBody className="service-sheet-body">
            <div className="service-sheet-heading">
              <DialogTitle className="service-sheet-title">{t('Control panel')}</DialogTitle>
              <div className="service-sheet-actions">
                <DialogTrigger action="close" disableButtonEnhancement>
                  <Button className="ui-icon-button" appearance="subtle" icon={<Dismiss16Regular />} aria-label={t("Close service controls")} />
                </DialogTrigger>
              </div>
            </div>
            <DialogContent className="service-sheet-dialog-content">{cards}</DialogContent>
          </DialogBody>
        </DialogSurface>
      </Dialog>
    ) : (
      <Popover open={visible} unstable_disableAutoFocus closeOnIframeFocus positioning={{ position: 'below', align: 'end', offset: 8, overflowBoundaryPadding: 12, target: compact ? menuAnchor : undefined }}
        surfaceMotion={visible ? undefined : null}
        onOpenChange={(event, data) => {
          if (data.open) focusContent.current = event.type === 'keydown' || ('detail' in event && event.detail === 0)
          if (!data.open && event.type === 'keydown') gear.current?.focus()
          setOpen(data.open)
        }}>
        {compact ? more : <PopoverTrigger disableButtonEnhancement>{trigger}</PopoverTrigger>}
        <PopoverSurface className="service-sheet service-sheet-flyout" inert={!visible} role="dialog" aria-labelledby={titleId}>
          <div className="service-sheet-heading"><h2 id={titleId}>{t('Control panel')}</h2></div>
          {cards}
        </PopoverSurface>
      </Popover>
    )}
    {!compact && settings}
  </div>
}

const dashboardMessages: Record<DashboardStatus['state'], string> = {
  loading: 'Waiting for dashboard',
  downloading: 'Downloading dashboard…',
  disabled: 'Dashboard disabled',
  browserOnly: 'Dashboard in browser',
  unavailable: 'Dashboard unavailable',
  ready: 'Loading dashboard…',
}

const dashboardErrors = {
  download: 'Dashboard download failed',
  api: 'Could not reach dashboard',
  timeout: 'Dashboard timed out',
  unapplied: 'The selected profile has not been applied. Update the profile first.',
  unconfigured: 'The running configuration has no supported dashboard.',
}

export function ServiceDashboard({ panel, active, status, action, notice, preservePanel = false, onRetry, onRetryDownload, onOpen, onOpenLogs, description, connect }: {
  panel: DashboardStatus
  active: boolean
  status: ServiceStatus
  action?: ReactNode
  notice?: ReactNode
  preservePanel?: boolean
  onRetry?(): void
  onRetryDownload?(): void
  onOpen?(url?: string): void
  connect?(path: string): Promise<string>
  onOpenLogs(): void
  description?: string
}) {
  const { t } = useLanguage()
  const ready = panel.state === 'ready' ? panel : null
  const lastReady = useRef<typeof ready>(null)
  useLayoutEffect(() => {
    if (ready) lastReady.current = ready
    else if (!preservePanel && (status.state === 'stopped' || panel.state === 'unavailable' || panel.state === 'disabled')) lastReady.current = null
  }, [ready, preservePanel, status.state, panel.state])
  const retained = ready ?? ((preservePanel || status.state === 'running' && (panel.state === 'loading' || panel.state === 'downloading')) ? lastReady.current : null)
  const transitioning = status.operation === 'starting' || status.operation === 'stopping' || status.operation === 'restarting'
  if ((preservePanel && retained) || (status.state === 'running' && !transitioning)) {
    const loading = panel.state === 'loading' || panel.state === 'downloading'
    const retryDownload = panel.state === 'unavailable' && panel.reason === 'download' && onRetryDownload
    const retry = panel.state === 'unavailable' && (retryDownload || onRetry)
    const canOpen = (panel.state === 'browserOnly' || (panel.state === 'unavailable' && panel.canOpenInBrowser)) && onOpen
    const message = panel.state === 'unavailable' && panel.reason
      ? dashboardErrors[panel.reason]
      : dashboardMessages[panel.state]
    return <DashboardPanel active={active} url={retained?.url ?? null} session={retained?.session} loading={loading} notice={notice}
      connect={retained?.managed ? connect : undefined}
      onOpen={retained?.canOpenInBrowser && onOpen ? () => onOpen(retained.url) : undefined}
      message={t(message)}
      action={(retry || canOpen) && <div className="service-settings-actions">
        {retry && <Button appearance="primary" onClick={retry}>{t(retryDownload ? 'Restart and retry' : 'Check again')}</Button>}
        {canOpen && <Button appearance={retry ? 'secondary' : 'primary'} onClick={() => onOpen?.(panel.state === 'browserOnly' ? panel.url : undefined)}>{t('Open in browser')}</Button>}
      </div>} />
  }
  const content = serviceStatusContent(status)
  const detail = description ?? content.description
  const logs = content.offerLogs && <Button appearance={action ? 'secondary' : 'primary'} onClick={onOpenLogs}>{t('View logs')}</Button>
  return <DashboardPanel active={active} url={null} loading={Boolean(content.loading)} message={t(content.title)}
    description={detail && t(detail)} action={logs && action
      ? <div className="service-dashboard-error-actions">{action}{logs}</div> : logs || action} />
}

export function DashboardPanel({ url, session, active, loading, message, description, action, notice, onOpen, connect }: {
  url: string | null
  session?: number
  active: boolean
  loading: boolean
  message: string
  description?: string
  action?: ReactNode
  notice?: ReactNode
  onOpen?(): void
  connect?(path: string): Promise<string>
}) {
  const { t } = useLanguage()
  const visited = useRef(false)
  useLayoutEffect(() => { if (active && url) visited.current = true }, [active, url])
  return <section className="service-dashboard" inert={!active} aria-hidden={!active || undefined} aria-label={t("sing-box dashboard")}>
    {notice && <div className="service-dashboard-chrome">
      <div className="service-inline-status">{notice}</div>
    </div>}
    {url && (active || visited.current) ? <DashboardFrame key={`${url}:${session ?? ''}`} url={url} onOpen={onOpen} connect={connect} />
      : <DashboardPlaceholder loading={loading} message={message} description={description} action={action} />}
  </section>
}

function DashboardFrame({ url, onOpen, connect }: { url: string; onOpen?(): void; connect?(path: string): Promise<string> }) {
  const { t } = useLanguage()
  const [state, setState] = useState<'loading' | 'loaded' | 'failed'>('loading')
  const [attempt, setAttempt] = useState(0)
  const [connection, setConnection] = useState<string>()
  useEffect(() => {
    if (!connect) return
    let active = true
    void connect(url).then(value => { if (active) setConnection(value) }, () => { if (active) setState('failed') })
    return () => { active = false }
  }, [attempt, connect, url])
  const source = connect ? connection : url
  const safeSource = source && dashboardFrameURL(source)
  const failed = state === 'failed' || Boolean(source && !safeSource)
  useEffect(() => {
    if (state !== 'loading') return
    const timer = window.setTimeout(() => setState('failed'), 15000)
    return () => window.clearTimeout(timer)
  }, [state, attempt])
  return <div className="service-dashboard-frame">
    {!failed && safeSource && <iframe key={attempt} title={t("sing-box Dashboard")} src={safeSource} aria-hidden={state !== 'loaded' || undefined}
      onLoad={() => setState('loaded')} onError={() => setState('failed')}
      sandbox="allow-scripts allow-same-origin allow-forms allow-downloads" referrerPolicy="no-referrer" />}
    {!failed && state === 'loading' && <DashboardPlaceholder loading message={t("Loading dashboard…")} />}
    {failed && <DashboardPlaceholder loading={false} message={t('Could not reach dashboard')} action={<div className="service-settings-actions">
      <Button appearance="primary" onClick={() => { setConnection(undefined); setAttempt(value => value + 1); setState('loading') }}>{t('Retry')}</Button>
      {onOpen && <Button onClick={onOpen}>{t('Open in browser')}</Button>}
    </div>} />}
  </div>
}

function dashboardFrameURL(source: string) {
  try {
    const url = new URL(source)
    if (['http:', 'https:'].includes(url.protocol) && url.origin !== window.location.origin && !url.username && !url.password) return url.href
  } catch {
    return undefined
  }
}

function DashboardPlaceholder({ loading, message, description, action }: {
  loading: boolean
  message: string
  description?: string
  action?: ReactNode
}) {
  return <div className="service-dashboard-state">
    <div className="service-dashboard-copy" role="status" aria-atomic="true">
      {loading && <Spinner size="small" />}
      <h1>{message}</h1>
      {description && <p>{description}</p>}
    </div>
    {action}
  </div>
}

export function ServiceStatusNotice({ title, description, intent = 'warning', action }: {
  title: string
  description?: string
  intent?: 'info' | 'warning' | 'error'
  action?: ReactNode
}) {
  const { t } = useLanguage()
  return <MessageBar intent={intent} layout="multiline"><MessageBarBody>
    <strong>{t(title)}</strong>{description && <div>{t(description)}</div>}
    {action && <div className="service-settings-actions">{action}</div>}
  </MessageBarBody></MessageBar>
}

export function SettingsWorkspace({ view: tab, onTab, onBack, notice, children }: {
  view: SettingsTab
  onTab(tab: SettingsTab): void
  onBack(): void
  notice?: ReactNode
  children: ReactNode
}) {
  const { t } = useLanguage()
  const panelId = useId()
  const panel = useRef<HTMLDivElement>(null)
  const tabs: SettingsTab[] = ['profiles', 'app', 'logs']
  const transition = useRef({ tab, direction: 0 })
  const logScroll = useRef(0)
  const direction = tab === transition.current.tab ? transition.current.direction : tabs.indexOf(tab) - tabs.indexOf(transition.current.tab)
  useLayoutEffect(() => {
    if (transition.current.tab === tab) return
    transition.current = { tab, direction }
    if (panel.current) panel.current.scrollTop = tab === 'logs' ? logScroll.current : 0
  }, [tab, direction])
  useLayoutEffect(() => {
    if (document.activeElement?.getAttribute('role') !== 'tab') panel.current?.focus({ preventScroll: true })
  }, [])
  return <section aria-label={t("Sing Man settings")} className="service-settings">
    <div className="service-settings-header">
      <Button appearance="subtle" icon={<ArrowLeft16Regular />} onClick={onBack}>{t("Back to dashboard")}</Button>
      <TabList selectedValue={tab} onTabSelect={(_, data) => {
        if (data.value === 'profiles' || data.value === 'logs' || data.value === 'app') onTab(data.value)
      }} aria-label={t("Settings sections")}>
        <Tab value="profiles" id={panelId + '-profiles'} aria-controls={panelId}>{t("Configuration")}</Tab>
        <Tab value="app" id={panelId + '-app'} aria-controls={panelId}>{t("Application")}</Tab>
        <Tab value="logs" id={panelId + '-logs'} aria-controls={panelId}>{t("Logs")}</Tab>
      </TabList>
    </div>
    {notice && <div className="service-inline-status">{notice}</div>}
    <div ref={panel} tabIndex={-1} id={panelId} className="service-settings-content" role="tabpanel"
      onScroll={event => { if (tab === 'logs') logScroll.current = event.currentTarget.scrollTop }}
      aria-labelledby={panelId + '-' + tab}>
      <div key={tab} className={direction < 0 ? 'service-page-back' : direction > 0 ? 'service-page-forward' : undefined}>{children}</div>
    </div>
  </section>
}
