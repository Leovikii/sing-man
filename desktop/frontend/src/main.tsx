import { StrictMode, useEffect, useLayoutEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { AppearanceProvider, type WindowsMica } from 'sing-ui/appearance'
import { LanguageProvider, type Locale } from 'sing-ui/language'
import { defaultPreferences, useAppearance } from 'sing-ui/preferences'
import App from './App'
import { AppProvider, useTheme } from './state/AppContext'
import './index.css'
import { FrontendReady, GetSystemUiLanguage, SetWindowTheme, preferences } from './api/backend'

const windowsMica: WindowsMica = { platform: 'windows', setWindowTheme: SetWindowTheme }

function Root() {
  const [systemLocale, setSystemLocale] = useState<Locale>()
  const cachedMode = document.documentElement.dataset.themeMode
  const appearance = useAppearance(preferences, systemLocale, {
    ...defaultPreferences, themeMode: cachedMode === 'light' || cachedMode === 'dark' ? cachedMode : defaultPreferences.themeMode,
  })
  useEffect(() => {
    let active = true
    const read = () => { void GetSystemUiLanguage().then(value => {
      if (active && (value === 'en' || value === 'zh-Hans')) setSystemLocale(value)
    }).catch(() => { /* Fall back to the WebView language. */ }) }
    read()
    window.addEventListener('focus', read)
    return () => { active = false; window.removeEventListener('focus', read) }
  }, [])
  useEffect(() => {
    if (!appearance.ready) return
    try { localStorage.setItem('themeMode', appearance.theme) } catch { /* First-frame cache only. */ }
  }, [appearance.ready, appearance.theme])
  return <AppProvider appearance={appearance}><WinBoxRoot appearance={appearance} /></AppProvider>
}

function WinBoxRoot({ appearance }: { appearance: ReturnType<typeof useAppearance> }) {
  const { initialized } = useTheme()
  useLayoutEffect(() => {
    // The themed UI now owns the surface; reveal native Mica without a timer.
    document.documentElement.dataset.uiReady = 'true'
  }, [])
  useEffect(() => {
    // Hidden WebViews may suspend animation frames. Commit readiness must not wait for rAF.
    void FrontendReady().catch(error => console.error('Could not signal frontend readiness', error))
  }, [])

  return (
    <AppearanceProvider mode={appearance.theme} systemDark={appearance.systemDark} scheme={appearance.scheme} mica={initialized ? windowsMica : undefined}>
      <LanguageProvider value={appearance}><App /></LanguageProvider>
    </AppearanceProvider>
  )
}

createRoot(document.getElementById('app')!).render(
  <StrictMode>
    <Root />
  </StrictMode>,
)
