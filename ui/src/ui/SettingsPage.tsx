import { Dropdown, Option, Switch } from '@fluentui/react-components'
import { ExpandMotion } from './motion'
import { SettingsLayout, SettingsRow } from './SettingsLayout'
import { textFor } from './text'
import type { ColorScheme, Host, LanguagePreference, Locale, SettingsModel, ThemeMode } from './types'

interface SettingsProps {
  host: Host
  locale: Locale
  language: LanguagePreference
  platform: string
  appVersion: string
  coreVersion: string
  theme: ThemeMode
  scheme: ColorScheme
  settings: SettingsModel
  onTheme: (theme: ThemeMode) => void
  onScheme: (scheme: ColorScheme) => void
  onLanguage: (language: LanguagePreference) => void
  onSettings: (settings: SettingsModel) => void
  disabled: boolean
}

function SettingChoice<T extends string>({ label, value, values, onChange, disabled }: {
  label: string
  value: T
  values: ReadonlyArray<readonly [T, string]>
  onChange: (value: T) => void
  disabled?: boolean
}) {
  return <SettingsRow label={label}>
    <Dropdown className="setting-select" button={{ className: 'profile-dropdown-button' }} listbox={{ className: 'profile-listbox' }} appearance="outline" size="small"
      aria-label={label} value={values.find(item => item[0] === value)?.[1]} selectedOptions={[value]} disabled={disabled}
      onOptionSelect={(_, data) => {
        const option = values.find(item => item[0] === data.optionValue)
        if (option) onChange(option[0])
      }}>
      {values.map(([key, text]) => <Option key={key} value={key}>{text}</Option>)}
    </Dropdown>
  </SettingsRow>
}

export function SettingsPage({ host, locale, language, platform, appVersion, coreVersion, theme, scheme, settings, onTheme, onScheme, onLanguage, onSettings, disabled }: SettingsProps) {
  const text = textFor(host, locale)
  return <SettingsLayout labels={text} platform={platform} appVersion={appVersion} coreVersion={coreVersion}
    general={host === 'desktop' ? <>
        <SettingChoice label={text.autoConnect} value={settings.autoConnect} values={[["smart", text.smart], ["always", text.always], ["off", text.off]]} disabled={disabled}
          onChange={autoConnect => onSettings({ ...settings, autoConnect })} />
        <SettingChoice label={text.onClose} value={settings.onClose} values={[["ask", text.ask], ["tray", text.tray], ["quit", text.quit]]} disabled={disabled}
          onChange={onClose => onSettings({ ...settings, onClose })} />
      </> : <>
        <SettingsRow label={text.autostart}><Switch aria-label={text.autostart} checked={settings.autostart} disabled={disabled}
          onChange={(_, data) => onSettings({ ...settings, autostart: data.checked })} /></SettingsRow>
        <ExpandMotion visible={settings.autostart} unmountOnExit>
          <div className="expand-content" inert={!settings.autostart} aria-hidden={!settings.autostart}>
            <SettingsRow label={text.startupDelay}><Switch aria-label={text.startupDelay} checked={settings.startupDelay} disabled={disabled}
              onChange={(_, data) => onSettings({ ...settings, startupDelay: data.checked })} /></SettingsRow>
          </div>
        </ExpandMotion>
      </>}
    appearance={<>
      <SettingChoice label={text.theme} value={theme} values={[["system", text.system], ["light", text.light], ["dark", text.dark]]} onChange={onTheme} />
      <SettingChoice label={text.colors} value={scheme} values={[["pink", text.schemes.pink], ["mauve", text.schemes.mauve], ["blue", text.schemes.blue]]} onChange={onScheme} />
      <SettingChoice label={text.language} value={language} values={[["product", text.productDefault], ["zh-Hans", "简体中文"], ["en", "English"]]} onChange={onLanguage} />
    </>} />
}
