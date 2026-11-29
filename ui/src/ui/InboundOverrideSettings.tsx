import { Button } from '@fluentui/react-components'
import { Edit16Regular } from '@fluentui/react-icons'
import type { ReactNode } from 'react'
import type { InboundOverrideState } from './host'
import { useLanguage } from './LanguageProvider'
import { ExpandMotion } from './motion'
import { SettingsRow, SettingsSwitch } from './SettingsLayout'

export function InboundOverrideSettings({ state, disabled = false, busy = false, onChange, onEdit, children }: {
  state: InboundOverrideState
  disabled?: boolean
  busy?: boolean
  onChange(enabled: boolean): void
  onEdit?: () => void
  children?: ReactNode
}) {
  const { t } = useLanguage()
  return <>
    {state.editable && <SettingsSwitch label={t('Override inbounds')} aria-busy={busy || undefined} checked={state.enabled}
      disabledFocusable={disabled || busy} onChange={(_, data) => { if (!disabled && !busy) onChange(data.checked) }} />}
    {(onEdit || children) && <ExpandMotion visible={state.enabled} unmountOnExit>
      <div className="expand-content" inert={!state.enabled} aria-hidden={!state.enabled}>
        {onEdit && <SettingsRow label={t('Inbound config')}>
          <Button appearance="secondary" size="small" icon={<Edit16Regular />} disabled={disabled || busy}
            onClick={onEdit}>{t('Edit')}</Button>
        </SettingsRow>}
        {children}
      </div>
    </ExpandMotion>}
  </>
}
