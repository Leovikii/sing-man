import { Field, Select } from '@fluentui/react-components'
import { useEffect, useMemo, useState } from 'react'
import { AppearanceProvider } from '../ui/AppearanceProvider'
import { ServiceHostWindow } from '../ui/ServiceHostWindow'
import { LanguageProvider } from '../ui/LanguageProvider'
import { uiText } from '../ui/text'
import type { ThemeMode, View } from '../ui/types'
import { themes, useAppearance } from '../ui/useAppearance'
import { createMockHost } from './mockHost'
import type { Scenario } from './model'

const scenarios: readonly Scenario[] = ['standby', 'running', 'start-failure', 'update-failure', 'unavailable', 'config-missing', 'recovery-failure']

function previewView(): View {
  const query = new URLSearchParams(location.search).get('view')
  if (query === 'web' || query === 'desktop' || query === 'compare') return query
  return matchMedia('(min-width: 901px)').matches ? 'compare' : 'web'
}

export function PreviewApp() {
  const [view, setView] = useState(previewView)
  const [scenario, setScenario] = useState<Scenario>('standby')
  const appearance = useAppearance()
  const { locale } = appearance
  const text = uiText[locale]
  const preview = text.preview
  const desktop = useMemo(() => createMockHost('desktop', scenario), [scenario])
  const web = useMemo(() => createMockHost('web', scenario), [scenario])

  useEffect(() => {
    document.title = preview.title
  }, [preview.title])

  return <AppearanceProvider mode={appearance.theme} systemDark={appearance.systemDark} scheme={appearance.scheme}>
    <LanguageProvider value={appearance}><main className="preview" aria-label={preview.title}>
      <div className="preview-tools" aria-label={preview.settings}>
        <Field label={preview.view} orientation="horizontal">
          <Select value={view} onChange={(_, data) => setView(data.value as View)}>
            <option value="compare">{preview.compare}</option><option value="web">{preview.web}</option><option value="desktop">{preview.desktop}</option>
          </Select>
        </Field>
        <Field label={text.appearance} orientation="horizontal">
          <Select value={appearance.theme} onChange={(_, data) => appearance.onTheme(data.value as ThemeMode)}>
            {themes.map(value => <option key={value} value={value}>{text[value]}</option>)}
          </Select>
        </Field>
        <Field label={preview.scenario} orientation="horizontal">
          <Select value={scenario} onChange={(_, data) => setScenario(data.value as Scenario)}>
            {scenarios.map(value => <option key={value} value={value}>{preview.scenarios[value]}</option>)}
          </Select>
        </Field>
      </div>
      <div className={`preview-windows view-${view}`}>
        <section className="preview-slot" hidden={view === 'web'} aria-label={preview.desktop}>
          {view === 'compare' && <h2 className="preview-label">{preview.desktop}</h2>}
          <ServiceHostWindow key={`desktop-${scenario}`} client={desktop} active={view !== 'web'} {...appearance} />
        </section>
        <section className="preview-slot" hidden={view === 'desktop'} aria-label={preview.web}>
          {view === 'compare' && <h2 className="preview-label">{preview.web}</h2>}
          <ServiceHostWindow key={`web-${scenario}`} client={web} active={view !== 'desktop'} {...appearance} />
        </section>
      </div>
    </main></LanguageProvider>
  </AppearanceProvider>
}
