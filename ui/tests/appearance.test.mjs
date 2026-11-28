import assert from 'node:assert/strict'
import test from 'node:test'
import { catppuccinStopStyle, createAppearanceTheme } from '../src/ui/catppuccin.ts'
import { luminance } from '../src/ui/theme.ts'

function contrast(first, second) {
  const [darker, lighter] = [luminance(first), luminance(second)].sort((a, b) => a - b)
  return (lighter + 0.05) / (darker + 0.05)
}

test('on Windows Mica, selecting a color changes accent tokens only', () => {
  for (const dark of [false, true]) {
    const variants = ['pink', 'mauve', 'blue'].map(scheme => createAppearanceTheme(scheme, dark, true))
    const neutral = theme => Object.fromEntries(Object.entries(theme).filter(([key]) => key.startsWith('colorNeutral') && !key.includes('Brand')))
    for (const { theme, style } of variants) {
      assert.deepEqual(neutral(theme), neutral(variants[0].theme))
      assert.equal(theme.colorNeutralBackground2, dark ? '#3a3a3a4c' : '#ffffff80')
      assert.equal(theme.colorNeutralBackgroundAlpha2, theme.colorNeutralBackground2)
      assert.equal(style, undefined)
    }
    assert.equal(new Set(variants.map(({ theme }) => theme.colorBrandBackground)).size, 3)
  }
})

test('each Mocha accent works in dark and light themes with readable controls', () => {
  for (const dark of [true, false]) {
    const stop = catppuccinStopStyle(dark)
    const lightSurfaces = new Set()
    for (const [scheme, accent] of [['pink', '#f5c2e7'], ['mauve', '#cba6f7'], ['blue', '#89b4fa']]) {
      const { theme, style } = createAppearanceTheme(scheme, dark)
      if (dark) {
        assert.equal(theme.colorNeutralBackground2, '#1e1e2e')
        assert.equal(style['--window-surface'], '#181825')
      } else {
        assert.ok(luminance(theme.colorNeutralBackground2) > 0.85)
        lightSurfaces.add(theme.colorNeutralBackground2)
      }
      assert.equal(theme.colorBrandBackground, accent)
      for (const key of ['colorBrandBackground', 'colorBrandBackgroundHover', 'colorBrandBackgroundPressed']) {
        assert.ok(contrast(theme.colorNeutralForegroundOnBrand, theme[key]) >= 4.5, key)
        assert.ok(contrast(stop['--colorNeutralForegroundOnBrand'], stop[`--${key}`]) >= 4.5, key)
      }
      for (const foreground of [theme.colorNeutralForeground1, theme.colorNeutralForeground2, theme.colorBrandForeground1, style['--status-warning']]) {
        assert.ok(contrast(foreground, theme.colorNeutralBackground2) >= 4.5, foreground)
      }
    }
    if (!dark) assert.equal(lightSurfaces.size, 3)
  }
})
