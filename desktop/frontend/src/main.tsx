import { StrictMode, useEffect, useLayoutEffect, useMemo, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { FluentProvider } from '@fluentui/react-components'
import { createWinBoxTheme } from 'sing-ui/theme'
import { LanguageProvider, useLanguagePreference, type Locale } from 'sing-ui/language'
import App from './App'
import { AppProvider, useTheme } from './state/AppContext'
import './index.css'
import { FrontendReady, GetSystemUiLanguage } from './api/backend'

function WinBoxRoot() {
  const { isDark, accentColor } = useTheme()
  const [systemLocale, setSystemLocale] = useState<Locale>()
  const language = useLanguagePreference(systemLocale)
  useEffect(() => {
    let active = true
    const read = () => { void GetSystemUiLanguage().then(value => {
      if (active && (value === 'en' || value === 'zh-Hans')) setSystemLocale(value)
    }).catch(() => { /* Fall back to the WebView language. */ }) }
    read()
    window.addEventListener('focus', read)
    return () => { active = false; window.removeEventListener('focus', read) }
  }, [])
  const theme = useMemo(() => createWinBoxTheme(accentColor, isDark), [accentColor, isDark])
  useLayoutEffect(() => {
    // The themed UI now owns the surface; reveal native Mica without a timer.
    document.documentElement.dataset.uiReady = 'true'
  }, [])
  useEffect(() => {
    // Hidden WebViews may suspend animation frames. Commit readiness must not wait for rAF.
    void FrontendReady().catch(error => console.error('Could not signal frontend readiness', error))
  }, [])

  return (
    <FluentProvider theme={theme} className="winbox-provider" style={{ background: 'transparent' }}>
      <LanguageProvider value={language}><App /></LanguageProvider>
    </FluentProvider>
  )
}

createRoot(document.getElementById('app')!).render(
  <StrictMode>
    <AppProvider>
      <WinBoxRoot />
    </AppProvider>
  </StrictMode>,
)
