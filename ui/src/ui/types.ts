import preferencesDefaults from '../../preferences.defaults.json' with { type: 'json' }

export type ThemeMode = 'system' | 'light' | 'dark'
export type ColorScheme = 'pink' | 'mauve' | 'blue'
export type Locale = 'zh-Hans' | 'en'
export type LanguagePreference = 'system' | Locale
export interface AppearancePreferences {
  themeMode: ThemeMode
  colorScheme: ColorScheme
  language: LanguagePreference
}
export interface PreferenceStore {
  read(): Promise<AppearancePreferences>
  save(preferences: AppearancePreferences): Promise<void>
}
export const defaultPreferences = preferencesDefaults as AppearancePreferences
export type ConnectionMode = 'proxy' | 'tun' | 'mixed'
export type PortMode = 'config' | 'common' | 'all'
export type Mode = ConnectionMode | PortMode
export type Status = 'loading' | 'standby' | 'stopped' | 'running' | 'error' | 'unavailable' | 'coreMissing' | 'configMissing' | 'recovering' | 'recoveryFailed' | 'kernelServiceUnavailable' | 'detecting' | 'networkUnverified' | 'networkTimeout'

export type Operation =
  | { kind: 'start' | 'stop' | 'restart' | 'retry' | 'dashboard' }
  | { kind: 'update'; id?: string }
  | { kind: 'mode'; value: Mode }

export interface ConfigurationPreview {
  filename: string
  content: string
  sample?: boolean
}

export interface SettingsModel {
  autostart?: boolean
  startupDelay?: boolean
  autoConnect?: 'smart' | 'always' | 'off'
  closeAction?: 'ask' | 'tray' | 'quit'
}
