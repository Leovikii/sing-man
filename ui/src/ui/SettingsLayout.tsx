import { Option, Switch, type OptionProps, type SwitchProps } from '@fluentui/react-components'
import { Color16Regular, Info16Regular, Settings16Regular } from '@fluentui/react-icons'
import type { ReactNode } from 'react'
import { VersionRow, type VersionInfo } from './UpdateAction'

export function SettingsRow({ label, htmlFor, children }: { label: ReactNode; htmlFor?: string; children: ReactNode }) {
  return <div className="setting-row">
    {htmlFor ? <label className="setting-label" htmlFor={htmlFor}>{label}</label> : <span className="setting-label">{label}</span>}
    <div className="setting-control">{children}</div>
  </div>
}

export function SettingsSwitch(props: SwitchProps) {
  return <Switch {...props} className="setting-row setting-switch" labelPosition="before" />
}

export function DropdownOption(props: OptionProps) {
  return <Option {...props} checkIcon={{ className: 'dropdown-selection-marker', children: <span className="dropdown-selection-bar" aria-hidden="true" /> }} />
}

export function SettingsCard({ title, icon, action, children }: { title: string; icon: ReactNode; action?: ReactNode; children: ReactNode }) {
  return <section className="settings-card">
    <div className="settings-section-heading">
      <h2 className="section-title settings-heading">{icon}{title}</h2>{action}
    </div>
    {children}
  </section>
}

export function SettingsLayout({ labels, platform, appVersion, coreVersion, general, appearance, aboutAction, aboutExtra, children, className = 'settings-page' }: {
  labels: { about: string; platform: string; appVersion: string; core: string; general: string; appearance: string }
  platform: string
  appVersion: VersionInfo
  coreVersion: VersionInfo
  general?: ReactNode
  appearance: ReactNode
  aboutAction?: ReactNode
  aboutExtra?: ReactNode
  children?: ReactNode
  className?: string
}) {
  return <div className={`${className} settings-stack`}>
    <SettingsCard title={labels.about} icon={<Info16Regular aria-hidden="true" />} action={aboutAction}>
      <SettingsRow label={labels.platform}>{platform}</SettingsRow>
      <VersionRow label={labels.appVersion} {...appVersion} />
      <VersionRow label={labels.core} {...coreVersion} />
      {aboutExtra}
    </SettingsCard>
    {general && <SettingsCard title={labels.general} icon={<Settings16Regular aria-hidden="true" />}>{general}</SettingsCard>}
    <SettingsCard title={labels.appearance} icon={<Color16Regular aria-hidden="true" />}>{appearance}</SettingsCard>
    {children}
  </div>
}
