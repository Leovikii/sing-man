import { memo, useLayoutEffect, useCallback, useEffect, useId, useRef, useState, type ComponentProps, type FormEvent, type MouseEventHandler, type ReactNode } from 'react'
import { Menu, MenuItem, MenuTrigger, MenuPopover, MenuList, Tab, TabList, Field, Input, Textarea, MessageBar, MessageBarBody, Spinner } from '@fluentui/react-components'
import { Button, IconButton } from './Button'
import { Clock16Regular, Cloud16Regular, CloudLink16Regular, Folder16Regular, MoreHorizontal16Regular, Add16Regular, ArrowClockwise16Regular, Code16Regular, Delete16Regular, DocumentSettings16Regular, Edit16Regular } from '@fluentui/react-icons'
import { configAddress, profileFailure, type FrontendHost, type HostProfile, type HostSnapshot, type ProfileCommand } from './host'
import { useLanguage } from './LanguageProvider'
import { ProductDialog } from './ProductDialog'
import { DropdownOption, Select } from './Select'
import { SettingsSelect } from './AppearanceSettings'
import { SettingsCard } from './SettingsLayout'
import './profile-configuration.css'

export type ConfigurationAction = 'add' | 'preview' | 'edit' | 'delete'
type OpenConfiguration = (action: ConfigurationAction, trigger: HTMLElement | null, target?: HostProfile) => void

export interface ProfileUpdate {
  inactive?: boolean
  activeName?: string
  pending: boolean
  failed: boolean
  onUpdate(): void
}

function PreviewButton({ disabled, onClick }: { disabled: boolean; onClick: MouseEventHandler<HTMLButtonElement> }) {
  const { t } = useLanguage()
  return <IconButton icon={<Code16Regular />} label={t('Preview configuration')} disabled={disabled} onClick={onClick} />
}

function ProfileAddButton({ disabled, onClick }: { disabled: boolean; onClick: MouseEventHandler<HTMLButtonElement> }) {
  const { t } = useLanguage()
  return <Button size="small" className="profile-action-button" icon={<Add16Regular aria-hidden="true" />}
    disabled={disabled} data-add-profile onClick={onClick}><span className="profile-action-label">{t('Add profile')}</span></Button>
}

function ProfileActions({ profile, running, busy, update, onOpen }: {
  profile: HostProfile
  running: boolean
  busy: boolean
  update: ProfileUpdate
  onOpen: OpenConfiguration
}) {
  const { t } = useLanguage()
  const group = useRef<HTMLDivElement>(null)
  const more = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const restore = useRef(false)
  const [overflow, setOverflow] = useState(false)
  const remote = profile.source === 'subscription' || profile.source === 'nodes'
  const reason = running ? t('Stop sing-box to delete the selected profile') : undefined
  useLayoutEffect(() => {
    const element = group.current!
    if (restore.current) {
      restore.current = false
      ;(more.current ?? element.querySelector<HTMLButtonElement>('button:not(:disabled)'))?.focus({ preventScroll: true })
    }
    const container = element.parentElement!
    const measure = () => {
      const size = element.querySelector('button')!.getBoundingClientRect().width
      const gap = parseFloat(getComputedStyle(element).columnGap)
      const next = container.clientWidth < (remote ? 3 : 2) * (size + gap) - gap
      if (next === overflow) return
      restore.current = element.contains(document.activeElement) || !!menu.current?.contains(document.activeElement)
      setOverflow(next)
    }
    const observer = new ResizeObserver(measure)
    observer.observe(container)
    observer.observe(element)
    measure()
    return () => observer.disconnect()
  }, [remote, overflow])
  return <div ref={group} className="profile-actions">
    {remote && <IconButton
      label={t(update.failed ? 'Retry configuration update' : 'Update profile')}
      icon={update.pending ? <Spinner size="tiny" /> : <ArrowClockwise16Regular />}
      disabled={busy && !update.pending} disabledFocusable={update.pending} aria-busy={update.pending}
      onClick={() => { if (!busy && !update.pending) update.onUpdate() }} />}
    {overflow ? <Menu>
      <MenuTrigger disableButtonEnhancement>
        <IconButton ref={more} label={t('More profile actions')} icon={<MoreHorizontal16Regular />} disabled={busy} />
      </MenuTrigger>
      <MenuPopover><MenuList ref={menu}>
        <MenuItem icon={<Edit16Regular />} disabled={busy} onClick={() => onOpen('edit', more.current, profile)}>{t('Edit profile')}</MenuItem>
        <MenuItem icon={<Delete16Regular />} disabled={busy || running} title={reason} aria-description={reason}
          onClick={() => { if (!busy && !running) onOpen('delete', more.current, profile) }}>{t('Delete profile')}</MenuItem>
      </MenuList></MenuPopover>
    </Menu> : <>
    <IconButton label={t('Edit profile')} icon={<Edit16Regular />} disabled={busy}
      onClick={event => onOpen('edit', event.currentTarget, profile)} />
    <IconButton label={t('Delete profile')} icon={<Delete16Regular />} disabled={busy} disabledFocusable={running}
      description={reason}
      onClick={event => { if (!running) onOpen('delete', event.currentTarget, profile) }} />
    </>}
  </div>
}

