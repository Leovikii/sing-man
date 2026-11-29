export type Host = 'desktop' | 'web'
export type AppearanceVariant = 'desktop' | 'webui'
export type ThemeMode = 'system' | 'light' | 'dark'
export type ColorScheme = 'pink' | 'mauve' | 'blue'
export type View = Host | 'compare'
export type Locale = 'zh-Hans' | 'en'
export type LanguagePreference = 'system' | Locale
export type DesktopMode = 'proxy' | 'tun' | 'mixed'
export type PortMode = 'config' | 'common' | 'all'
export type Mode = DesktopMode | PortMode
export type Status = 'loading' | 'standby' | 'stopped' | 'running' | 'error' | 'unavailable' | 'coreMissing' | 'configMissing' | 'recovering' | 'recoveryFailed' | 'permissionRequired' | 'networkTimeout'

export type Operation =
  | { kind: 'start' | 'stop' | 'restart' | 'update' | 'retry' | 'restore' | 'dashboard' }
  | { kind: 'mode'; value: Mode }

export interface ConfigurationPreview {
  filename: string
  content: string
  sample?: boolean
}

export interface SettingsModel {
  autostart: boolean
  startupDelay: boolean
  autoConnect: 'smart' | 'always' | 'off'
  onClose: 'ask' | 'tray' | 'quit'
}
