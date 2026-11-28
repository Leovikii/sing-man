import type { UiMessage, UiText } from './text'
import type { ConfigurationPreview, Host, Mode, Operation, SettingsModel, SpeedPoint, Status } from './types'

export type HostMessage = { key: UiMessage } | { text: string }
export interface HostProfile { id: string; name: string; address?: string }
export interface HostLog { time: string; level: 'INFO' | 'WARN' | 'ERROR'; message: HostMessage }
export interface HostNotice { message: HostMessage; intent: 'success' | 'error' }

export function hostMessage(message: HostMessage, text: UiText) {
  return 'text' in message ? message.text : text.messages[message.key]
}

export interface HostSnapshot {
  status: Status
  mode: Mode
  profiles: readonly HostProfile[]
  activeProfileId: string | null
  source: string
  updatedAt: string | null
  coreVersion: string | null
  traffic: SpeedPoint[]
  logs: readonly HostLog[]
  settings: SettingsModel
  canRestoreConfiguration: boolean
  canOpenDashboard: boolean
  canManageProfiles: boolean
  notice?: HostNotice
}

export type HostCommand = Operation
  | { kind: 'saveSource'; address: string }
  | { kind: 'selectProfile'; id: string }
  | { kind: 'saveSettings'; settings: SettingsModel }
  | ProfileCommand

export type ProfileCommand = { kind: 'saveProfile'; id: string | null; name: string; address: string }
  | { kind: 'removeProfile'; id: string }

export interface FrontendHost {
  kind: Host
  platform: string
  appVersion: string
  read(signal: AbortSignal): Promise<HostSnapshot>
  execute(command: HostCommand, signal: AbortSignal): Promise<HostSnapshot>
  readConfiguration(profileId: string | null, signal: AbortSignal): Promise<ConfigurationPreview | null>
  subscribe?(invalidate: () => void): () => void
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

export const initialSettings: SettingsModel = { autostart: true, startupDelay: true, autoConnect: 'smart', onClose: 'ask' }

export function emptySnapshot(kind: Host): HostSnapshot {
  return {
    status: 'loading', mode: kind === 'desktop' ? 'tun' : 'config', profiles: [], activeProfileId: null,
    source: '', updatedAt: null, coreVersion: null, traffic: [], logs: [], settings: initialSettings,
    canRestoreConfiguration: false, canOpenDashboard: false, canManageProfiles: false,
  }
}
