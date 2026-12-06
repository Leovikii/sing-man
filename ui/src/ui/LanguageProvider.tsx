import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { browserLanguage } from './language'
import { translate } from './translations'
import type { LanguagePreference, Locale } from './types'

export type { Locale } from './types'
export { translate } from './translations'

const readBrowserLocale = () => browserLanguage(navigator.languages?.length ? navigator.languages : [navigator.language])

export function useDisplayLanguage(language: LanguagePreference, systemLocale?: Locale) {
  const [browserLocale, setBrowserLocale] = useState(readBrowserLocale)
  useEffect(() => {
    const update = () => setBrowserLocale(readBrowserLocale())
    window.addEventListener('languagechange', update)
    return () => window.removeEventListener('languagechange', update)
  }, [])
  return language === 'system' ? systemLocale ?? browserLocale : language
}

type Language = { language: LanguagePreference; onLanguage(language: LanguagePreference): void; locale: Locale }
const Context = createContext<Language | null>(null)

export function LanguageProvider({ value, children }: { value: Language; children: ReactNode }) {
  useEffect(() => { document.documentElement.lang = value.locale }, [value.locale])
  const { language, locale, onLanguage } = value
  const context = useMemo(() => ({ language, locale, onLanguage }), [language, locale, onLanguage])
  return <Context.Provider value={context}>{children}</Context.Provider>
}

export function useLanguage() {
  const context = useContext(Context)
  const locale = context?.locale
  const t = useCallback((message: string) => translate(locale ?? 'en', message), [locale])
  if (!context) throw new Error('LanguageProvider is missing')
  return { ...context, t }
}
