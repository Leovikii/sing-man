import type { CSSProperties } from 'react'
import type { Theme } from '@fluentui/react-components'
import { brandRamp, createWinBoxTheme } from './theme.ts'
import type { ColorScheme } from './types'

// Catppuccin Mocha · https://catppuccin.com/palette/
export const schemeColors: Record<ColorScheme, string> = { pink: '#f5c2e7', mauve: '#cba6f7', blue: '#89b4fa' }
export const colorSchemes = ['pink', 'mauve', 'blue'] as const

function tint(base: string, accent: string, amount: number) {
  const channels = [1, 3, 5].map(index => {
    const start = Number.parseInt(base.slice(index, index + 2), 16)
    const end = Number.parseInt(accent.slice(index, index + 2), 16)
    return Math.round(start + (end - start) * amount).toString(16).padStart(2, '0')
  })
  return `#${channels.join('')}`
}

export function createAppearanceTheme(scheme: ColorScheme, dark: boolean, nativeMica = false): { theme: Theme; style: CSSProperties } {
  const accent = schemeColors[scheme]
  const neutral = createWinBoxTheme(accent, dark)
  const ramp = brandRamp(accent)
  const foreground = dark ? accent : ramp[60]
  const hover = dark ? tint(accent, '#ffffff', .18) : ramp[60]
  const pressed = dark ? tint(accent, '#202020', .18) : ramp[50]
  const background = dark ? accent : ramp[70]
  const selected = dark ? tint(accent, '#202020', .10) : tint(ramp[70], ramp[60], .55)
  const stroke = dark ? '#909090' : '#7c7c7c'
  const strokeActive = dark ? '#a0a0a0' : '#6e6e6e'
  const micaCard = dark ? '#3a3a3a4c' : '#ffffff80'
  const semantic = (color: string) => dark ? color : brandRamp(color)[60]

  return {
    theme: {
      ...neutral,
      colorBrandBackground: background,
      colorBrandBackgroundHover: hover,
      colorBrandBackgroundPressed: pressed,
      colorBrandBackgroundSelected: selected,
      colorNeutralForegroundOnBrand: dark ? '#141414' : '#ffffff',
      colorBrandForeground1: foreground,
      colorBrandForegroundLink: foreground,
      colorBrandForegroundLinkHover: hover,
      colorBrandForegroundLinkPressed: pressed,
      colorBrandForegroundLinkSelected: foreground,
      colorCompoundBrandBackground: background,
      colorCompoundBrandBackgroundHover: hover,
      colorCompoundBrandBackgroundPressed: pressed,
      colorCompoundBrandForeground1: foreground,
      colorCompoundBrandForeground1Hover: hover,
      colorCompoundBrandForeground1Pressed: pressed,
      colorCompoundBrandStroke: foreground,
      colorCompoundBrandStrokeHover: hover,
      colorCompoundBrandStrokePressed: pressed,
      colorNeutralBackgroundAlpha2: nativeMica ? micaCard : neutral.colorNeutralBackground2,
      colorNeutralStroke1: stroke,
      colorNeutralStroke1Hover: strokeActive,
      colorNeutralStroke1Pressed: strokeActive,
      colorNeutralStroke1Selected: strokeActive,
      colorNeutralStrokeAlpha: nativeMica ? dark ? '#00000019' : '#0000000f' : neutral.colorNeutralStroke2,
      colorNeutralStrokeAccessibleSelected: foreground,
      colorPaletteRedForeground1: semantic('#f38ba8'),
      colorPaletteGreenForeground1: semantic('#a6e3a1'),
      colorPaletteBlueForeground2: semantic(schemeColors.blue),
    },
    style: {
      '--window-surface': neutral.colorNeutralBackground3,
    } as CSSProperties,
  }
}
