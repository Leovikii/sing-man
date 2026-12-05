import type { InboundOverrideState } from './host'
import { useLanguage } from './LanguageProvider'
import { SettingsSwitch } from './SettingsLayout'

export function InboundOverrideSettings({ state, disabled = false, busy = false, onChange }: {
  state: InboundOverrideState
  disabled?: boolean
  busy?: boolean
  onChange(enabled: boolean): void
}) {
  const { t } = useLanguage()
  return <SettingsSwitch label={t('Override inbounds')} aria-busy={busy || undefined} checked={state.enabled}
    disabledFocusable={disabled || busy} onChange={(_, data) => { if (!disabled && !busy) onChange(data.checked) }} />
}
