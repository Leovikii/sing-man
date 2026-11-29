import { useEffect } from 'react'
import { AppearanceProvider, type WindowsMica } from './ui/AppearanceProvider'
import type { FrontendHost } from './ui/host'
import { ServiceHostWindow } from './ui/ServiceHostWindow'
import type { AppearanceVariant } from './ui/types'
import { useAppearance } from './ui/useAppearance'
import { LanguageProvider } from './ui/LanguageProvider'
import './styles.css'

export { HostError } from './ui/host'
export type { FrontendHost, HostCommand, HostSnapshot, HostMessage, HostLog, HostProfile, ProfileCommand } from './ui/host'
export type { AppearanceVariant, ConfigurationPreview, Operation, SettingsModel, Status, Mode, ThemeMode } from './ui/types'
export type { WindowsMica } from './ui/AppearanceProvider'
export { DashboardPanel, ServiceControls, SettingsWorkspace } from './ui/ServiceShell'
export type { SettingsTab, SettingsView } from './ui/ServiceShell'
export { ConfigurationContent } from './ui/ConfigurationContent'
export { textFor } from './ui/text'

export function FrontendApp({ client, mica, variant = client.kind === 'desktop' ? 'desktop' : 'webui' }: {
  client: FrontendHost
  mica?: WindowsMica
  variant?: AppearanceVariant
}) {
  const appearance = useAppearance()
  const title = 'Sing Man'
  useEffect(() => {
    document.title = title
  }, [title])

  return <AppearanceProvider mode={appearance.theme} systemDark={appearance.systemDark} scheme={appearance.scheme}
    mica={client.kind === 'desktop' ? mica : undefined}>
    <LanguageProvider value={appearance}><main className="product-window" data-appearance={variant} data-service-shell aria-label={title}>
      <ServiceHostWindow client={client} {...appearance} />
    </main></LanguageProvider>
  </AppearanceProvider>
}
