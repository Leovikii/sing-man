import { Component, useEffect, type ReactNode } from 'react'
import { AppearanceProvider, type WindowsMica } from './ui/AppearanceProvider'
import type { FrontendHost } from './ui/host'
import { ServiceHostWindow } from './ui/ServiceHostWindow'
import { useAppearance } from './ui/useAppearance'
import { LanguageProvider } from './ui/LanguageProvider'
import { installScrollbar } from './ui/scrollbar'
import './styles.css'

export { HostError, emptySnapshot } from './ui/host'
export type { DashboardStatus, FrontendHost, HostCommand, HostSnapshot, HostMessage, HostLog, HostProfile, InboundOverrideState, ProfileCommand } from './ui/host'
export type { AppearancePreferences, PreferenceStore, ConfigurationPreview, Operation, SettingsModel, Status, Mode, ThemeMode } from './ui/types'
export type { WindowsMica } from './ui/AppearanceProvider'
export { DashboardPanel, ServiceWindow, ServiceControls, SettingsWorkspace } from './ui/ServiceShell'
export type { SettingsTab } from './ui/ServiceShell'

class RecoveryBoundary extends Component<{ children: ReactNode }> {
  state = { failed: false }

  static getDerivedStateFromError() { return { failed: true } }

  render() {
    if (!this.state.failed) return this.props.children
    const zh = (document.documentElement.lang || navigator.language).startsWith('zh')
    return <main role="alert" style={{ padding: 32, background: 'Canvas', color: 'CanvasText' }}>
      <p>{zh ? '界面无法显示' : 'Could not display the interface'}</p>
      <button onClick={() => location.reload()}>{zh ? '重新加载' : 'Reload'}</button>
    </main>
  }
}

export function FrontendApp(props: { client: FrontendHost; mica?: WindowsMica }) {
  return <RecoveryBoundary><HostApp {...props} /></RecoveryBoundary>
}

function HostApp({ client, mica }: {
  client: FrontendHost
  mica?: WindowsMica
}) {
  useEffect(installScrollbar, [])
  const appearance = useAppearance(client.preferences)
  const title = 'Sing Man'
  useEffect(() => {
    document.title = title
  }, [title])

  return <AppearanceProvider mode={appearance.theme} systemDark={appearance.systemDark} scheme={appearance.scheme}
    mica={mica}>
    <LanguageProvider value={appearance}>
      <ServiceHostWindow client={client} {...appearance} />
    </LanguageProvider>
  </AppearanceProvider>
}

export { SettingsMotion } from './ui/motion'
