import { FluentProvider } from '@fluentui/react-components'
import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createAppearanceTheme } from './catppuccin'
import type { ColorScheme, ThemeMode } from './types'

export interface WindowsMica {
  platform: 'windows'
  setWindowTheme(mode: ThemeMode): Promise<void>
}

const NativeMica = createContext(false)
export const useNativeMica = () => useContext(NativeMica)

interface AppearanceProps {
  mode: ThemeMode
  systemDark: boolean
  scheme: ColorScheme
  children: ReactNode
  mica?: WindowsMica
}

export function AppearanceProvider({ mode, systemDark, scheme, children, mica }: AppearanceProps) {
  const dark = mode === 'dark' || (mode === 'system' && systemDark)
  const [appliedMica, setAppliedMica] = useState<WindowsMica>()
  const nativeMica = Boolean(mica && mica === appliedMica)
  const { theme, style } = useMemo(() => createAppearanceTheme(scheme, dark, nativeMica), [scheme, dark, nativeMica])
  const queue = useRef(Promise.resolve())

  useEffect(() => {
    if (mica?.platform !== 'windows') return
    let active = true
    queue.current = queue.current.then(async () => {
      if (!active) return
      try {
        await mica.setWindowTheme(mode)
        if (active) setAppliedMica(mica)
      } catch {
        if (active) setAppliedMica(undefined)
      }
    })
    return () => { active = false }
  }, [mica, mode])

  return <FluentProvider theme={theme} style={style} className={`preview-provider ${dark ? 'dark' : ''}`}
    data-color-scheme={scheme} data-native-mica={nativeMica ? 'windows' : undefined}>
    <NativeMica.Provider value={nativeMica}>{children}</NativeMica.Provider>
  </FluentProvider>
}
