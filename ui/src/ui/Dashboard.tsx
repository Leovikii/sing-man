import { Button, Dropdown, Field, Input, Option, Radio, RadioGroup, Spinner, Tooltip } from '@fluentui/react-components'
import {
  ArrowDownload16Regular, ArrowExpand16Regular, ArrowSync16Regular, ChevronDown16Regular, Code16Regular, DocumentSettings16Regular,
  DocumentText16Regular, Edit16Regular, Globe16Regular, Options16Regular, Play16Regular, PlugConnected16Regular,
  PlugDisconnected16Regular, Server24Regular, Shield16Regular, Stop16Regular, Warning16Regular,
} from '@fluentui/react-icons'
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useNativeMica } from './AppearanceProvider'
import { catppuccinStopStyle } from './catppuccin'
import { ConfigurationContent } from './ConfigurationContent'
import { configAddress, type FrontendHost, type HostProfile, type ProfileCommand } from './host'
import { ProfileManager } from './ProfileManager'
import { ProductDialog } from './ProductDialog'
import { desktopModes, portModes, statusLabel, textFor } from './text'
import { brandButtonStyle } from './theme'
import type { AppearanceVariant, DashboardModel, Host, Locale, Operation } from './types'
import './profile-card.css'

const SpeedChart = lazy(() => import('./SpeedChart').then(module => ({ default: module.SpeedChart })))
type DialogName = 'source' | 'profiles' | 'logs' | 'config'
const desktopModeColors = { proxy: '#10b981', tun: '#3b82f6', mixed: '#d946ef' }

interface DashboardProps {
  host: Host
  language: Locale
  dark: boolean
  model: DashboardModel
  loadConfiguration: (signal: AbortSignal) => ReturnType<FrontendHost['readConfiguration']>
  profiles: readonly HostProfile[]
  canRestore: boolean
  canOpenDashboard: boolean
  canManageProfiles: boolean
  onOperate: (operation: Operation) => void
  onProfile: (profile: string) => void
  onSaveSource?: (address: string) => Promise<boolean>
  onProfileChange?: (command: ProfileCommand) => Promise<boolean>
  onManageProfiles?: () => void
  onExpandLogs?: () => void
  onInstallCore?: () => void
  appearance?: AppearanceVariant
  busy?: boolean
}

function formatSpeed(speed: number) {
  if (speed < 1024) return `${speed} B/s`
  const kB = speed / 1024
  return kB < 1024 ? `${kB.toFixed(1)} KB/s` : `${(kB / 1024).toFixed(1)} MB/s`
}

