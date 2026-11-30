import { useCallback, useEffect, useId, useMemo, useRef, useState, type ComponentProps, type CSSProperties, type FormEvent, type MouseEventHandler, type ReactNode } from 'react'
import {
  Field, Input, Menu, MenuItem, MenuList, MenuPopover, MenuTrigger, MessageBar, MessageBarBody,
  Overflow, OverflowItem, Spinner, useEventCallback, useOverflowMenu, useOverflowVisibility,
} from '@fluentui/react-components'
import { Button, IconButton } from './Button'
import { Add16Regular, ArrowClockwise16Regular, Checkmark16Regular, Code16Regular, Delete16Regular, DocumentSettings16Regular, Edit16Regular, MoreHorizontal16Regular } from '@fluentui/react-icons'
import { ConfigurationContent } from './ConfigurationContent'
import { configAddress, type FrontendHost, type HostProfile, type ProfileCommand } from './host'
import { useLanguage } from './LanguageProvider'
import { ProductDialog } from './ProductDialog'
import { DropdownOption, Select } from './Select'
import { SettingsCard } from './SettingsLayout'
import { uiText } from './text'
import './profile-configuration.css'

export type ConfigurationAction = 'add' | 'preview' | 'edit' | 'delete'
export type ProfileAction = Exclude<ConfigurationAction, 'add'>
type OpenConfiguration = (action: ConfigurationAction, trigger: HTMLElement | null) => void

const profileActions = {
  preview: { label: 'Preview', accessibleLabel: 'Preview configuration', icon: Code16Regular, priority: 1 },
  edit: { label: 'Edit', accessibleLabel: 'Edit profile', icon: Edit16Regular, priority: 2 },
  delete: { label: 'Delete', accessibleLabel: 'Delete profile', icon: Delete16Regular, priority: 0 },
} as const

function configurationTimestamp(updated: string) {
  const date = updated.trim().replace(/^(\d{4}-\d{2}-\d{2}) /, '$1T')
  const dateOnly = /^\d{4}-\d{2}-\d{2}$/.test(date)
  const time = /^\d{10}$/.test(date) ? Number(date) * 1000 : /^\d{13}$/.test(date) ? Number(date) : Date.parse(dateOnly ? `${date}T00:00:00` : date)
  return { time, dateOnly }
}

function formatRecentUpdate(locale: string, time: number, dateOnly: boolean, now: number, justNow: string) {
  if (!Number.isFinite(time)) return ''
  const minutes = Math.max(0, Math.floor((now - time) / 60_000))
  if (!dateOnly && minutes < 1440) {
    if (minutes < 1) return justNow
    const relative = new Intl.RelativeTimeFormat(locale, { style: 'short' })
    return minutes < 60 ? relative.format(-minutes, 'minute') : relative.format(-Math.floor(minutes / 60), 'hour')
  }
  const year = new Date(time).getFullYear() === new Date(now).getFullYear() ? undefined : '2-digit'
  return new Intl.DateTimeFormat(locale, { year, month: 'numeric', day: 'numeric' }).format(time)
}

export type ProfileUpdate = { state: 'idle' | 'updating' | 'success'; timeLabel: string; updated: string; onUpdate(): Promise<void> }