interface ProfilePickerProps {
  profiles: readonly HostProfile[]
  profileId: string
  disabled: boolean
  onProfile(id: string): void
}

function ProfilePicker({ profiles, profileId, disabled, onProfile }: ProfilePickerProps) {
  const { t } = useLanguage()
  const [open, setOpen] = useState(false)
  useEffect(() => { if (disabled) setOpen(false) }, [disabled])
  const name = profiles.find(profile => profile.id === profileId)?.name
  return <Select className="service-profile-select" aria-label={t('Profile')}
    value={name ?? t('Choose a profile')} selectedOptions={name ? [profileId] : []} disabled={!profiles.length} aria-disabled={disabled || undefined}
    open={!disabled && open} onOpenChange={(_, data) => setOpen(!disabled && data.open)}
    onOptionSelect={(_, data) => { if (!disabled && data.optionValue) onProfile(data.optionValue) }}>
    {profiles.map(profile => <DropdownOption key={profile.id} value={profile.id} text={profile.name}>{profile.name}</DropdownOption>)}
  </Select>
}

const sources = {
  local: { label: 'Local configuration', Icon: Folder16Regular },
  subscription: { label: 'Remote configuration', Icon: Cloud16Regular },
  nodes: { label: 'Remote nodes', Icon: CloudLink16Regular },
} as const

const ProfileTime = memo(function ProfileTime({ updatedAt }: { updatedAt: string }) {
  const { t, locale } = useLanguage()
  const element = useRef<HTMLTimeElement>(null)
  const time = Date.parse(updatedAt)
  const [now, setNow] = useState(Date.now)

  useEffect(() => {
    if (!element.current) return
    let visible = false
    let timer: number | undefined
    const refresh = () => {
      window.clearTimeout(timer)
      if (!visible || document.hidden) return
      const current = Date.now()
      setNow(current)
      const age = current - time
      const unit = age < 3_600_000 ? 60_000 : 3_600_000
      if (age >= 0 && age < 86_400_000) timer = window.setTimeout(refresh, unit - age % unit)
      else if (age < 0 && age > -86_400_000) timer = window.setTimeout(refresh, -age)
    }
    const observer = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting
      refresh()
    })
    observer.observe(element.current)
    document.addEventListener('visibilitychange', refresh)
    return () => {
      observer.disconnect()
      document.removeEventListener('visibilitychange', refresh)
      window.clearTimeout(timer)
    }
  }, [time])

  if (!Number.isFinite(time)) return null
  const date = new Date(time)
  const full = t('Last updated') + ' ' + date.toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short' })
  const pad = (n: number) => String(n).padStart(2, '0')
  const day = pad(date.getMonth() + 1) + '/' + pad(date.getDate())
  const age = now - time
  let text: string
  if (age < 0 || age >= 86_400_000) {
    text = date.getFullYear() === new Date(now).getFullYear()
      ? day + ' ' + pad(date.getHours()) + ':' + pad(date.getMinutes())
      : date.getFullYear() + '/' + day
  } else if (age < 60_000) {
    text = t('Just now')
  } else {
    const minutes = age < 3_600_000
    text = new Intl.RelativeTimeFormat(locale, { style: 'narrow' }).format(-Math.floor(age / (minutes ? 60_000 : 3_600_000)), minutes ? 'minute' : 'hour')
  }
  return <time ref={element} dateTime={updatedAt} title={full} aria-description={full}><Clock16Regular aria-hidden="true" />{text}</time>
})

