import { Dropdown, MessageBar, MessageBarBody } from '@fluentui/react-components'
import { colorSchemes, schemeColors } from './catppuccin'
import { useLanguage } from './LanguageProvider'
import { DropdownOption, SettingsRow } from './SettingsLayout'
import type { ColorScheme, LanguagePreference, ThemeMode } from './types'

export function SettingsSelect<T extends string>({ label, value, values, onChange, disabled, swatches }: {
  label: string
  value: T
  values: ReadonlyArray<readonly [T, string]>
  onChange: (value: T) => void
  disabled?: boolean
  swatches?: Readonly<Record<T, string>>
}) {
  return <Dropdown className="setting-select" appearance="outline"
    aria-label={label} value={values.find(item => item[0] === value)?.[1] ?? value} selectedOptions={[value]} disabled={disabled}
    onOptionSelect={(_, data) => {
      const option = values.find(item => item[0] === data.optionValue)
      if (option) onChange(option[0])
    }}>
    {values.map(([key, text]) => <DropdownOption key={key} value={key} text={text}>
      {swatches && <span className="appearance-swatch" aria-hidden="true" style={{ backgroundColor: swatches[key] }} />}{text}
    </DropdownOption>)}
  </Dropdown>
}

const schemeLabels = { pink: 'Pink', mauve: 'Purple', blue: 'Blue' } as const

export function AppearanceSettings({ theme, scheme, language, onTheme, onScheme, onLanguage, disabled, error }: {
  theme: ThemeMode
  scheme: ColorScheme
  language: LanguagePreference
  onTheme(theme: ThemeMode): void
  onScheme(scheme: ColorScheme): void
  onLanguage(language: LanguagePreference): void
  disabled?: boolean
  error?: string
}) {
  const { t } = useLanguage()
  return <>
    <SettingsRow label={t('Theme')}><SettingsSelect label={t('Theme')} value={theme} values={[["system", t('System')], ["light", t('Light')], ["dark", t('Dark')]]} disabled={disabled} onChange={onTheme} /></SettingsRow>
    <SettingsRow label={t('Color scheme')}><SettingsSelect label={t('Color scheme')} value={scheme} values={colorSchemes.map(key => [key, t(schemeLabels[key])])} swatches={schemeColors} disabled={disabled} onChange={onScheme} /></SettingsRow>
    <SettingsRow label={t('Language')}><SettingsSelect label={t('Language')} value={language} values={[["system", t('System')], ["zh-Hans", "简体中文"], ["en", "English"]]} disabled={disabled} onChange={onLanguage} /></SettingsRow>
    {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
  </>
}
