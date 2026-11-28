import { useCallback, useEffect, useState } from 'react'
import type { ColorScheme, LanguagePreference, ThemeMode } from './types'

export const themes: readonly ThemeMode[] = ['system', 'light', 'dark']
const schemes: readonly ColorScheme[] = ['pink', 'mauve', 'blue']
const languages: readonly LanguagePreference[] = ['product', 'zh-Hans', 'en']

function usePreference<T extends string>(key: string, choices: readonly T[], fallback: T) {
  const [value, setValue] = useState(() => {
    try { return choices.find(choice => choice === localStorage.getItem(key)) ?? fallback }
    catch { return fallback }
  })
  const save = useCallback((next: T) => {
    setValue(next)
    try { localStorage.setItem(key, next) } catch { /* Keep the in-memory preference. */ }
  }, [key])
  return [value, save] as const
}

export function useAppearance() {
  const [theme, onTheme] = usePreference('sing-ui.theme', themes, 'dark')
  const [language, onLanguage] = usePreference('sing-ui.language', languages, 'product')
  const [scheme, onScheme] = usePreference('sing-ui.color-scheme', schemes, 'blue')
  const [systemDark, setSystemDark] = useState(() => matchMedia('(prefers-color-scheme: dark)').matches)

  useEffect(() => {
    const media = matchMedia('(prefers-color-scheme: dark)')
    const apply = () => setSystemDark(media.matches)
    media.addEventListener('change', apply)
    apply()
    return () => media.removeEventListener('change', apply)
  }, [])

  const dark = theme === 'dark' || (theme === 'system' && systemDark)
  useEffect(() => { document.documentElement.style.colorScheme = dark ? 'dark' : 'light' }, [dark])

  return { theme, language, scheme, systemDark, dark, onTheme, onLanguage, onScheme }
}
