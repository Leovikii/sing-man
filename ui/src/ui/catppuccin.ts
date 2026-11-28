import type { CSSProperties } from 'react'
import type { Theme } from '@fluentui/react-components'
import { brandButtonStyle, brandRamp, createWinBoxTheme } from './theme.ts'
import type { ColorScheme } from './types'

// Catppuccin palette v1.8.0 · https://catppuccin.com/palette/
const mocha = {
  pink: '#f5c2e7', mauve: '#cba6f7', blue: '#89b4fa', red: '#f38ba8', green: '#a6e3a1', peach: '#fab387',
  text: '#cdd6f4', subtext1: '#bac2de', subtext0: '#a6adc8', surface0: '#313244', surface1: '#45475a', surface2: '#585b70',
  base: '#1e1e2e', mantle: '#181825', crust: '#11111b', overlay2: '#9399b2',
}

function mix(first: string, second: string, amount: number) {
  const channels = [1, 3, 5].map(index => {
    const start = Number.parseInt(first.slice(index, index + 2), 16)
    const end = Number.parseInt(second.slice(index, index + 2), 16)
    return Math.round(start + (end - start) * amount).toString(16).padStart(2, '0')
  })
  return `#${channels.join('')}`
}

function lightSurfaces(accent: string) {
  return {
    ...mocha,
    text: mocha.base,
    subtext1: mocha.surface2,
    subtext0: mocha.surface2,
    base: mix('#ffffff', accent, .05),
    mantle: mix('#f6f7fb', accent, .15),
    crust: mix('#eceef5', accent, .18),
    surface0: mix('#e6e9f2', accent, .24),
    surface1: mix('#d6dbea', accent, .22),
    surface2: mix('#aab1c6', accent, .18),
    overlay2: mix(mocha.overlay2, mocha.base, .27),
  }
}

function semanticColor(color: string, dark: boolean) {
  return dark ? color : brandRamp(color)[60]
}

export function catppuccinTraffic(dark: boolean) {
  return { upload: semanticColor(mocha.green, dark), download: semanticColor(mocha.blue, dark) }
}

function brandColors(accent: string, dark: boolean) {
  const foreground = semanticColor(accent, dark)
  return {
    background: accent,
    hover: mix(accent, dark ? '#ffffff' : mocha.base, dark ? .24 : .10),
    pressed: mix(accent, mocha.base, dark ? .20 : .22),
    foreground,
    onBrand: mocha.crust,
  }
}

export function catppuccinStopStyle(dark: boolean, nativeMica = false): CSSProperties {
  if (nativeMica) return brandButtonStyle('#d13438', dark)
  const brand = brandColors(mocha.red, dark)
  return {
    '--colorBrandBackground': brand.background,
    '--colorBrandBackgroundHover': brand.hover,
    '--colorBrandBackgroundPressed': brand.pressed,
    '--colorNeutralForegroundOnBrand': brand.onBrand,
  } as CSSProperties
}

export function createAppearanceTheme(scheme: ColorScheme, dark: boolean, nativeMica = false): { theme: Theme; style?: CSSProperties } {
  const accent = mocha[scheme]
  const colors = dark ? mocha : lightSurfaces(accent)
  const brand = brandColors(accent, dark)
  const semantic = (color: string) => semanticColor(color, dark)
  const traffic = catppuccinTraffic(dark)
  const theme = createWinBoxTheme(accent, dark)
  const accentTokens = {
    colorNeutralForegroundOnBrand: brand.onBrand,
    colorBrandBackground: brand.background,
    colorBrandBackgroundHover: brand.hover,
    colorBrandBackgroundPressed: brand.pressed,
    colorBrandBackgroundSelected: brand.background,
    colorBrandForeground1: brand.foreground,
    colorBrandForegroundLink: brand.foreground,
    colorCompoundBrandBackground: brand.foreground,
    colorCompoundBrandBackgroundHover: dark ? brand.hover : semantic(brand.hover),
    colorCompoundBrandBackgroundPressed: dark ? brand.pressed : semantic(brand.pressed),
    colorCompoundBrandForeground1: brand.foreground,
    colorCompoundBrandStroke: brand.foreground,
  }
  if (nativeMica) {
    // WinUI 3 LayerFillColorDefaultBrush and CardStrokeColorDefault, in CSS channel order.
    const fill = dark ? '#3a3a3a4c' : '#ffffff80'
    const native = createWinBoxTheme('#0090ff', dark)
    const brandTokens = Object.fromEntries(Object.entries(theme).filter(([name]) => /^color(Compound)?Brand/.test(name)))
    return { theme: {
      ...native, ...brandTokens, ...accentTokens,
      colorNeutralBackground2: fill,
      colorNeutralBackgroundAlpha2: fill,
      colorNeutralStrokeAlpha: dark ? '#00000019' : '#0000000f',
      colorNeutralStrokeAccessibleSelected: native.colorNeutralStrokeAccessible,
    } }
  }
  return {
    theme: {
      ...theme,
      ...accentTokens,
      colorNeutralBackground1: colors.base,
      colorNeutralBackground1Hover: colors.surface0,
      colorNeutralBackground1Pressed: colors.surface1,
      colorNeutralBackground1Selected: colors.surface0,
      colorNeutralBackground2: colors.base,
      colorNeutralBackground3: colors.mantle,
      colorNeutralBackgroundAlpha2: `${colors.base}f5`,
      colorNeutralForeground1: colors.text,
      colorNeutralForeground2: colors.subtext1,
      colorNeutralForeground3: colors.subtext0,
      colorNeutralStroke1: colors.surface2,
      colorNeutralStroke1Hover: colors.overlay2,
      colorNeutralStroke1Pressed: colors.overlay2,
      colorNeutralStroke1Selected: colors.overlay2,
      colorNeutralStroke2: colors.surface1,
      colorNeutralStroke3: colors.surface0,
      colorNeutralStrokeAlpha: colors.surface0,
      colorNeutralStrokeAccessible: colors.overlay2,
      colorStrokeFocus2: brand.foreground,
      colorPaletteRedForeground1: semantic(colors.red),
      colorPaletteGreenForeground1: traffic.upload,
      colorPaletteBlueForeground2: traffic.download,
    },
    style: {
      '--preview-surface': colors.crust,
      '--window-surface': colors.mantle,
      '--status-error': semantic(colors.red),
      '--status-warning': semantic(colors.peach),
      '--status-standby': semantic(colors.mauve),
      '--status-offline': colors.subtext1,
      '--status-proxy': traffic.upload,
      '--status-tun': traffic.download,
      '--status-mixed': semantic(colors.pink),
    } as CSSProperties,
  }
}
