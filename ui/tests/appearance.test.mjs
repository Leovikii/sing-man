import assert from 'node:assert/strict'
import test from 'node:test'
import { colorSchemes, createAppearanceTheme, schemeColors } from '../src/ui/catppuccin.ts'
import { luminance } from '../src/ui/theme.ts'

function assertContrast(first, second, minimum, label) {
  const [darker, lighter] = [luminance(first), luminance(second)].sort((a, b) => a - b)
  assert.ok((lighter + 0.05) / (darker + 0.05) >= minimum, `${label}: ${first} on ${second}`)
}

test('Mica uses the Windows card fill and retains the current palette for opaque surfaces', () => {
  for (const dark of [false, true]) {
    for (const scheme of colorSchemes) {
      const { theme, style } = createAppearanceTheme(scheme, dark, true)
      const fallback = createAppearanceTheme(scheme, dark)
      assert.equal(theme.colorNeutralBackgroundAlpha2, dark ? '#3a3a3a4c' : '#ffffff80')
      assert.equal(theme.colorNeutralStrokeAlpha, dark ? '#00000019' : '#0000000f')
      assert.equal(theme.colorNeutralBackground1, fallback.theme.colorNeutralBackground1)
      assert.equal(theme.colorBrandBackground, fallback.theme.colorBrandBackground)
      assert.deepEqual(style, fallback.style)
    }
  }
})

test('Mocha accents share two neutral palettes and meet contrast for text, boundaries and focus', () => {
  const palettes = []
  for (const dark of [true, false]) {
    const accents = new Set()
    const palette = new Set()
    for (const scheme of colorSchemes) {
      const { theme, style } = createAppearanceTheme(scheme, dark)
      const window = style['--window-surface']
      const states = ['', 'Hover', 'Pressed', 'Selected']
      const surfaces = [window, theme.colorNeutralBackground2,
        ...states.map(state => theme[`colorNeutralBackground1${state}`]),
        ...states.slice(1).map(state => theme[`colorSubtleBackground${state}`])]
      const neutralTokens = ['colorNeutralForeground1', 'colorNeutralForeground2', 'colorNeutralForeground3',
        'colorNeutralStroke1', 'colorNeutralStroke2', 'colorNeutralStroke3', 'colorStrokeFocus2']
      const neutrals = [...surfaces, ...neutralTokens.map(token => theme[token])]
      for (const value of neutrals) assert.match(value, /^#([a-f\d]{2})\1\1$/i)
      palette.add(neutrals.join(','))
      accents.add(theme.colorBrandBackground)
      assert.ok(dark ? luminance(window) < 0.04 : luminance(window) > 0.75)
      assert.equal(theme.colorNeutralBackgroundAlpha2, theme.colorNeutralBackground2)
      if (dark) assert.equal(theme.colorBrandBackground, schemeColors[scheme])

      assert.equal(new Set(states.map(state => theme[`colorBrandBackground${state}`])).size, states.length)
      for (const state of states) {
        const fill = theme[`colorBrandBackground${state}`]
        const control = theme[`colorNeutralBackground1${state}`]
        assertContrast(theme.colorNeutralForegroundOnBrand, fill, 4.5, `${scheme} primary ${state}`)
        assertContrast(theme.colorNeutralForeground1, control, 4.5, `${scheme} control ${state}`)
        assertContrast(theme[`colorBrandForegroundLink${state}`], control, 4.5, `${scheme} link ${state}`)
        assertContrast(theme.colorStrokeFocus2, control, 3, `${scheme} focus ${state}`)
        const [stroke, surface] = [theme[`colorNeutralStroke1${state}`], control].map(luminance).sort((a, b) => a - b)
        assert.ok((surface + .05) / (stroke + .05) < 2, `${scheme} ordinary button stroke ${state}`)
        assertContrast(theme[`colorNeutralStrokeAccessible${state === 'Selected' ? '' : state}`], control, 3, `${scheme} field border ${state}`)
      }
      for (const surface of [window, theme.colorNeutralBackground1, theme.colorNeutralBackground2]) {
        for (const ink of [theme.colorNeutralForeground1, theme.colorNeutralForeground2, theme.colorNeutralForeground3, theme.colorPaletteRedForeground1]) {
          assertContrast(ink, surface, 4.5, scheme)
        }
        assertContrast(theme.colorNeutralStrokeAccessible, surface, 3, `${scheme} control boundary`)
        assertContrast(theme.colorCompoundBrandBackground, surface, 3, `${scheme} selected control`)
      }
      assertContrast(theme.colorNeutralForegroundInverted, theme.colorCompoundBrandBackground, 3, `${scheme} switch thumb`)
      assertContrast(theme.colorBrandForeground1, theme.colorNeutralBackground1, 3, `${scheme} selected mode marker`)
      for (const state of ['', 'Hover', 'Pressed']) {
        assertContrast(theme.colorNeutralForegroundStaticInverted, theme[`colorStatusDangerBackground3${state}`], 4.5, `delete ${state}`)
      }
    }
    assert.equal(palette.size, 1)
    assert.equal(accents.size, colorSchemes.length)
    palettes.push([...palette][0])
  }
  assert.notEqual(...palettes)
})
