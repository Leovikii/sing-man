import { useEffect, useRef, useState } from 'react'
import { defaultPreferences, type AppearancePreferences, type ColorScheme, type LanguagePreference, type Locale, type PreferenceStore, type ThemeMode } from './types'
import { useDisplayLanguage } from './LanguageProvider'
export { defaultPreferences } from './types'

export function useAppearance(store: PreferenceStore, systemLocale?: Locale, initial = defaultPreferences) {
  const [preferences, setPreferences] = useState(initial)
  const [ready, setReady] = useState(false)
  const [error, setError] = useState('')
  const desired = useRef(preferences)
  const saved = useRef(preferences)
  const writes = useRef(Promise.resolve())
  const [systemDark, setSystemDark] = useState(() => matchMedia('(prefers-color-scheme: dark)').matches)
  const { themeMode: theme, colorScheme: scheme, language } = preferences
  const locale = useDisplayLanguage(language, systemLocale)
  const dark = theme === 'dark' || (theme === 'system' && systemDark)

  useEffect(() => {
    let active = true
    setReady(false)
    void store.read().then(value => {
      if (!active) return
      desired.current = saved.current = value
      setPreferences(value)
      setReady(true)
      setError('')
    }).catch(() => { if (active) setError('Could not load appearance settings') })
    return () => { active = false }
  }, [store])

  useEffect(() => {
    const media = matchMedia('(prefers-color-scheme: dark)')
    const apply = () => setSystemDark(media.matches)
    media.addEventListener('change', apply)
    apply()
    return () => media.removeEventListener('change', apply)
  }, [])

  useEffect(() => {
    document.documentElement.style.colorScheme = dark ? 'dark' : 'light'
    document.documentElement.classList.toggle('dark', dark)
  }, [dark])

  const save = (change: Partial<AppearancePreferences>) => {
    if (!ready) return
    const next = { ...desired.current, ...change }
    desired.current = next
    setPreferences(next)
    setError('')
    writes.current = writes.current.then(async () => {
      try {
        await store.save(next)
        saved.current = next
      } catch {
        if (desired.current !== next) return
        desired.current = saved.current
        setPreferences(saved.current)
        setError('Could not save appearance settings')
      }
    })
  }

  return { theme, scheme, language, locale, systemDark, dark, ready, error,
    onTheme: (themeMode: ThemeMode) => save({ themeMode }),
    onScheme: (colorScheme: ColorScheme) => save({ colorScheme }),
    onLanguage: (language: LanguagePreference) => save({ language }),
  }
}
