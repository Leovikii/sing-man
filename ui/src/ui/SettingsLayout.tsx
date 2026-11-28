import { Color16Regular, Info16Regular, Settings16Regular } from '@fluentui/react-icons'
import type { ReactNode } from 'react'

export function SettingsRow({ label, children }: { label: ReactNode; children: ReactNode }) {
  return <div className="setting-row"><span className="setting-label">{label}</span><div className="setting-control">{children}</div></div>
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
  appVersion: ReactNode
  coreVersion: ReactNode
  general: ReactNode
  appearance: ReactNode
  aboutAction?: ReactNode
  aboutExtra?: ReactNode
  children?: ReactNode
  className?: string
}) {
  return <div className={`${className} settings-stack`}>
    <SettingsCard title={labels.about} icon={<Info16Regular aria-hidden="true" />} action={aboutAction}>
      <SettingsRow label={labels.platform}>{platform}</SettingsRow>
      <SettingsRow label={labels.appVersion}>{appVersion}</SettingsRow>
      <SettingsRow label={labels.core}>{coreVersion}</SettingsRow>
      {aboutExtra}
    </SettingsCard>
    <SettingsCard title={labels.general} icon={<Settings16Regular aria-hidden="true" />}>{general}</SettingsCard>
    <SettingsCard title={labels.appearance} icon={<Color16Regular aria-hidden="true" />}>{appearance}</SettingsCard>
    {children}
  </div>
}