export function useProfileUpdate(profile: string, updatedAt: string | null | undefined, update: () => Promise<boolean>): ProfileUpdate {
  const { locale, t } = useLanguage()
  const [feedback, setFeedback] = useState<{ profile: string; state: 'updating' | 'success' }>()
  const [now, setNow] = useState(Date.now)
  const inFlight = useRef(false)
  const { time, dateOnly } = configurationTimestamp(updatedAt ?? '')
  const dates = useMemo(() => ({
    timeLabel: formatRecentUpdate(locale, time, dateOnly, now, t('Just now')),
    updated: Number.isFinite(time)
      ? new Intl.DateTimeFormat(locale, { dateStyle: 'short', timeStyle: dateOnly ? undefined : 'short' }).format(time)
      : updatedAt ?? '',
  }), [locale, time, dateOnly, now, t, updatedAt])

  useEffect(() => {
    if (!Number.isFinite(time) || dateOnly) return
    setNow(Date.now())
    const timer = window.setInterval(() => setNow(Date.now()), 30_000)
    return () => window.clearInterval(timer)
  }, [time, dateOnly])

  useEffect(() => {
    if (feedback?.state !== 'success') return
    const timer = window.setTimeout(() => setFeedback(undefined), 2000)
    return () => window.clearTimeout(timer)
  }, [feedback])

  const onUpdate = useEventCallback(async () => {
    if (!profile || inFlight.current) return
    inFlight.current = true
    setFeedback({ profile, state: 'updating' })
    let success = false
    try { success = await update() }
    finally {
      inFlight.current = false
      setFeedback(success ? { profile, state: 'success' } : undefined)
    }
  })

  return {
    state: feedback?.profile === profile ? feedback.state : 'idle',
    ...dates,
    onUpdate,
  }
}

export function ProfileAddButton({ disabled, onClick }: { disabled: boolean; onClick: MouseEventHandler<HTMLButtonElement> }) {
  const { t } = useLanguage()
  return <Button size="small" className="profile-action-button" icon={<Add16Regular aria-hidden="true" />}
    disabled={disabled} data-add-profile onClick={onClick}><span className="profile-action-label">{t('Add profile')}</span></Button>
}

function ProfileUpdateButton({ update, busy, available }: {
  update: ProfileUpdate
  busy: boolean
  available: boolean
}) {
  const { t } = useLanguage()
  const label = t('Update profile')
  const updating = update.state === 'updating'
  const success = update.state === 'success'
  const icon = updating ? <Spinner size="tiny" aria-hidden="true" />
    : success ? <Checkmark16Regular aria-hidden="true" /> : <ArrowClockwise16Regular aria-hidden="true" />
  return <Button size="small" className="profile-action-button profile-update-button" icon={icon}
    aria-label={label} aria-description={update.updated ? `${t('Last updated')} ${update.updated}` : undefined}
    aria-busy={updating || undefined} disabled={!available || (busy && !updating)} disabledFocusable={updating}
    onClick={() => { if (available && !busy && !updating) void update.onUpdate() }}>
    <span className="profile-action-label">{updating ? t('Updating...') : success ? t('Just now') : update.timeLabel || label}</span>
  </Button>
}

interface ProfileActionsProps extends ComponentProps<typeof ProfileUpdateButton> {
  actions: readonly ProfileAction[]
  canOpen: boolean
  running: boolean
  onOpen: OpenConfiguration
}

function ProfileOverflowMenu({ actions, disabled, deleteReason, onOpen }: {
  actions: readonly ProfileAction[]
  disabled(action: ProfileAction): boolean
  deleteReason?: string
  onOpen: OpenConfiguration
}) {
  const { t } = useLanguage()
  const { itemVisibility } = useOverflowVisibility()
  const { ref, isOverflowing } = useOverflowMenu<HTMLDivElement>()
  const trigger = useRef<HTMLButtonElement>(null)
  if (!isOverflowing) return null
  const more = t('More configuration actions')
  return <div ref={ref} className="profile-command">
    <Menu hasIcons>
      <MenuTrigger disableButtonEnhancement>
        <Button ref={trigger} className="ui-icon-button" icon={<MoreHorizontal16Regular aria-hidden="true" />} aria-label={more} title={more} />
      </MenuTrigger>
      <MenuPopover><MenuList>{actions.filter(action => itemVisibility[action] === false).map(action => {
        const { label, icon: Icon } = profileActions[action]
        return <MenuItem key={action} icon={<Icon aria-hidden="true" />} disabledFocusable={disabled(action)}
          aria-description={action === 'delete' ? deleteReason : undefined}
          onClick={() => { if (!disabled(action)) onOpen(action, trigger.current) }}>{t(label)}</MenuItem>
      })}</MenuList></MenuPopover>
    </Menu>
  </div>
}

