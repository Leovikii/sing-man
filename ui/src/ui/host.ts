import type { UiMessage, UiText } from './text'
import type { ConfigurationPreview, Mode, Operation, PreferenceStore, SettingsModel, Status } from './types'

export type HostMessage = { key: UiMessage } | { text: string }
export interface HostProfile { id: string; name: string; address?: string }
export interface HostLog { time: string; level: 'INFO' | 'WARN' | 'ERROR'; message: HostMessage }
export interface HostNotice { message: HostMessage; intent: 'success' | 'error' }
export interface InboundOverrideState {
  enabled: boolean
  editable: boolean
  restartRequired?: boolean
}

export type DashboardStatus = { state: 'ready'; url: string; managed?: boolean }
  | { state: 'loading' }
  | { state: 'disabled' }
  | { state: 'browserOnly' }
  | { state: 'unavailable'; canOpenInBrowser: boolean }

export function hostMessage(message: HostMessage, text: UiText) {
  return 'text' in message ? message.text : text.messages[message.key]
}

export interface HostSnapshot {
  status: Status
  mode: Mode | null
  profiles: readonly HostProfile[]
  activeProfileId: string | null
  source?: string
  updatedAt: string | null
  coreVersion: string | null
  logs: readonly HostLog[]
  settings: SettingsModel
  inboundOverride?: InboundOverrideState
  canRestoreConfiguration: boolean
  dashboard: DashboardStatus
  canManageProfiles: boolean
  notice?: HostNotice
}

export type HostCommand = Operation
  | { kind: 'saveSource'; address: string }
  | { kind: 'selectProfile'; id: string }
  | { kind: 'saveSettings'; settings: SettingsModel }
  | { kind: 'setInboundOverride'; enabled: boolean }
  | ProfileCommand

export type ProfileCommand = { kind: 'saveProfile'; id: string | null; name: string; address: string; requestId?: string }
  | { kind: 'removeProfile'; id: string }

export interface FrontendHost {
  preferences: PreferenceStore
  modeControl?: { label: string; options: readonly Mode[]; requiresInboundOverride?: boolean }
  platform: string
  appVersion: string
  read(signal: AbortSignal): Promise<HostSnapshot>
  execute(command: HostCommand, signal: AbortSignal): Promise<HostSnapshot>
  readConfiguration(profileId: string | null, signal: AbortSignal): Promise<ConfigurationPreview | null>
  subscribe?(invalidate: () => void): () => void
  openInboundEditor?(): Promise<void>
  windowControls?: { minimize(): Promise<void>; close(): Promise<void> }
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
    canRestoreConfiguration: false, dashboard: { state: 'unavailable', canOpenInBrowser: false }, canManageProfiles: false,
  }
}
