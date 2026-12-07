import { useCallback, useEffect, useRef, useState } from 'react'
import { defaultPreferences, type AppearancePreferences, type ColorScheme, type LanguagePreference, type Locale, type PreferenceStore, type ThemeMode } from './types'
import { useDisplayLanguage } from './LanguageProvider'
export { defaultPreferences } from './types'

export function useSystemDark() {
  const [dark, setDark] = useState(() => matchMedia('(prefers-color-scheme: dark)').matches)
  useEffect(() => {
    const media = matchMedia('(prefers-color-scheme: dark)')
    const apply = () => setDark(media.matches)
    media.addEventListener('change', apply)
    apply()
    return () => media.removeEventListener('change', apply)
  }, [])
  return dark
}

export function useAppearance(store: PreferenceStore, systemLocale?: Locale, initial = defaultPreferences) {
  const [preferences, setPreferences] = useState(initial)
  const [ready, setReady] = useState(false)
  const [error, setError] = useState('')
  const desired = useRef(preferences)
  const saved = useRef(preferences)
  const fallback = useRef(initial)
  const writes = useRef(Promise.resolve())
  const epoch = useRef(0)
  const systemDark = useSystemDark()
  const { themeMode: theme, colorScheme: scheme, language } = preferences
  const locale = useDisplayLanguage(language, systemLocale)
  const dark = theme === 'dark' || (theme === 'system' && systemDark)

  useEffect(() => {
    const current = ++epoch.current
    writes.current = Promise.resolve()
    setReady(false)
    void store.read().then(value => {
      if (epoch.current !== current) return
      desired.current = saved.current = value
      setPreferences(value)
      setReady(true)
      setError('')
    }).catch(() => {
      if (epoch.current !== current) return
      desired.current = saved.current = fallback.current
      setPreferences(fallback.current)
      setReady(true)
      setError('Could not load appearance settings')
    })
    return () => { epoch.current++ }
  }, [store])

  const save = useCallback((change: Partial<AppearancePreferences>) => {
    if (!ready) return
    const current = epoch.current
    const next = { ...desired.current, ...change }
    desired.current = next
    setPreferences(next)
    setError('')
    writes.current = writes.current.then(async () => {
      if (epoch.current !== current) return
      try {
        await store.save(next)
        if (epoch.current === current) saved.current = next
      } catch {
        if (epoch.current !== current || desired.current !== next) return
        desired.current = saved.current
        setPreferences(saved.current)
        setError('Could not save appearance settings')
      }
    })
  }, [ready, store])
  const onTheme = useCallback((themeMode: ThemeMode) => save({ themeMode }), [save])
  const onScheme = useCallback((colorScheme: ColorScheme) => save({ colorScheme }), [save])
  const onLanguage = useCallback((language: LanguagePreference) => save({ language }), [save])

  return { theme, scheme, language, locale, systemDark, dark, ready, error,
    onTheme, onScheme, onLanguage,
  }
}
