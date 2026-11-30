import { useCallback, useEffect, useId, useRef, useState, type ComponentProps, type FormEvent, type ReactNode } from 'react'
import { Dropdown, Field, Input, MessageBar, MessageBarBody, Spinner } from '@fluentui/react-components'
import { Button } from './Button'
import { Code16Regular, DocumentSettings16Regular } from '@fluentui/react-icons'
import { ConfigurationContent } from './ConfigurationContent'
import { configAddress, type FrontendHost, type HostProfile, type ProfileCommand } from './host'
import { useLanguage } from './LanguageProvider'
import { ProductDialog } from './ProductDialog'
import { DropdownOption, SettingsCard } from './SettingsLayout'
import { uiText } from './text'
import './profile-configuration.css'

export type QuickConfigurationAction = 'add' | 'edit' | 'delete'
type ConfigurationAction = QuickConfigurationAction | 'preview'
type OpenConfiguration = (action: ConfigurationAction, trigger: HTMLElement | null) => void

export function formatConfigurationDate(locale: string, updated?: string | null) {
  if (!updated) return ''
  const date = updated.trim().replace(/^(\d{4}-\d{2}-\d{2}) /, '$1T')
  const time = /^\d{10}$/.test(date) ? Number(date) * 1000 : /^\d{13}$/.test(date) ? Number(date) : Date.parse(date)
  return Number.isFinite(time) ? new Intl.DateTimeFormat(locale, { dateStyle: 'short' }).format(time) : updated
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
  const id = useId()
  const [open, setOpen] = useState(false)
  useEffect(() => { if (disabled) setOpen(false) }, [disabled])
  const name = profiles.find(profile => profile.id === profileId)?.name
  if (source !== undefined) {
    return <Input className="service-profile-select" aria-label={t('Configuration URL')} readOnly value={source}
      placeholder={t('No address saved')} title={source || undefined} input={{ dir: 'ltr' }} />
  }
  return <Dropdown className="service-profile-select" aria-label={t('Profile')} aria-describedby={id}
    button={{ className: 'service-profile-select-button', children: <span id={id} className="service-profile-value" title={name}>{name ?? t('Choose a profile')}</span> }}
    expandIcon={{ className: 'service-profile-chevron' }} listbox={{ className: 'service-profile-options' }}
    value={name ?? ''} selectedOptions={name ? [profileId] : []} disabled={!profiles.length} aria-disabled={disabled || undefined}
    open={!disabled && open} onOpenChange={(_, data) => setOpen(!disabled && data.open)}
    onOptionSelect={(_, data) => { if (!disabled && data.optionValue && data.optionValue !== profileId) onProfile(data.optionValue) }}>
    {profiles.map(profile => <DropdownOption key={profile.id} value={profile.id} text={profile.name} className="service-profile-option">{profile.name}</DropdownOption>)}
  </Dropdown>
}

export function ConfigurationCard({ profiles, profileId, source, updated, running, busy, canManage = true, onSelect, onOpen }: {
  profiles: readonly HostProfile[]
  profileId: string
  source?: string
  updated: string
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
  const canDelete = selected && !running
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
    action={!remote && canManage && <Button size="small" disabled={locked} onClick={event => onOpen('add', event.currentTarget)}>{t('Add profile')}</Button>}>
    <div className="configuration-selector">
      <ProfilePicker profiles={profiles} profileId={profileId} source={source} disabled={locked} onProfile={id => void select(id)} />
      <div className="configuration-actions">
        <Button size="small" disabled={locked || (!remote && !selected)} onClick={event => onOpen('preview', event.currentTarget)}>{t('Preview')}</Button>
        {canManage && <Button size="small" disabled={locked || (!remote && !selected)} onClick={event => onOpen('edit', event.currentTarget)}>{t('Edit')}</Button>}
        {!remote && canManage && <Button size="small" disabledFocusable={locked || !canDelete}
          title={running && selected ? t('Stop sing-box to delete the selected profile') : undefined}
          onClick={event => { if (!locked && canDelete) onOpen('delete', event.currentTarget) }}>{t('Delete profile')}</Button>}
      </div>
    </div>
    {pending ? <div className="configuration-meta" role="status"><Spinner size="tiny" />{t('Switching profile…')}</div>
      : updated && <p className="configuration-meta">{t('Last updated')} {updated}</p>}
    {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
  </SettingsCard>
}

export function ConfigurationPage({ overrides, notice, ...card }: ComponentProps<typeof ConfigurationCard> & {
  overrides?: ReactNode
  notice?: ReactNode
}) {
  const { t } = useLanguage()
  return <div className="service-settings-page">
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
