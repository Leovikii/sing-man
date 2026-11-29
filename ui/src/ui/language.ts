import type { LanguagePreference, Locale } from './types'

export const languagePreferenceKey = 'sing-ui.language'

export function readLanguagePreference(value: string | null): LanguagePreference {
  return value === 'zh-Hans' || value === 'en' ? value : 'system'
}

export function browserLanguage(languages: readonly string[]): Locale {
  for (const language of languages) {
    const primary = language.toLowerCase().split('-')[0]
    if (primary === 'zh') return 'zh-Hans'
    if (primary === 'en') return 'en'
  }
  return 'en'
}