export function ProfileActions({ actions, canOpen, running, onOpen, ...buttonProps }: ProfileActionsProps) {
  const { t } = useLanguage()
  const disabled = (action: ProfileAction) => buttonProps.busy || !canOpen || (action === 'delete' && running)
  const deleteReason = running && canOpen ? t('Stop sing-box to delete the selected profile') : undefined
  return <Overflow padding={0}><div className="profile-actions" style={{ '--profile-command-count': actions.length } as CSSProperties}>
    {actions.map(action => {
      const { accessibleLabel, icon: Icon, priority } = profileActions[action]
      return <OverflowItem key={action} id={action} priority={priority}><div className="profile-command">
        <IconButton icon={<Icon aria-hidden="true" />} label={t(accessibleLabel)} description={action === 'delete' ? deleteReason : undefined}
          disabled={action !== 'delete' && disabled(action)} disabledFocusable={action === 'delete' && disabled(action)}
          onClick={event => { if (!disabled(action)) onOpen(action, event.currentTarget) }} />
      </div></OverflowItem>
    })}
    <ProfileOverflowMenu actions={actions} disabled={disabled} deleteReason={deleteReason} onOpen={onOpen} />
    <OverflowItem id="update" pinned><div className="profile-update"><ProfileUpdateButton {...buttonProps} /></div></OverflowItem>
  </div></Overflow>
}

interface ProfilePickerProps {
  profiles: readonly HostProfile[]
  profileId: string
  source?: string
  disabled: boolean
  onProfile(id: string): void
}

export function ProfilePicker({ profiles, profileId, source, disabled, onProfile }: ProfilePickerProps) {
  const { t } = useLanguage()
  const [open, setOpen] = useState(false)
  useEffect(() => { if (disabled) setOpen(false) }, [disabled])
  const name = profiles.find(profile => profile.id === profileId)?.name
  if (source !== undefined) {
    return <Input className="service-profile-source" aria-label={t('Configuration URL')} readOnly value={source}
      placeholder={t('No address saved')} title={source || undefined} input={{ dir: 'ltr' }} />
  }
  return <Select className="service-profile-select" aria-label={t('Profile')}
    value={name ?? t('Choose a profile')} selectedOptions={name ? [profileId] : []} disabled={!profiles.length} aria-disabled={disabled || undefined}
    open={!disabled && open} onOpenChange={(_, data) => setOpen(!disabled && data.open)}
    onOptionSelect={(_, data) => { if (!disabled && data.optionValue && data.optionValue !== profileId) onProfile(data.optionValue) }}>
    {profiles.map(profile => <DropdownOption key={profile.id} value={profile.id} text={profile.name}>{profile.name}</DropdownOption>)}
  </Select>
}

