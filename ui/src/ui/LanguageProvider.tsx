import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { browserLanguage, languagePreferenceKey, readLanguagePreference } from './language'
import { translate } from './translations'
import type { LanguagePreference, Locale } from './types'

export type { Locale } from './types'

const readBrowserLocale = () => browserLanguage(navigator.languages?.length ? navigator.languages : [navigator.language])

export function useLanguagePreference(systemLocale?: Locale) {
  const [language, setLanguage] = useState<LanguagePreference>(() => {
    try { return readLanguagePreference(localStorage.getItem(languagePreferenceKey)) }
    catch { return 'system' }
  })
  const [browserLocale, setBrowserLocale] = useState(readBrowserLocale)
  useEffect(() => {
    const update = () => setBrowserLocale(readBrowserLocale())
    window.addEventListener('languagechange', update)
    return () => window.removeEventListener('languagechange', update)
  }, [])
  const onLanguage = useCallback((next: LanguagePreference) => {
    setLanguage(next)
    try { localStorage.setItem(languagePreferenceKey, next) } catch { /* Keep the in-memory preference. */ }
  }, [])
  const locale = language === 'system' ? systemLocale ?? browserLocale : language
  return { language, onLanguage, locale }
}

type Language = ReturnType<typeof useLanguagePreference>
const Context = createContext<Language | null>(null)

export function LanguageProvider({ value, children }: { value: Language; children: ReactNode }) {
  useEffect(() => { document.documentElement.lang = value.locale }, [value.locale])
  return <Context.Provider value={value}>{children}</Context.Provider>
}

export function useLanguage() {
  const context = useContext(Context)
  const locale = context?.locale
  const t = useCallback((message: string) => translate(locale ?? 'en', message), [locale])
  if (!context) throw new Error('LanguageProvider is missing')
  return { ...context, t }
}
