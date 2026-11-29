import type { ComponentProps, ReactNode } from 'react'
import { AppearanceSettings } from './AppearanceSettings'
import { useLanguage } from './LanguageProvider'
import { ExpandMotion } from './motion'
import { SettingsLayout, SettingsSwitch } from './SettingsLayout'

export function ApplicationSettings({ appearance, ...settings }: {
  platform: string
  appVersion: ReactNode
  coreVersion: ReactNode
  general?: ReactNode
  aboutAction?: ReactNode
  aboutExtra?: ReactNode
  appearance: ComponentProps<typeof AppearanceSettings>
}) {
  const { t } = useLanguage()
  return <SettingsLayout {...settings} labels={{ about: t('About'), platform: t('Platform'), appVersion: t('App version'),
    core: t('Kernel version'), general: t('General'), appearance: t('Appearance') }}
    appearance={<AppearanceSettings {...appearance} />} />
}

export function StartupSettings({ enabled, onChange, disabled = false, busy = false, delay }: {
  enabled: boolean
  onChange(enabled: boolean): void
  disabled?: boolean
  busy?: boolean
  delay?: { enabled: boolean; onChange(enabled: boolean): void }
}) {
  const { t } = useLanguage()
  return <>
    <SettingsSwitch label={t('Run at startup')} checked={enabled} disabled={disabled || busy}
      aria-busy={busy || undefined} onChange={(_, data) => onChange(data.checked)} />
    {delay && <ExpandMotion visible={enabled} unmountOnExit>
      <div className="expand-content" inert={!enabled} aria-hidden={!enabled}>
        <SettingsSwitch label={t('Startup delay')} checked={delay.enabled}
          disabled={disabled || busy} onChange={(_, data) => delay.onChange(data.checked)} />
      </div>
    </ExpandMotion>}
  </>
}