export function ConfigurationCard({ profiles, profileId, source, profileUpdate, running, busy, canManage = true, onSelect, onOpen }: {
  profiles: readonly HostProfile[]
  profileId: string
  source?: string
  profileUpdate: ProfileUpdate
  running: boolean
  busy: boolean
  canManage?: boolean
  onSelect(id: string): Promise<void>
  onOpen: OpenConfiguration
}) {
  const { t } = useLanguage()
  const switching = useRef(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const remote = source !== undefined
  const selected = profiles.some(profile => profile.id === profileId)
  const actions: ProfileAction[] = ['preview']
  if (canManage) actions.push('edit')
  if (!remote && canManage) actions.push('delete')
  const locked = busy || pending
  const select = async (id: string) => {
    if (locked || switching.current) return
    switching.current = true
    setError('')
    setPending(true)
    try { await onSelect(id) }
    catch (error) { setError(error instanceof Error ? error.message : 'Could not switch profile') }
    finally { switching.current = false; setPending(false) }
  }
  return <SettingsCard title={t(remote ? 'Remote configuration' : 'Profiles')} icon={<DocumentSettings16Regular aria-hidden="true" />}
    action={!remote && canManage && <ProfileAddButton disabled={locked} onClick={event => onOpen('add', event.currentTarget)} />}>
    <div className="configuration-selector">
      <ProfilePicker profiles={profiles} profileId={profileId} source={source} disabled={locked} onProfile={id => void select(id)} />
      <ProfileActions actions={actions} update={profileUpdate} busy={locked} available={remote ? Boolean(source) : selected}
        canOpen={remote || selected} running={running} onOpen={onOpen} />
    </div>
    {pending && <div className="configuration-meta" role="status"><Spinner size="tiny" />{t('Switching profile…')}</div>}
    {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
  </SettingsCard>
}

export function ConfigurationPage({ overrides, notice, inert, ...card }: ComponentProps<typeof ConfigurationCard> & {
  overrides?: ReactNode
  notice?: ReactNode
  inert?: boolean
}) {
  const { t } = useLanguage()
  return <div className="service-settings-page" inert={inert}>
    <ConfigurationCard {...card} />
    {notice}
    {overrides && <SettingsCard title={t('Config override')} icon={<Code16Regular aria-hidden="true" />}>{overrides}</SettingsCard>}
  </div>
}

interface ConfigurationRequest {
  action: ConfigurationAction
  profile?: HostProfile
  trigger: HTMLElement | null
  id: number
  open: boolean
  updated: string
}

export function useConfigurationDialog(profile: HostProfile | undefined, updated: string) {
  const [request, setRequest] = useState<ConfigurationRequest>()
  const open: OpenConfiguration = (action, trigger) => setRequest(current => ({ action, profile, updated, trigger, id: (current?.id ?? 0) + 1, open: true }))
  const close = () => setRequest(current => current && { ...current, open: false })
  return { request, open, close }
}

export function ConfigurationDialog({ request, profileId, running, source, read, onCommand, onSaveSource, onClose, acceptsHttp }: {
  request: ConfigurationRequest
  profileId: string
  running: boolean
  source?: string
  read: FrontendHost['readConfiguration']
  onCommand?: (command: ProfileCommand) => Promise<void>
  onSaveSource?: (address: string) => Promise<void>
  onClose(): void
  acceptsHttp?: boolean
}) {
  const { t, locale } = useLanguage()
  const { action, profile, open, trigger } = request
  const remote = source !== undefined
  const editing = action === 'edit' || action === 'add'
  const initialName = action === 'edit' ? profile?.name ?? '' : ''
  const initialAddress = action === 'edit' ? profile?.address ?? source ?? '' : ''
  const [name, setName] = useState(initialName)
  const [address, setAddress] = useState(initialAddress)
  const [error, setError] = useState('')
  const [confirmDiscard, setConfirmDiscard] = useState(false)
  const [busy, setBusy] = useState(false)
  const writing = useRef(false)
  const keepEditing = useRef<HTMLButtonElement>(null)
  const focusedField = useRef<HTMLElement>(null)
  const requestId = useRef<string>(undefined)
  const form = useId()
  const dirty = name !== initialName || address !== initialAddress
  const deleteTarget = !running && profile?.id === profileId ? profile : undefined
  useEffect(() => { if (confirmDiscard) keepEditing.current?.focus() }, [confirmDiscard])
  const resume = () => { setConfirmDiscard(false); focusedField.current?.focus({ preventScroll: true }) }
  const load = useCallback((signal: AbortSignal) => read(profile?.id ?? null, signal), [read, profile?.id])
  const close = () => {
    if (writing.current) return
    if (editing && dirty) setConfirmDiscard(true)
    else onClose()
  }
  const perform = async (work: () => Promise<void>) => {
    if (writing.current) return
    writing.current = true
    setBusy(true)
    setError('')
    try { await work(); onClose() }
    catch (error) { setError(error instanceof Error ? error.message : 'Operation failed') }
    finally { writing.current = false; setBusy(false) }
  }
  const save = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (confirmDiscard || writing.current) return
    const nextName = name.trim()
    const nextAddress = address.trim()
    if (!remote && (!nextName || [...nextName].length > 128)) {
      setError(nextName ? 'Profile name must be at most 128 characters' : 'Enter a profile name')
      return
    }
    let valid = Boolean(configAddress(nextAddress))
    if (acceptsHttp) {
      try { const url = new URL(nextAddress); valid = ['http:', 'https:'].includes(url.protocol) && Boolean(url.hostname) }
      catch { valid = false }
    }
    if (!valid) {
      setError(acceptsHttp ? 'Only HTTP and HTTPS URLs are supported' : 'Enter an HTTPS address')
      return
    }
    if (remote && onSaveSource) void perform(() => onSaveSource(nextAddress))
    else if (!remote && onCommand && (action === 'add' || profile)) {
      if (action === 'add') requestId.current ??= crypto.randomUUID()
      void perform(() => onCommand({ kind: 'saveProfile', id: action === 'add' ? null : profile?.id ?? null, name: nextName, address: nextAddress, requestId: requestId.current }))
    }
  }
  const title = action === 'preview' ? t('Preview') : action === 'add' ? t('Add profile') : action === 'delete' ? t('Delete profile?')
    : t(remote ? 'Edit address' : 'Edit subscription')

  return <ProductDialog open={open} onOpenChange={next => {
    if (next) return
    if (confirmDiscard) resume()
    else close()
  }} busy={busy} returnFocusTo={trigger}
    width={action === 'preview' ? 'lg' : 'md'} className={`configuration-dialog configuration-dialog-${action}`} closeLabel={t('Close')} lang={locale}
    title={(action === 'preview' || action === 'edit') && profile ? `${profile.name} · ${title}` : title}
    footer={action === 'preview' ? undefined : confirmDiscard ? <>
      <Button ref={keepEditing} onClick={resume}>{t('Keep editing')}</Button>
      <Button appearance="primary" onClick={onClose}>{t('Discard changes')}</Button>
    </> : <>
      <Button disabled={busy} onClick={close}>{t('Cancel')}</Button>
      {action === 'delete'
        ? <Button appearance="primary" className="configuration-delete" disabled={busy || !deleteTarget || !onCommand} icon={busy ? <Spinner size="tiny" /> : undefined}
          onClick={() => { if (deleteTarget && onCommand) void perform(() => onCommand({ kind: 'removeProfile', id: deleteTarget.id })) }}>{t('Delete')}</Button>
        : <Button type="submit" form={form} appearance="primary" disabled={busy || !dirty} icon={busy ? <Spinner size="tiny" /> : undefined}>{t('Save')}</Button>}
    </>}>
    {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
    {confirmDiscard && <MessageBar intent="warning"><MessageBarBody>{t('Unsaved changes')}</MessageBarBody></MessageBar>}
    {action === 'preview' && <ConfigurationContent open={open} loadConfiguration={load} profileName={profile?.name} updated={request.updated} text={uiText[locale]} />}
    {editing && <form id={form} className="configuration-form" onFocus={event => { focusedField.current = event.target }} onSubmit={save} noValidate>
      {!remote && <Field label={t('Name')} required><Input disabled={busy} readOnly={confirmDiscard} value={name} onChange={(_, data) => { setName(data.value); setError('') }} /></Field>}
      <Field label={t(remote ? 'Configuration URL' : 'Subscription URL')} required><Input type="url" disabled={busy} readOnly={confirmDiscard}
        value={address} onChange={(_, data) => { setAddress(data.value); setError('') }} /></Field>
    </form>}
    {action === 'delete' && <>
      {profile && <p className="configuration-delete-name"><bdi>{profile.name}</bdi></p>}
      {open && !busy && !deleteTarget && <p role="status">{t(running ? 'Stop sing-box to delete the selected profile' : 'The active profile changed. Try again.')}</p>}
    </>}
  </ProductDialog>
}
