import { Switch, type SwitchProps } from '@fluentui/react-components'
import { Color16Regular, Info16Regular, Settings16Regular } from '@fluentui/react-icons'
import type { ReactNode } from 'react'
import { VersionRow, type VersionInfo } from './UpdateAction'

export function SettingsRow({ label, htmlFor, children, inert }: { inert?: boolean; label: ReactNode; htmlFor?: string; children: ReactNode }) {
  return <div className="setting-row" inert={inert}>
    {htmlFor ? <label className="setting-label" htmlFor={htmlFor}>{label}</label> : <span className="setting-label">{label}</span>}
    <div className="setting-control">{children}</div>
  </div>
}

export function SettingsSwitch({ compact, ...props }: SwitchProps & { compact?: boolean }) {
  return <Switch {...props} className={compact ? 'settings-heading-switch' : 'setting-row setting-switch'} labelPosition="before" />
}

export function SettingsCard({ title, icon, action, children, inert }: { inert?: boolean; title: string; icon: ReactNode; action?: ReactNode; children: ReactNode }) {
  return <section className="settings-card" inert={inert}>
    <div className="settings-section-heading">
      <h2 className="section-title settings-heading">{icon}<span>{title}</span></h2>{action}
    </div>
    {children}
  </section>
}

export function SettingsLayout({ lockVersions, lockGeneral, labels, platform, appVersion, coreVersion, coreActions, coreControls, general, appearance, aboutAction, aboutExtra, children, className = 'settings-page' }: {
  lockVersions: boolean
  lockGeneral: boolean
  labels: { about: string; platform: string; appVersion: string; core: string; coreManagement: string; general: string; appearance: string }
  platform: string
  appVersion: VersionInfo
  coreVersion: VersionInfo
  coreActions?: ReactNode
  coreControls?: ReactNode
  general?: ReactNode
  appearance: ReactNode
  aboutAction?: ReactNode
  aboutExtra?: ReactNode
  children?: ReactNode
  className?: string
}) {
  return <div className={`${className} settings-stack`}>
    <SettingsCard inert={lockVersions} title={labels.about} icon={<Info16Regular aria-hidden="true" />} action={aboutAction}>
      <SettingsRow label={labels.platform}>{platform}</SettingsRow>
      <VersionRow label={labels.appVersion} {...appVersion} />
      {aboutExtra}
    </SettingsCard>
    <SettingsCard inert={lockVersions} title={labels.coreManagement} icon={<Settings16Regular aria-hidden="true" />}>
      <VersionRow label={labels.core} {...coreVersion} actions={coreActions} />
      {coreControls}
    </SettingsCard>
    {general && <SettingsCard inert={lockGeneral} title={labels.general} icon={<Settings16Regular aria-hidden="true" />}>{general}</SettingsCard>}
    <SettingsCard title={labels.appearance} icon={<Color16Regular aria-hidden="true" />}>{appearance}</SettingsCard>
    {children}
  </div>
}
