import { memo, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ComponentProps, type CSSProperties, type ReactNode } from 'react'
import {
  Dialog, DialogBody, DialogContent, DialogSurface, DialogTitle, DialogTrigger,
  MessageBar, MessageBarBody, Popover, PopoverSurface, PopoverTrigger,
  Radio, RadioGroup, Spinner, Switch, Tab, TabList, Toast, ToastBody, Toaster, ToastTitle, Tooltip, useEventCallback, useToastController,
} from '@fluentui/react-components'
import { Button } from './Button'
import { ArrowClockwise16Regular, ArrowLeft16Regular, Dismiss16Regular, DocumentSettings16Regular, Settings16Regular } from '@fluentui/react-icons'
import './service-shell.css'
import { SettingsSwitch } from './SettingsLayout'
import { useLanguage } from './LanguageProvider'
import { BottomSheetMotion } from './motion'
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

export function ServiceWindow({ controls, chrome, caption, dashboard, tab, onTab, settingsNotice, settingsContent, notification, children }: {
  controls: Omit<ServiceControlsProps, 'onSettings'>
  chrome?: Omit<ComponentProps<typeof WindowTitleBar>, 'children'>
  caption?: ReactNode
  dashboard: ReactNode
  tab: SettingsTab | null
  onTab(tab: SettingsTab | null): void
  settingsNotice?: ReactNode
  settingsContent(tab: SettingsTab): ReactNode
  notification?: { message: string; intent: 'error' | 'success'; onDismiss(): void }
  children?: ReactNode
}) {
  const { t } = useLanguage()
  const updateState = controls.profileUpdate.state
  return <div className="app-shell">
    <WindowTitleBar {...chrome}><ServiceControls {...controls} onSettings={onTab} />{caption}</WindowTitleBar>
    <span className="profile-update-announcement" role="status">{updateState === 'idle' ? '' : t(updateState === 'updating' ? 'Updating...' : 'Profile updated')}</span>
    <main className="app-content" aria-label="Sing Man">
      {dashboard}
      {tab && <SettingsWorkspace view={tab} onTab={onTab} onBack={() => onTab(null)} notice={settingsNotice}>
        {settingsContent(tab)}
      </SettingsWorkspace>}
    </main>
    <ServiceNotification notification={notification} />
    {children}
  </div>
}

function ServiceNotification({ notification }: { notification?: { message: string; intent: 'error' | 'success'; onDismiss(): void } }) {
  const { t } = useLanguage()
  const toasterId = useId()
  const id = useRef<string | null>(null)
  const sequence = useRef(0)
  const { dispatchToast, updateToast, dismissToast } = useToastController(toasterId)
  const { message, intent, onDismiss } = notification ?? {}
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
    if (id.current) updateToast({ toastId: id.current, content, intent })
    else {
      id.current = toasterId + '-' + ++sequence.current
      dispatchToast(content, { toastId: id.current, intent, timeout: intent === 'error' ? -1 : 3000 })
    }
  }, [message, intent, onDismiss, toasterId, dispatchToast, updateToast, dismissToast, t])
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
  source?: string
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
  permissionPending?: boolean
}

const QuickProfileCard = memo(function QuickProfileCard({ id, running, busy, profiles, profileId, canManageProfiles, source, profileUpdate, onProfile, openConfiguration }: Pick<ServiceControlsProps, 'running' | 'busy' | 'profiles' | 'profileId' | 'canManageProfiles' | 'source' | 'profileUpdate' | 'onProfile'> & {
  id: string
  openConfiguration(action: ConfigurationAction): void
}) {
  const { t } = useLanguage()
  const selected = profiles.some(profile => profile.id === profileId)
  const hasSource = source === undefined ? selected : Boolean(source)
  const canManage = source === undefined && canManageProfiles
  const actions: ProfileAction[] = []
  if (canManage || source !== undefined) actions.push('edit')
  if (canManage) actions.push('delete')
  return <section className="service-card" aria-labelledby={id}>
    <div className="service-card-heading">
      <h3 id={id}><DocumentSettings16Regular aria-hidden="true" />{t('Profile')}</h3>
      {canManage && <ProfileAddButton disabled={busy} onClick={() => openConfiguration('add')} />}
    </div>
    <div className="service-profile-row">
      <ProfilePicker profiles={profiles} profileId={profileId} source={source} disabled={busy} onProfile={onProfile} />
      <ProfileActions actions={actions} update={profileUpdate} busy={busy} available={hasSource}
        canOpen={source !== undefined || selected} running={running} onOpen={openConfiguration} />
    </div>
  </section>
})