export function ConfigurationCard({ inert, profiles, profileId, running, busy, canManageProfiles, onProfile, profileUpdate, onOpen, compact = false, problem }: {
  profiles: readonly HostProfile[]
  profileId: string
  running: boolean
  busy: boolean
  canManageProfiles?: boolean
  onProfile(id: string): void
  profileUpdate: ProfileUpdate
  onOpen: OpenConfiguration
  inert?: boolean
  compact?: boolean
  problem?: string
}) {
  const { t } = useLanguage()
  const selected = profiles.find(profile => profile.id === profileId)
  const source = selected && Object.hasOwn(sources, selected.source) && sources[selected.source]
  return <section inert={inert} className={compact ? 'service-card' : 'settings-card profile-card'} aria-label={t('Profile')}>
    <div className="service-card-heading">
      <div className="profile-heading">
        <h3><DocumentSettings16Regular aria-hidden="true" />{t('Profile')}</h3>
        {source && <span><source.Icon aria-hidden="true" />{t(source.label)}</span>}
        {selected?.updatedAt && <ProfileTime key={selected.updatedAt} updatedAt={selected.updatedAt} />}
      </div>
      {canManageProfiles && <ProfileAddButton disabled={busy} onClick={event => onOpen('add', event.currentTarget)} />}
    </div>
    <div className="configuration-selector">
      <div className="profile-picker">
        <ProfilePicker profiles={profiles} profileId={profileId} disabled={busy} onProfile={onProfile} />
        {selected && <PreviewButton disabled={busy} onClick={event => onOpen('preview', event.currentTarget, selected)} />}
      </div>
      {canManageProfiles && selected && <ProfileActions profile={selected} update={profileUpdate} busy={busy}
        running={running} onOpen={onOpen} />}
    </div>
    {profileUpdate.inactive && <span className="configuration-meta">{profileUpdate.activeName ? <>{t('Current profile')} <bdi>{profileUpdate.activeName}</bdi></> : t('Could not switch profile')}</span>}
    {problem && <MessageBar intent="error"><MessageBarBody>{problem}</MessageBarBody></MessageBar>}
  </section>
}

export function ConfigurationPage({ overrideSwitch, overrides, notice, lockOverrides, ...card }: ComponentProps<typeof ConfigurationCard> & {
  overrideSwitch?: ReactNode
  overrides?: ReactNode
  notice?: ReactNode
  lockOverrides: boolean
}) {
  const { t } = useLanguage()
  return <div className="service-settings-page">
    <ConfigurationCard {...card} />
    {notice}
    {(overrideSwitch || overrides) && <SettingsCard inert={lockOverrides} title={t('Config override')} icon={<Code16Regular aria-hidden="true" />} action={overrideSwitch}>
      {overrides}</SettingsCard>}
  </div>
}

interface ConfigurationRequest {
  action: ConfigurationAction
  profile?: HostProfile
  trigger: HTMLElement | null
  id: number
  open: boolean
}

export function useConfigurationDialog(profile: HostProfile | undefined) {
  const [request, setRequest] = useState<ConfigurationRequest>()
  const open: OpenConfiguration = (action, trigger, target = profile) => {
    setRequest(current => ({ action, profile: action === 'add' ? undefined : target, trigger, id: (current?.id ?? 0) + 1, open: true }))
  }
  const close = () => setRequest(current => current && current.id === request?.id ? { ...current, open: false } : current)
  return { request, open, close }
}

