import { Button, Dropdown, Field, Input, Option } from '@fluentui/react-components'
import { useLayoutEffect, useRef, useState } from 'react'
import { configAddress, type HostProfile, type ProfileCommand } from './host'
import type { UiText } from './text'

export function ProfileManager({ text, profiles, selected, canManage, locked, onSelect, onChange }: {
  text: UiText
  profiles: readonly HostProfile[]
  selected?: HostProfile
  canManage: boolean
  locked: boolean
  onSelect: (id: string) => void
  onChange: (command: ProfileCommand) => Promise<boolean>
}) {
  const [draft, setDraft] = useState<{ id: string | null; name: string; address: string }>()
  const [confirmRemove, setConfirmRemove] = useState(false)
  const [error, setError] = useState(false)
  const nameInput = useRef<HTMLInputElement>(null)
  const cancelRemoval = useRef<HTMLButtonElement>(null)
  const addProfile = useRef<HTMLButtonElement>(null)
  const editing = Boolean(draft)
  const address = draft && configAddress(draft.address)

  useLayoutEffect(() => {
    if (locked || document.activeElement !== document.body) return
    const target = nameInput.current ?? cancelRemoval.current ?? addProfile.current
    target?.focus({ preventScroll: true })
  }, [editing, confirmRemove, locked])

  const submit = async (command: ProfileCommand) => {
    const accepted = await onChange(command)
    setError(!accepted)
    if (accepted) { setDraft(undefined); setConfirmRemove(false) }
  }

  return <div className="profile-manager">
    {draft ? <>
      <Field label={text.profileName} required><Input ref={nameInput} value={draft.name} disabled={locked} onChange={(_, data) => setDraft({ ...draft, name: data.value })} /></Field>
      <Field label={text.source} required validationState={draft.address && !address ? 'error' : 'none'} validationMessage={draft.address && !address ? text.invalidUrl : undefined}>
        <Input type="url" value={draft.address} disabled={locked} onChange={(_, data) => setDraft({ ...draft, address: data.value })} />
      </Field>
      <div className="dialog-actions">
        <Button disabled={locked} onClick={() => { setError(false); setDraft(undefined) }}>{text.cancel}</Button>
        <Button appearance="primary" disabled={locked || !draft.name.trim() || !address} onClick={() => {
          if (address) void submit({ kind: 'saveProfile', id: draft.id, name: draft.name.trim(), address: address.href })
        }}>{text.saveProfile}</Button>
      </div>
    </> : confirmRemove && selected ? <>
      <p>{text.confirmRemoveProfile} <bdi>{selected.name}</bdi></p>
      <div className="dialog-actions">
        <Button ref={cancelRemoval} disabled={locked} onClick={() => { setError(false); setConfirmRemove(false) }}>{text.cancel}</Button>
        <Button appearance="primary" disabled={locked} onClick={() => { void submit({ kind: 'removeProfile', id: selected.id }) }}>{text.removeProfile}</Button>
      </div>
    </> : <>
      <Dropdown aria-label={text.selectProfile} value={selected?.name ?? text.missingProfile} selectedOptions={selected ? [selected.id] : []}
        disabled={locked || !profiles.length} onOptionSelect={(_, data) => { if (data.optionValue) onSelect(data.optionValue) }}>
        {profiles.map(profile => <Option key={profile.id} value={profile.id}>{profile.name}</Option>)}
      </Dropdown>
      {canManage && <div className="dialog-actions">
        <Button disabled={locked || !selected} onClick={() => setConfirmRemove(true)}>{text.removeProfile}</Button>
        <Button disabled={locked || !selected} onClick={() => {
          if (selected) setDraft({ id: selected.id, name: selected.name, address: selected.address ?? '' })
        }}>{text.editProfile}</Button>
        <Button ref={addProfile} appearance="primary" disabled={locked} onClick={() => setDraft({ id: null, name: '', address: '' })}>{text.addProfile}</Button>
      </div>}
    </>}
    {error && <p role="alert">{text.messages.operationFailed}</p>}
  </div>
}
