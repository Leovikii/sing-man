import { useEffect } from 'react'
import { AppearanceProvider, type WindowsMica } from './ui/AppearanceProvider'
import type { FrontendHost } from './ui/host'
import { HostWindow } from './ui/HostWindow'
import type { AppearanceVariant } from './ui/types'
import { useAppearance } from './ui/useAppearance'
import './styles.css'

export { HostError } from './ui/host'
export type { FrontendHost, HostCommand, HostSnapshot, HostMessage, HostLog, HostProfile, ProfileCommand } from './ui/host'
export type { AppearanceVariant, ConfigurationPreview, DashboardModel, Operation, SettingsModel, Status, Mode, ThemeMode } from './ui/types'
export type { WindowsMica } from './ui/AppearanceProvider'

export function FrontendApp({ client, mica, variant = client.kind === 'desktop' ? 'desktop' : 'webui' }: {
  client: FrontendHost
  mica?: WindowsMica
  variant?: AppearanceVariant
}) {
  const appearance = useAppearance()
  const title = 'Sing Man'
  const lang = appearance.language === 'product' ? (client.kind === 'desktop' ? 'en' : 'zh-Hans') : appearance.language

  useEffect(() => {
    document.documentElement.lang = lang
    document.title = title
  }, [lang, title])

  return <AppearanceProvider mode={appearance.theme} systemDark={appearance.systemDark} scheme={appearance.scheme}
    mica={client.kind === 'desktop' ? mica : undefined}>
    <main className="product-window" data-appearance={variant} aria-label={title}>
      <HostWindow client={client} variant={variant} {...appearance} />
    </main>
  </AppearanceProvider>
}
