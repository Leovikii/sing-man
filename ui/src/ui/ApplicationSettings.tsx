import type { ComponentProps, ReactNode } from 'react'
import { Button } from './Button'
import { AppearanceSettings } from './AppearanceSettings'
import { useLanguage } from './LanguageProvider'
import { ExpandMotion } from './motion'
import { SettingsLayout, SettingsSwitch } from './SettingsLayout'
import type { VersionInfo } from './UpdateAction'

export function ApplicationSettings({ appearance, ...settings }: {
  lockVersions: boolean
  lockGeneral: boolean
  platform: string
  appVersion: VersionInfo
  coreVersion: VersionInfo
  coreControls?: ReactNode
  coreActions?: ReactNode
  general?: ReactNode
  aboutExtra?: ReactNode
  appearance: ComponentProps<typeof AppearanceSettings>
}) {
  const { t } = useLanguage()
  const repository = 'https://github.com/Leovikii/sing-man'
  return <SettingsLayout {...settings} labels={{ about: t('About'), platform: t('Platform'), appVersion: t('App version'),
    core: t('Kernel version'), coreManagement: t('Kernel'), general: t('General'), appearance: t('Appearance') }}
    aboutAction={<Button as="a" href={repository} target="_blank" rel="noopener noreferrer" appearance="secondary" size="small"
      icon={<span className="github-icon" aria-hidden="true" />} aria-label={t('GitHub repository')}>GitHub</Button>}
    appearance={<AppearanceSettings {...appearance} />} />
}

export function StartupSettings({ enabled, onChange, disabled = false, busy = false, delay, pendingConfig }: {
  pendingConfig?: boolean
  enabled: boolean
  onChange(enabled: boolean): void
  disabled?: boolean
  busy?: boolean
  delay?: { enabled: boolean; onChange(enabled: boolean): void }
}) {
  const { t } = useLanguage()
  return <>
    <SettingsSwitch label={enabled && pendingConfig ? t('Run at startup after configuration') : t('Run at startup')} checked={enabled} disabled={disabled || busy}
      aria-busy={busy || undefined} onChange={(_, data) => onChange(data.checked)} />
    {delay && <ExpandMotion visible={enabled} unmountOnExit>
      <div className="expand-content" inert={!enabled} aria-hidden={!enabled}>
        <SettingsSwitch label={t('Startup delay')} checked={delay.enabled}
          disabled={disabled || busy} onChange={(_, data) => delay.onChange(data.checked)} />
      </div>
    </ExpandMotion>}
  </>
}
