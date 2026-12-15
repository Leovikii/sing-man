import type { UiMessage, UiText } from './text'
import type { ConfigurationPreview, Mode, Operation, PreferenceStore, SettingsModel, Status } from './types'
import type { UpdateState } from './UpdateAction'

export type HostMessage = { key: UiMessage } | { text: string }
export interface HostProfile { id: string; name: string; address?: string; local?: boolean }
export interface HostLog { sequence?: number; time: string; level: 'INFO' | 'WARN' | 'ERROR'; message: HostMessage }
export interface HostNotice { message: HostMessage; intent: 'success' | 'error' }
export interface LoopbackApp { sid: string; name: string; packageName: string; exempt: boolean }
export interface LoopbackChange { sid: string; exempt: boolean }
export interface InboundOverrideState {
  enabled: boolean
  editable: boolean
  restartRequired?: boolean
}

export type UpdateTarget = 'app' | 'core'
export interface HostUpdate {
  id?: string
  state: UpdateState
  version?: string
  progress?: number
  notes?: string
  error?: string
  direct?: boolean
  preview?: boolean
}

export interface ModeControl { label: string; options: readonly Mode[]; requiresInboundOverride?: boolean }

export type DashboardStatus = { state: 'ready'; url: string; session?: number; managed?: boolean; canOpenInBrowser?: boolean }
  | { state: 'loading' | 'downloading' }
  | { state: 'disabled' }
  | { state: 'browserOnly'; url?: string }
  | { state: 'unavailable'; canOpenInBrowser: boolean; reason?: 'download' | 'api' | 'timeout' | 'unapplied' | 'unconfigured' }

export function hostMessage(message: HostMessage, text: UiText) {
  return 'text' in message ? message.text : text.messages[message.key]
}

export interface HostSnapshot {
  status: Status
  mode: Mode | null
  profiles: readonly HostProfile[]
  activeProfileId: string | null
  updatedAt: string | null
  coreVersion: string | null
  appVersion?: string
  logs: readonly HostLog[]
  settings: SettingsModel
  inboundOverride?: InboundOverrideState
  dashboard: DashboardStatus
  canManageProfiles: boolean
  canRemoveCore?: boolean
  coreRemovalPending?: boolean
  ipv6Override?: boolean
  externalConfigurationEdit?: boolean
  modeControl?: ModeControl
  portOverride?: boolean
  configOverrides?: boolean
  logLevelOverride?: string
  updates?: Partial<Record<UpdateTarget, HostUpdate>>
  notice?: HostNotice
  trayNotice?: HostNotice & { id: number }
}

export type HostCommand = Operation
  | { kind: 'selectProfile'; id: string }
  | { kind: 'saveSettings'; settings: SettingsModel }
  | { kind: 'setInboundOverride'; enabled: boolean }
  | { kind: 'setIPv6Override'; enabled: boolean }
  | { kind: 'setConfigOverrides'; value: 'on' | 'off' }
  | { kind: 'setLogLevel'; value: string }
  | { kind: 'setUpdatePreview'; target: UpdateTarget; corePreview: boolean }
  | { kind: 'setCoreDirect'; coreDirect: boolean }
  | { kind: 'removeCore' }
  | { kind: 'checkUpdate'; target: UpdateTarget; background?: boolean; coreDirect?: boolean; corePreview?: boolean }
  | { kind: 'installUpdate'; target: UpdateTarget; expectedVersion?: string; coreDirect?: boolean; corePreview?: boolean }
  | ProfileCommand

export type ProfileCommand = { kind: 'saveProfile'; id: string | null; name: string; address: string; requestId?: string; content?: string }
  | { kind: 'removeProfile'; id: string }

export interface FrontendHost {
  preferences: PreferenceStore
  modeControl?: ModeControl
  platform: string
  appVersion: string
  acceptsLocalProfile?: boolean
  read(signal: AbortSignal): Promise<HostSnapshot>
  execute(command: HostCommand, signal: AbortSignal): Promise<HostSnapshot>
  readConfiguration(profileId: string | null, signal: AbortSignal): Promise<ConfigurationPreview | null>
  subscribe?(invalidate: () => void): () => void
  acknowledgeTrayNotice?(id: number): Promise<void>
  connectDashboard?(path: string): Promise<string>
  signOut?(): Promise<void>
  openDashboard?(url: string): void
  loopbackExemptions?: {
    read(): Promise<LoopbackApp[]>
    save(changes: LoopbackChange[]): Promise<void>
  }
  windowControls?: {
    minimize(): Promise<void>
    close(): Promise<void>
    onNativeClose?(listener: () => void): () => void
    onCloseRequest?(listener: () => void): () => void
    resolveClose?(quit: boolean): Promise<void>
  }
}

export class HostError extends Error {
  readonly key: UiMessage
  constructor(key: UiMessage) {
    super(key)
    this.key = key
  }
}

export function configAddress(value: string) {
  try {
    const address = new URL(value.trim())
    if (address.protocol === 'https:' && !address.username && !address.password) return address
  } catch {
    return null
  }
  return null
}

export function emptySnapshot(): HostSnapshot {
  return {
    status: 'loading', mode: null, profiles: [], activeProfileId: null,
    updatedAt: null, coreVersion: null, logs: [], settings: {},
    dashboard: { state: 'unavailable', canOpenInBrowser: false }, canManageProfiles: false,
  }
}