export function ConfigurationDialog({ request, profileId, running, read, previewDraft, onCommand, onClose, profiles, desktop }: {
  request: ConfigurationRequest
  profileId: string
  running: boolean
  read: FrontendHost['readConfiguration']
  previewDraft: FrontendHost['previewDraft']
  onCommand?: (command: ProfileCommand) => Promise<HostSnapshot>
  onClose(): void
  profiles: readonly HostProfile[]
  desktop: boolean
}) {
  const { t, locale } = useLanguage()
  const { profile, open, trigger } = request
  const action = request.action === 'preview' ? 'edit' : request.action
  const editing = action === 'edit' || action === 'add'
  const initialName = action === 'edit' ? profile?.name ?? '' : ''
  const initialAddress = action === 'edit' ? profile?.address ?? '' : ''
  const [name, setName] = useState(initialName)
  const initialSource = profile?.source ?? 'subscription'
  const [source, setSource] = useState<HostProfile['source']>(initialSource)
  const [addresses, setAddresses] = useState({ subscription: initialSource === 'subscription' ? initialAddress : '', nodes: initialSource === 'nodes' ? initialAddress : '' })
  const validSource = Object.hasOwn(sources, source)
  const address = source === 'subscription' || source === 'nodes' ? addresses[source] : ''
  const [original, setOriginal] = useState('')
  const revision = useRef<string>(undefined)
  const [local, setLocal] = useState<string>()
  const editor = useRef<HTMLTextAreaElement>(null)
  const [reading, setReading] = useState(action === 'edit' && initialSource === 'local')
  const file = useRef<HTMLInputElement>(null)
  const nameInput = useRef<HTMLInputElement>(null)
  const addressInput = useRef<HTMLInputElement>(null)
  const [error, setError] = useState('')
  const unreadable = source === 'local' && local === undefined && error === 'Could not read configuration'
  const [fieldError, setFieldError] = useState<{ field: 'name' | 'address'; message: string }>()
  const [preview, setPreview] = useState(request.action === 'preview')
  const [draft, setDraft] = useState<{ content?: string; digest?: string; error?: string }>()
  const [busy, setBusy] = useState(false)
  const writing = useRef(false)
  const requestId = useRef<string>(undefined)
  const form = useId()
  const content = source === 'local' && local !== original ? local : undefined
  const replaced = source !== initialSource || address !== initialAddress || content !== undefined
  const changed = name !== initialName || replaced
  const dirty = (action === 'edit' && source !== initialSource) || name !== initialName || (local !== undefined && local !== original) ||
    addresses.nodes !== (initialSource === 'nodes' ? initialAddress : '') ||
    addresses.subscription !== (initialSource === 'subscription' ? initialAddress : '')
  const current = profiles.find(item => item.id === profile?.id)
  const unchanged = current && current.source === profile?.source && current.address === profile.address && current.updatedAt === profile.updatedAt && current.name === profile.name
  const expectedProfile = profile && { name: profile.name, source: profile.source, address: profile.address, updatedAt: profile.updatedAt }
  const deleteTarget = unchanged && (!running || current.id !== profileId) ? current : undefined
  const canSave = validSource && changed && name.trim() !== '' && (source === 'local'
    ? (local ?? original).trim() !== '' || (initialSource === 'local' && content === undefined)
    : address.trim() !== '') && !busy && !reading && !!onCommand
  useEffect(() => {
    if (!open || !editing || !dirty || desktop) return
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = true }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [open, editing, dirty, desktop])
  const load = useCallback((signal: AbortSignal) => read(profile?.id ?? '', signal), [read, profile?.id])
  useEffect(() => {
    if (!open || action !== 'edit' || initialSource !== 'local') return
    const controller = new AbortController()
    void load(controller.signal).then(file => {
      if (controller.signal.aborted) return
      revision.current = file ? file.revision : ''
      if (file) setOriginal(file.content)
      else setError('Could not read configuration')
    }).catch(() => { if (!controller.signal.aborted) setError('Could not read configuration') })
      .finally(() => { if (!controller.signal.aborted) setReading(false) })
    return () => controller.abort()
  }, [open, action, initialSource, load])
  useEffect(() => {
    if (!open || !preview || reading || draft || unreadable) return
    const controller = new AbortController()
    const { signal } = controller
    const run = async () => {
      if (source !== 'local' && !configAddress(address.trim())) return { error: 'Enter an HTTPS address' }
      if (profile && source !== 'local' && source === initialSource && address.trim() === initialAddress) {
        return await read(profile.id, signal, true) ?? { error: 'Could not read configuration' }
      }
      return previewDraft({ source, address: address.trim(), content: source === 'local' ? local ?? original : undefined }, signal)
    }
    void run().then(value => { if (!signal.aborted) setDraft('error' in value && value.error ? { error: profileFailure(value.error) ?? 'Could not read configuration' } : value) })
      .catch(() => { if (!signal.aborted) setDraft({ error: 'Could not read configuration' }) })
    return () => controller.abort()
  }, [open, preview, reading, draft, unreadable, initialSource, initialAddress, source, address, local, original, profile, previewDraft, read])
  const perform = async (work: () => Promise<HostSnapshot>) => {
    if (writing.current) return
    writing.current = true
    setBusy(true)
    setError('')
    try { await work(); onClose() }
    catch (error) {
      const message = error instanceof Error ? error.message : 'Operation failed'
      setPreview(false)
      if (message === 'Preview changed. Preview again.') setDraft(undefined)
      setError(editing && message === 'Configuration changed on the device' ? 'Configuration changed. Reopen it.' : message)
      requestAnimationFrame(() => (source === 'local' ? editor : addressInput).current?.focus())
    }
    finally { writing.current = false; setBusy(false) }
  }
  const save = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (writing.current || !canSave) return
    if (profile && !unchanged) {
      setError('Configuration changed. Reopen it.')
      return
    }
    const nextName = name.trim()
    const nextAddress = address.trim()
    if (!nextName || [...nextName].length > 128) {
      setPreview(false)
      setFieldError({ field: 'name', message: nextName ? 'Profile name must be at most 128 characters' : 'Enter a profile name' })
      requestAnimationFrame(() => nameInput.current?.focus())
      return
    }
    if (source === 'local' && (initialSource !== 'local' || content !== undefined)) {
      try {
        const parsed: unknown = JSON.parse(content ?? '')
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed) || new Blob([content ?? '']).size > 4 * 1024 * 1024) throw new Error()
      } catch {
        setError('Choose a valid JSON configuration up to 4 MiB')
        setPreview(false)
        requestAnimationFrame(() => editor.current?.focus())
        return
      }
    }
    if (source !== 'local' && !configAddress(nextAddress)) {
      setFieldError({ field: 'address', message: 'Enter an HTTPS address' })
      setPreview(false)
      requestAnimationFrame(() => addressInput.current?.focus())
      return
    }
    setFieldError(undefined)
    if (onCommand && (action === 'add' || profile)) {
      if (action === 'add' && !requestId.current) {
        const bytes = crypto.getRandomValues(new Uint8Array(16))
        bytes[6] = (bytes[6] & 0x0f) | 0x40
        bytes[8] = (bytes[8] & 0x3f) | 0x80
        const hex = Array.from(bytes, value => value.toString(16).padStart(2, '0')).join('')
        requestId.current = [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-')
      }
      void perform(() => onCommand({ kind: 'saveProfile', expectedProfile, previewDigest: draft?.digest, id: action === 'add' ? null : profile?.id ?? null, name: nextName, address: nextAddress, requestId: requestId.current, expectedRevision: replaced ? revision.current : undefined, source, content }))
    }
  }
  const title = action === 'add' ? t('Add profile') : action === 'delete' ? t('Delete profile?')
    : t(onCommand ? 'Edit profile' : 'Preview configuration')

  return <ProductDialog open={open} onOpenChange={next => { if (!next) onClose() }}
    dirty={editing && onCommand ? dirty : undefined} busy={busy} returnFocusTo={trigger} width={editing ? 'lg' : 'md'}
    className={`configuration-dialog configuration-dialog-${action}`} closeLabel={t('Close')} lang={locale}
    title={title}
    footer={onCommand && <>
      {action === 'delete' && <Button data-initial-focus disabled={busy} onClick={onClose}>{t('Cancel')}</Button>}
      {action === 'delete'
        ? <Button appearance="primary" className="ui-destructive-button" disabled={busy || !deleteTarget} icon={busy ? <Spinner size="tiny" /> : undefined}
          onClick={() => { if (deleteTarget && expectedProfile) void perform(() => onCommand({ kind: 'removeProfile', id: deleteTarget.id, expectedProfile })) }}>{t('Delete')}</Button>
        : <Button type="submit" form={form} appearance="primary" disabled={!canSave || (preview && !draft?.content)} icon={busy ? <Spinner size="tiny" /> : undefined}>{t('Save')}</Button>}
    </>}>
    {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
    {editing && onCommand && <TabList aria-label={title} selectedValue={preview ? 'preview' : 'edit'} onTabSelect={(_, data) => {
      if (data.value === 'preview' && !unreadable) setError('')
      setPreview(data.value === 'preview')
      if (draft?.error) setDraft(undefined)
    }}>
      <Tab value="edit">{t('Edit')}</Tab>
      <Tab value="preview">{t('Preview')}</Tab>
    </TabList>}
    {preview && (!draft ? !unreadable && <Spinner label={t('Loading…')} /> : draft.error
      ? <MessageBar intent="error"><MessageBarBody>{t(draft.error)}</MessageBarBody></MessageBar>
      : <textarea className="config-code" readOnly spellCheck={false} dir="ltr" aria-label="JSON" value={draft.content} />)}
    {editing && onCommand && <form id={form} hidden={preview} className="configuration-form" onSubmit={save} noValidate>
      <Field label={t('Source')}>
        <SettingsSelect label={t('Source')} value={source} disabled={busy || reading}
          values={Object.entries(sources).map(([key, { label }]) => [key as HostProfile['source'], t(label)] as const)}
          onChange={value => { setSource(value); setDraft(undefined); setError(''); setFieldError(undefined) }} />
      </Field>
      {validSource && source !== 'local' && <div className="configuration-meta">{t(source === 'nodes' ? 'Import nodes only' : 'Download full configuration')}</div>}
      {profile && source !== initialSource && <MessageBar intent="warning"><MessageBarBody>{t('Saving replaces the configuration.')}</MessageBarBody></MessageBar>}
      <Field label={t('Name')} required validationMessage={fieldError?.field === 'name' ? t(fieldError.message) : undefined}>
        <Input ref={nameInput} disabled={busy} value={name}
          onChange={(_, data) => { setName(data.value); setFieldError(undefined); setError('') }} />
      </Field>
      {!validSource ? null : source !== 'local' ? <Field label={t('Subscription URL')} required validationMessage={fieldError?.field === 'address' ? t(fieldError.message) : undefined}>
        <Input ref={addressInput} type="url" disabled={busy}
          value={address} onChange={(_, data) => { setDraft(undefined); setAddresses({ ...addresses, [source]: data.value }); setFieldError(undefined); setError('') }} />
      </Field> : <>
        <input ref={file} type="file" accept=".json,application/json" hidden onChange={async event => {
          const chosen = event.target.files?.[0]
          event.target.value = ''
          if (!chosen) return
          setReading(true)
          try {
            if (chosen.size > 4 * 1024 * 1024) throw new Error()
            const content = await chosen.text()
            const parsed: unknown = JSON.parse(content)
            if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error()
            setDraft(undefined)
            setLocal(content)
            setFieldError(undefined)
            setName(current => current || chosen.name.replace(/\.json$/i, ''))
            setError('')
          } catch { setError('Choose a valid JSON configuration up to 4 MiB') }
          finally { setReading(false) }
        }} />
        <Button type="button" disabled={busy || reading} onClick={() => file.current?.click()}>{t('Choose JSON file')}</Button>
        <Field label="JSON" required>
          <Textarea ref={editor} rows={8} resize="vertical" spellCheck={false} disabled={busy || reading}
            value={local ?? original} onChange={(_, data) => { setDraft(undefined); setLocal(data.value); setError('') }} />
        </Field>
      </>}
    </form>}
    {action === 'delete' && <>
      {profile && <p className="configuration-delete-name"><bdi>{profile.name}</bdi></p>}
      {open && !busy && !deleteTarget && <p role="status">{t(!current ? 'Profile no longer exists' : !unchanged ? 'Configuration changed. Reopen it.' : 'Stop sing-box to delete the selected profile')}</p>}
    </>}
  </ProductDialog>
}
