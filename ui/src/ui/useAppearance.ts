import { useCallback, useEffect, useRef, useState } from 'react'
import { defaultPreferences, type AppearancePreferences, type ColorScheme, type LanguagePreference, type Locale, type PreferenceStore, type ThemeMode } from './types'
import { useDisplayLanguage } from './LanguageProvider'
export { defaultPreferences } from './types'

const saveError = 'Could not save appearance settings'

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
  const revision = useRef(0)
  const queue = useRef(Promise.resolve())
  const epoch = useRef(0)
  const systemDark = useSystemDark()
  const { themeMode: theme, colorScheme: scheme, language } = preferences
  const locale = useDisplayLanguage(language, systemLocale)
  const dark = theme === 'dark' || (theme === 'system' && systemDark)

  useEffect(() => {
    const current = ++epoch.current
    queue.current = Promise.resolve()
    setReady(false)
    const read = () => {
      const pending = revision.current
      queue.current = queue.current.then(async () => {
        if (epoch.current !== current) return
        try {
          const value = await store.read()
          if (epoch.current !== current || revision.current !== pending) return
          desired.current = saved.current = value
          setPreferences(value)
          setReady(true)
          setError(previous => previous === saveError ? previous : '')
        } catch {
          if (epoch.current !== current || revision.current !== pending) return
          setReady(true)
          setError('Could not load appearance settings')
        }
      })
    }
    read()
    const stop = store.subscribe?.(read)
    return () => { epoch.current++; stop?.() }
  }, [store])

  const save = useCallback((change: Partial<AppearancePreferences>) => {
    if (!ready) return
    const current = epoch.current
    revision.current++
    const next = { ...desired.current, ...change }
    desired.current = next
    setPreferences(next)
    setError('')
    queue.current = queue.current.then(async () => {
      if (epoch.current !== current) return
      try {
        const value = { ...saved.current, ...change }
        const result = await store.save(value, change)
        if (epoch.current !== current) return
        saved.current = result ?? value
        if (desired.current === next) {
          desired.current = saved.current
          setPreferences(saved.current)
        }
      } catch {
        if (epoch.current !== current || desired.current !== next) return
        desired.current = saved.current
        setPreferences(saved.current)
        setError(saveError)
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
