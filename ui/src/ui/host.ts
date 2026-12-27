import type { UiMessage, UiText } from './text'
import type { ConfigurationPreview, Mode, Operation, PreferenceStore, SettingsModel, Status } from './types'
import type { UpdateState } from './UpdateAction'

const profileErrors = {
  profileMissing: 'Profile no longer exists', previewChanged: 'Preview changed. Preview again.', noNodes: 'No usable nodes',
  invalid: 'Invalid configuration', download: 'Could not download configuration', unreadable: 'Could not read configuration',
  changed: 'Configuration changed on the device',
} as const
export type HostMessage = { key: UiMessage } | { text: string; code?: keyof typeof profileErrors | 'listen' }
export interface HostProfile {
  id: string
  name: string
  source: 'local' | 'subscription' | 'nodes'
  address?: string
  updatedAt?: string
}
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
  awaitingInstaller?: boolean
  notes?: string
  error?: string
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
  revision?: number
  status: Status
  mode: Mode | null
  profiles: readonly HostProfile[]
  activeProfileId: string | null
  coreVersion: string | null
  appVersion?: string
  logs: readonly HostLog[]
  settings: SettingsModel
  inboundOverride?: InboundOverrideState
  dashboard: DashboardStatus
  canManageProfiles: boolean
  canRestart?: boolean
  canRemoveCore?: boolean
  coreRemovalPending?: boolean
  ipv6Override?: boolean
  directories?: { data: string; work?: string }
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
  | { kind: 'setAccelerate'; accelerate: boolean }
  | { kind: 'cancelDownload'; target: UpdateTarget; id: string }
  | { kind: 'cleanDirectory'; target: 'work' }
  | { kind: 'removeCore' }
  | { kind: 'checkUpdate'; target: UpdateTarget; background?: boolean; corePreview?: boolean }
  | { kind: 'installUpdate'; target: UpdateTarget; expectedVersion?: string; corePreview?: boolean }
  | ProfileCommand

type ProfileMetadata = Pick<HostProfile, 'name' | 'source' | 'address' | 'updatedAt'>
export type ProfileCommand = { kind: 'saveProfile'; expectedProfile?: ProfileMetadata; previewDigest?: string; source: HostProfile['source']; id: string | null; name: string; address: string; requestId?: string; expectedRevision?: string; content?: string }
  | { kind: 'removeProfile'; id: string; expectedProfile: ProfileMetadata }

export interface FrontendHost {
  preferences: PreferenceStore
  modeControl?: ModeControl
  platform: string
  appVersion: string
  read(signal: AbortSignal): Promise<HostSnapshot>
  execute(command: HostCommand, signal: AbortSignal): Promise<HostSnapshot>
  previewDraft(input: { source: HostProfile['source']; address: string; content?: string }, signal: AbortSignal): Promise<{ content?: string; digest?: string; error?: string }>
  readConfiguration(profileId: string, signal: AbortSignal, preview?: boolean): Promise<ConfigurationPreview | null>
  subscribe?(invalidate: (revision?: number) => void, schedule: () => void): () => void
  pollDelay?(): number
  refreshPreferences?(): void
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
    onNativeClose?(listener: () => void): () => void
    onQuitRequest?(canQuit: () => boolean): () => void
    onSleep(listener: (sleeping: boolean) => void): () => void
    resolveClose(quit: boolean): Promise<void>
  }
}

export class HostError extends Error {
  readonly key: UiMessage
  constructor(key: UiMessage) {
    super(key)
    this.key = key
  }
}

export function profileFailure(reason: string, code?: keyof typeof profileErrors | 'listen') {
  if (code) return code === 'listen' ? reason : profileErrors[code]
  if (['Invalid configuration', 'Enter an HTTPS address', 'Could not download configuration', 'No usable nodes'].includes(reason)) return reason
  if (/install sing-box|sing-box is unavailable/.test(reason)) return 'Install sing-box first'
  if (/configuration check failed|rejected the configuration|not a supported JSON|not a JSON object|configurationInvalid/.test(reason)) return 'Invalid configuration'
  if (/configuration file is missing|original configuration unavailable/.test(reason)) return 'Could not read configuration'
  if (/no usable nodes/.test(reason)) return 'No usable nodes'
  if (/changed outside|modified outside|changed while/.test(reason)) return 'Configuration changed on the device'
  if (/download the (configuration|subscription)|did not return a configuration/.test(reason)) return 'Could not download configuration'
}

export function configAddress(value: string) {
  try {
    const raw = value.trim()
    if (!/^https:\/\/[^/?#]/i.test(raw) || /[\\#\r\n\t]/.test(raw) || new Blob([raw]).size > 4096) return null
    const address = new URL(raw)
    if (address.protocol === 'https:' && !address.username && !address.password) return address
  } catch {
    return null
  }
  return null
}

export function emptySnapshot(): HostSnapshot {
  return {
    status: 'loading', mode: null, profiles: [], activeProfileId: null,
    coreVersion: null, logs: [], settings: {},
    dashboard: { state: 'unavailable', canOpenInBrowser: false }, canManageProfiles: false,
  }
}