export function Dashboard({ host, language, dark, model, loadConfiguration, profiles, canRestore, canOpenDashboard, canManageProfiles, onOperate, onProfile, onSaveSource, onProfileChange, onManageProfiles, onExpandLogs, onInstallCore, appearance = host === 'desktop' ? 'desktop' : 'webui', busy = false }: DashboardProps) {
  const web = host === 'web'
  const nativeMica = useNativeMica()
  const text = textFor(host, language)
  const running = model.status === 'running'
  const retry = model.status === 'unavailable' || model.status === 'recoveryFailed'
  const lockedStatus = model.status === 'unavailable' || model.status === 'loading' || model.status === 'recovering'
  const pending = model.pending
  const locked = busy || Boolean(pending) || lockedStatus
  const canStart = model.status !== 'coreMissing' && model.status !== 'configMissing'
  const install = model.status === 'coreMissing' ? onInstallCore : undefined
  const options = web
    ? portModes.map(value => ({ value, label: text.portLabels[value] }))
    : desktopModes.map(value => ({ value, label: text.modeLabels[value] }))
  const selected = pending?.kind === 'mode' ? pending.value ?? model.mode : model.mode
  const lastSample = model.traffic.at(-1)
  const logText = model.logs.join('\n') || text.emptyLogs
  const [dialog, setDialog] = useState<DialogName | null>(null)
  const [draft, setDraft] = useState('')
  const [addressError, setAddressError] = useState<'invalid' | 'failed' | null>(null)
  const [confirmRestore, setConfirmRestore] = useState(false)
  const logRef = useRef<HTMLPreElement>(null)
  const modeRef = useRef<HTMLDivElement>(null)
  const restoreModeFocus = useRef(false)
  const warning = retry || model.status === 'coreMissing' || model.status === 'configMissing' || model.status === 'permissionRequired'
  const statusTone = pending || warning ? 'warning' : running ? (web ? 'tun' : model.mode) : model.status === 'standby' ? 'standby' : model.status === 'error' ? 'error' : 'offline'
  const buttonStyle = useMemo(() => {
    if (appearance === 'desktop') {
      const accent = model.mode in desktopModeColors ? desktopModeColors[model.mode as keyof typeof desktopModeColors] : desktopModeColors.tun
      return brandButtonStyle(running ? '#d13438' : accent, dark)
    }
    return running ? catppuccinStopStyle(dark, nativeMica) : undefined
  }, [appearance, running, dark, nativeMica, model.mode])
  const address = configAddress(model.source)
  const sourceLabel = address ? address.host + address.pathname : text.missingSource
  const selectedProfile = profiles.find(profile => profile.id === model.profile)
  const profileLabel = selectedProfile?.name ?? text.missingProfile
  const manageProfiles = onManageProfiles ?? (() => setDialog('profiles'))

  useEffect(() => {
    const log = logRef.current
    if (log) log.scrollTop = log.scrollHeight
  }, [logText])

  useEffect(() => {
    if (locked || !restoreModeFocus.current) return
    restoreModeFocus.current = false
    if (document.activeElement === document.body) modeRef.current?.querySelector<HTMLInputElement>('input:checked')?.focus({ preventScroll: true })
  }, [locked, selected])

  const openSource = () => {
    setDraft(model.source)
    setAddressError(null)
    setConfirmRestore(false)
    setDialog('source')
  }

  const saveSource = async () => {
    const address = configAddress(draft)
    if (!address) {
      setAddressError('invalid')
      return
    }
    if (await onSaveSource?.(address.href)) setDialog(null)
    else setAddressError('failed')
  }

  const profilePicker = (compact: boolean) => web ? (
    <Tooltip content={sourceLabel} relationship="description">
      <Button appearance="outline" size="small" className={`profile-source ${compact ? 'profile-compact' : ''}`} icon={<ChevronDown16Regular />} iconPosition="after"
        aria-label={text.selectProfile} onClick={openSource} disabled={locked}>
        <span className="ellipsis">{sourceLabel}</span>
      </Button>
    </Tooltip>
  ) : (
    <Dropdown className={`profile-dropdown ${compact ? 'profile-compact' : ''}`}
      button={{ className: 'profile-dropdown-button', children: <span className="ellipsis" title={profileLabel}>{profileLabel}</span> }} listbox={{ className: 'profile-listbox' }}
      appearance="outline" size="small" aria-label={text.selectProfile} value={profileLabel} selectedOptions={selectedProfile ? [selectedProfile.id] : []} disabled={locked || !profiles.length}
      onOptionSelect={(_, data) => { if (data.optionValue) onProfile(data.optionValue) }}>
      {profiles.map(profile => <Option key={profile.id} value={profile.id} checkIcon={{ children: <span className="selection-bar" /> }}>{profile.name}</Option>)}
    </Dropdown>
  )

  return (
    <>
      <div className={`dashboard-page ${running ? 'dashboard-running' : ''}`} data-appearance={appearance}>
        <section className={`dashboard-card status-card ${running ? 'status-card-running' : 'status-card-idle'}`} aria-label={text.serviceStatus}>
          <div className="card-heading">
            <div className="status-label" data-tone={statusTone} role="status">
              <span className={`status-led ${running || pending ? 'status-led-active' : ''}`} aria-hidden="true">
                {pending || model.status === 'loading' || model.status === 'recovering' ? <ArrowSync16Regular className="status-led-icon status-led-spin" /> : model.status === 'error' || warning ? <Warning16Regular className="status-led-icon" /> : running ? <PlugConnected16Regular className="status-led-icon" /> : <PlugDisconnected16Regular className="status-led-icon" />}
              </span>
              <span>{statusLabel(text, host, model.status, model.mode, pending)}</span>
            </div>
            {running && !pending && lastSample && <div className="speed-readout">
              <span>↑&nbsp; {formatSpeed(lastSample.up)}</span><span>↓&nbsp; {formatSpeed(lastSample.down)}</span>
            </div>}
            {!running && web && model.coreVersion && <small className="secondary-text">sing-box {model.coreVersion}</small>}
          </div>
          {running && model.traffic.length > 0 && <div className="status-chart-wrap">
            <Suspense fallback={null}><SpeedChart history={model.traffic} dark={dark} catppuccin={appearance === 'webui' && !nativeMica} labels={text.traffic} /></Suspense>
          </div>}
        </section>

        <section className={`dashboard-card profile-card ${running ? 'profile-card-collapsed' : ''}`} aria-label={text.profile}>
          {!web && !profiles.length ? <div className="profile-empty">
            <Server24Regular aria-hidden="true" />
            <strong>{text.emptyProfiles}</strong>
            {canManageProfiles && <Button appearance="secondary" size="small" disabled={locked} onClick={manageProfiles}>{text.addProfile}</Button>}
          </div> : <>
          <div className="card-heading">
            <h2 className="section-title"><DocumentSettings16Regular aria-hidden="true" /><span className="ellipsis">{text.profile}</span></h2>
            <div className="profile-heading-actions">
              <Tooltip content={text.previewConfig} relationship="label">
                <Button appearance="secondary" size="small" className="icon-button" icon={<Code16Regular />}
                  aria-label={text.previewConfig} onClick={() => setDialog('config')} />
              </Tooltip>
              {running ? profilePicker(true) : <Tooltip content={text.manageProfile} relationship="label">
                <Button appearance="secondary" size="small" className="icon-button" icon={<Edit16Regular />} aria-label={text.manageProfile} disabled={locked}
                  onClick={web ? openSource : manageProfiles} />
              </Tooltip>}
            </div>
          </div>
          <div className="profile-controls" inert={running} aria-hidden={running}>
            {profilePicker(false)}
            <Tooltip content={text.refresh} relationship="description">
              <Button appearance="secondary" size="small" className="small-button" icon={pending?.kind === 'update' ? <Spinner size="tiny" /> : <ArrowSync16Regular />}
                aria-label={text.refresh} disabled={locked || (web ? !address : !selectedProfile)} onClick={() => onOperate({ kind: 'update' })}><span className="ellipsis">{model.updated || text.noUpdate}</span></Button>
            </Tooltip>
          </div>
          </>}
        </section>

        <section className="dashboard-card controls-card" aria-label={text.mode}>
          <div className="mode-row">
            <h2 className="section-title"><Options16Regular aria-hidden="true" />{text.mode}</h2>
            <RadioGroup ref={modeRef} layout="horizontal" className="mode-selector" data-selected={selected}
              value={selected} aria-label={text.modeChoice} disabled={locked} aria-busy={Boolean(pending)}
              onChange={(_, data) => {
                const option = options.find(item => item.value === data.value)
                if (!option) return
                restoreModeFocus.current = modeRef.current?.contains(document.activeElement) ?? false
                onOperate({ kind: 'mode', value: option.value })
              }}>
              {options.map(option => <Radio key={option.value} className="mode-option" value={option.value} label={{ children: option.label, className: 'mode-label' }}
                indicator={{ className: 'mode-radio-indicator' }} />)}
            </RadioGroup>
          </div>
          <div className={`control-actions ${running ? 'control-actions-running' : ''}`}>
            <div className="control-side" inert={!running} aria-hidden={!running}><Button appearance="secondary" className="control-button" icon={<Globe16Regular />} disabled={locked || !canOpenDashboard} onClick={() => onOperate({ kind: 'dashboard' })}>{text.dashboard}</Button></div>
            <Button appearance="primary" className="control-button service-button" style={buttonStyle} disabled={busy || Boolean(pending) || (!install && !retry && (lockedStatus || !canStart))}
              icon={pending ? <Spinner size="tiny" /> : install ? <ArrowDownload16Regular /> : retry ? <ArrowSync16Regular /> : running ? <Stop16Regular /> : !web && model.mode !== 'proxy' ? <Shield16Regular /> : <Play16Regular />}
              onClick={install ?? (() => onOperate({ kind: retry ? 'retry' : running ? 'stop' : 'start' }))}>
              {install ? text.installCore : pending?.kind === 'start' || pending?.kind === 'stop' ? text.operation[pending.kind].replace('…', '') : retry ? text.retry : running ? text.stop : text.start}
            </Button>
            <div className="control-side" inert={!running} aria-hidden={!running}><Button appearance="secondary" className="control-button" icon={pending?.kind === 'restart' ? <Spinner size="tiny" /> : <ArrowSync16Regular />}
              disabled={locked} onClick={() => onOperate({ kind: 'restart' })}>{text.restart}</Button></div>
          </div>
        </section>

        <section className="dashboard-card logs-card" aria-label={text.logs}>
          <div className="card-heading logs-heading">
            <h2 className="section-title"><DocumentText16Regular aria-hidden="true" />{text.logs}</h2>
            <Tooltip content={text.expandLogs} relationship="label"><Button appearance="secondary" size="small" className="icon-button" icon={<ArrowExpand16Regular />}
              aria-label={text.expandLogs} onClick={onExpandLogs ?? (() => setDialog('logs'))} /></Tooltip>
          </div>
          <pre className="inline-log" ref={logRef} tabIndex={0} aria-label={text.logs}>{logText}</pre>
        </section>
      </div>

      <ProductDialog open={dialog === 'source'} onOpenChange={open => { if (!open) setDialog(null) }} lang={language} closeLabel={text.close} title={text.profile}
        busy={pending?.kind === 'saveSource'}
        footer={<div className="dialog-actions">
          {confirmRestore ? <>
            <Button appearance="secondary" onClick={() => setConfirmRestore(false)}>{text.cancel}</Button>
            <Button appearance="primary" disabled={locked} onClick={() => { setDialog(null); onOperate({ kind: 'restore' }) }}>{text.restore}</Button>
          </> : <>
            {canRestore && <Button appearance="secondary" disabled={locked} onClick={() => setConfirmRestore(true)}>{text.restore}</Button>}
            <Button appearance="secondary" disabled={locked || !address || draft !== model.source} onClick={() => { setDialog(null); onOperate({ kind: 'update' }) }}>{text.refresh}</Button>
            <Button appearance="primary" disabled={locked || draft === model.source} onClick={() => { void saveSource() }}>{text.save}</Button>
          </>}
        </div>}>
        {confirmRestore ? <p>{text.confirmRestore}</p> : <Field label={text.source} validationState={addressError ? 'error' : 'none'}
          validationMessage={addressError === 'invalid' ? text.invalidUrl : addressError === 'failed' ? text.messages.operationFailed : undefined}>
          <Input type="url" value={draft} disabled={pending?.kind === 'saveSource'} onChange={(_, data) => { setDraft(data.value); setAddressError(null) }} />
        </Field>}
      </ProductDialog>
      {onProfileChange && <ProductDialog open={dialog === 'profiles'} onOpenChange={open => { if (!open) setDialog(null) }} lang={language} closeLabel={text.close} title={text.manageProfile}
        busy={pending?.kind === 'saveProfile' || pending?.kind === 'removeProfile'}>
        <ProfileManager text={text} profiles={profiles} selected={selectedProfile} canManage={canManageProfiles} locked={locked} onSelect={onProfile} onChange={onProfileChange} />
      </ProductDialog>}
      <ProductDialog open={dialog === 'config'} onOpenChange={open => { if (!open) setDialog(null) }} lang={language} closeLabel={text.close} title={text.previewConfig}>
        <ConfigurationContent loadConfiguration={loadConfiguration} text={text} open={dialog === 'config'} />
      </ProductDialog>
      <ProductDialog open={dialog === 'logs'} onOpenChange={open => { if (!open) setDialog(null) }} lang={language} closeLabel={text.close} title={text.logs}>
        <pre className="dialog-log" tabIndex={0} aria-label={text.logs}>{logText}</pre>
      </ProductDialog>
    </>
  )
}
