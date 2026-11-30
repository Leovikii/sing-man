import { FluentProvider } from '@fluentui/react-components'
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createAppearanceTheme } from './catppuccin'
import type { ColorScheme, ThemeMode } from './types'

export type { ColorScheme, ThemeMode } from './types'

export interface WindowsMica {
  platform: 'windows'
  setWindowTheme(mode: ThemeMode, dark: boolean): Promise<void>
}

interface AppearanceProps {
  mode: ThemeMode
  systemDark: boolean
  scheme: ColorScheme
  children: ReactNode
  mica?: WindowsMica
}

export function AppearanceProvider({ mode, systemDark, scheme, children, mica }: AppearanceProps) {
  const dark = mode === 'dark' || (mode === 'system' && systemDark)
  const [appliedMica, setAppliedMica] = useState<{ host: WindowsMica; mode: ThemeMode; dark: boolean }>()
  const nativeMica = Boolean(appliedMica && appliedMica.host === mica && appliedMica.mode === mode && appliedMica.dark === dark)
  const { theme, style } = useMemo(() => createAppearanceTheme(scheme, dark, nativeMica), [scheme, dark, nativeMica])
  const queue = useRef(Promise.resolve())

  useLayoutEffect(() => {
    document.documentElement.style.colorScheme = dark ? 'dark' : 'light'
    document.documentElement.classList.toggle('dark', dark)
    if (!dark || document.head.querySelector('meta[name="darkreader-lock"]')) return
    const lock = document.createElement('meta')
    lock.name = 'darkreader-lock'
    document.head.append(lock)
    return () => lock.remove()
  }, [dark])

  useEffect(() => {
    if (mica?.platform !== 'windows') return
    let active = true
    queue.current = queue.current.then(async () => {
      if (!active) return
      try {
        await mica.setWindowTheme(mode, dark)
        if (active) setAppliedMica({ host: mica, mode, dark })
      } catch {
        if (active) setAppliedMica(undefined)
      }
    })
    return () => { active = false }
  }, [mica, mode, dark])

  return <FluentProvider theme={theme} style={{ ...style, backgroundColor: nativeMica ? 'transparent' : theme.colorNeutralBackground3 }}
    className={dark ? 'app-provider dark' : 'app-provider'}
    data-color-scheme={scheme} data-theme={dark ? 'dark' : 'light'} data-native-mica={nativeMica ? 'windows' : undefined}>
    {children}
  </FluentProvider>
}