export function ServiceControls({ running, busy, powerBusy = busy, pendingMode, status, profiles, profileId, canManageProfiles = true, source, profileUpdate, modes, mode, modeLabel, portOverride, onToggle, onRestart, onProfile, onMode, onSettings, onConfiguration, onVisibilityChange, updateAvailable, error, permissionPending }: ServiceControlsProps) {
  const { t, locale } = useLanguage()
  const { modeLabels, modeNames, portLabels } = uiText[locale]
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
  const pendingConfiguration = useRef<ConfigurationAction>(undefined)
  const modePending = pendingMode !== undefined
  const visible = open && !permissionPending
  const sheet = useVisualViewport(visible && narrow)
  useLayoutEffect(() => { onVisibilityChange?.(visible || Boolean(pendingConfiguration.current)) }, [visible, onVisibilityChange])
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
  useEffect(() => {
    if (visible && (narrow || focusContent.current)) {
      const target = body.current?.querySelector<HTMLElement>('.service-profile-row :is(button, input:not(:placeholder-shown)):enabled:not([aria-disabled="true"])')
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
  const goTo = useEventCallback((view: SettingsTab) => { setOpen(false); onSettings(view) })
  const openConfiguration = useEventCallback((action: ConfigurationAction) => {
    pendingConfiguration.current = action
    setOpen(false)
  })
  const finishConfiguration = useEventCallback(() => {
    const action = pendingConfiguration.current
    if (!action) return false
    pendingConfiguration.current = undefined
    onConfiguration(action, gear.current)
    onVisibilityChange?.(false)
    return true
  })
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
    <Button ref={gear} appearance="subtle" className="ui-icon-button service-tool" icon={<Settings16Regular />} aria-label={t("Service controls")}
      aria-expanded={visible} title={t("Service controls")} aria-describedby={updateAvailable ? titleId + '-update' : undefined}>
      {updateAvailable && <span className="service-update-dot" aria-hidden="true" />}
    </Button>
  )
  const settings = <Button appearance="secondary" className="service-settings-link" aria-description={updateAvailable ? t('Update available') : undefined}
    onClick={() => goTo(updateAvailable ? 'app' : 'profiles')}>{t("Settings")}</Button>
  const cards = (
    <div ref={body} className="service-sheet-content" tabIndex={-1}>
      {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
      <div inert={quickChangePending}>
        <QuickProfileCard id={titleId + '-profile'} running={shownRunning}
          busy={otherBusy} profiles={profiles} profileId={profileId} canManageProfiles={canManageProfiles} source={source}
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

  return <div className="service-tools" role="group" aria-label={t("Service controls")}>
    <div className="service-power">
      {/* Closing the flyout can reset the controlled input before its change event. */}
      <Switch aria-label={t("sing-box service")} aria-describedby={statusId} checked={shownRunning} disabled={powerBusy} onClick={onToggle} />
      <span id={statusId} title={status} className="service-power-status">{status}</span>
    </div>
    <Tooltip content={t("Restart")} relationship="label">
      <Button appearance="subtle" className="ui-icon-button" icon={<ArrowClockwise16Regular />} disabled={!shownRunning || busy} onClick={onRestart} aria-label={t("Restart")} />
    </Tooltip>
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
        <DialogTrigger disableButtonEnhancement>{trigger}</DialogTrigger>
        <DialogSurface ref={sheet} className="service-sheet service-sheet-bottom" inert={!visible} backdropMotion={{ exitDuration: 167 }}>
          <DialogBody className="service-sheet-body">
            <div className="service-sheet-heading">
              <DialogTitle className="service-sheet-title">{t("Service controls")}</DialogTitle>
              <div className="service-sheet-actions">
                {settings}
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
      <Popover open={visible} unstable_disableAutoFocus closeOnIframeFocus positioning={{ position: 'below', align: 'end', offset: 8, overflowBoundaryPadding: 12 }}
        surfaceMotion={{ onMotionFinish: (_, data) => { if (data.direction === 'exit') finishConfiguration() } }}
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

const dashboardMessages: Record<DashboardStatus['state'], string> = {
  loading: 'Waiting for dashboard…',
  downloading: 'Downloading dashboard…',
  disabled: 'Dashboard disabled',
  browserOnly: 'Dashboard in browser',
  unavailable: 'Dashboard unavailable',
  ready: 'Loading dashboard…',
}

const dashboardErrors = {
  download: 'Dashboard download failed',
  api: 'Could not connect to the dashboard API',
}

export function ServiceDashboard({ panel, active, status, action, notice, tools, preservePanel = false, onRetry, onRetryDownload, onOpen, onOpenLogs, description }: {
  panel: DashboardStatus
  active: boolean
  status: ServiceStatus
  action?: ReactNode
  notice?: ReactNode
  tools?: ReactNode
  preservePanel?: boolean
  onRetry?(): void
  onRetryDownload?(): void
  onOpen?(): void
  onOpenLogs(): void
  description?: string
}) {
  const { t } = useLanguage()
  const ready = panel.state === 'ready' ? panel : null
  const transitioning = status.operation === 'starting' || status.operation === 'stopping' || status.operation === 'restarting'
  if ((preservePanel && ready) || (status.state === 'running' && !transitioning)) {
    const loading = panel.state === 'loading' || panel.state === 'downloading'
    const retryDownload = panel.state === 'unavailable' && panel.reason === 'download' && onRetryDownload
    const retry = panel.state === 'unavailable' && (retryDownload || onRetry)
    const canOpen = (panel.state === 'browserOnly' || (panel.state === 'unavailable' && panel.canOpenInBrowser)) && onOpen
    const message = panel.state === 'unavailable' && panel.reason
      ? dashboardErrors[panel.reason]
      : dashboardMessages[panel.state]
    return <DashboardPanel active={active} url={ready?.url ?? null} session={ready?.session} loading={loading} notice={notice} tools={tools}
      message={t(message)}
      description={!loading ? t('sing-box is running.') : undefined}
      action={(retry || canOpen) && <div className="service-settings-actions">
        {retry && <Button appearance="primary" onClick={retry}>{t(retryDownload ? 'Restart core and retry download' : 'Check dashboard again')}</Button>}
        {canOpen && <Button appearance={retry ? 'secondary' : 'primary'} onClick={onOpen}>{t('Open in browser')}</Button>}
      </div>} />
  }
  const content = serviceStatusContent(status)
  const detail = description ?? content.description
  const logs = content.offerLogs && <Button appearance={action ? 'secondary' : 'primary'} onClick={onOpenLogs}>{t('View logs')}</Button>
  return <DashboardPanel active={active} url={null} loading={Boolean(content.loading)} message={t(content.title)}
    description={detail && t(detail)} action={logs && action
      ? <div className="service-dashboard-error-actions">{action}{logs}</div> : logs || action} />
}

export function DashboardPanel({ url, session, active, loading, message, description, action, notice, tools }: {
  url: string | null
  session?: number
  active: boolean
  loading: boolean
  message: string
  description?: string
  action?: ReactNode
  notice?: ReactNode
  tools?: ReactNode
}) {
  const { t } = useLanguage()
  return <section className="service-dashboard" hidden={!active} aria-label={t("sing-box dashboard")}>
    {(notice || tools) && <div className="service-dashboard-chrome">
      {notice && <div className="service-inline-status">{notice}</div>}
      {tools && <div className="service-dashboard-tools">{tools}</div>}
    </div>}
    {url ? <DashboardFrame key={`${url}:${session ?? ''}`} url={url} />
      : <DashboardPlaceholder loading={loading} message={message} description={description} action={action} />}
  </section>
}

function DashboardFrame({ url }: { url: string }) {
  const { t } = useLanguage()
  const [loaded, setLoaded] = useState(false)
  return <div className="service-dashboard-frame">
    <iframe title={t("sing-box Dashboard")} src={url} aria-hidden={loaded ? undefined : true} onLoad={() => setLoaded(true)}
      sandbox="allow-scripts allow-same-origin allow-forms allow-downloads" referrerPolicy="no-referrer" />
    {!loaded && <DashboardPlaceholder loading message={t("Loading dashboard…")} />}
  </div>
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
      aria-labelledby={panelId + '-' + tab}>{children}</div>
  </section>
}
