import { useEffect, useRef, useState } from 'react'
import { Button, useEventCallback } from '@fluentui/react-components'
import { ArrowLeft16Regular, Code16Regular } from '@fluentui/react-icons'
import { SettingsCard } from 'sing-ui/settings'
import { ConfigPortOverride, type ConfigPortOverrideProps } from 'sing-ui/service-shell'
import { useLanguage } from 'sing-ui/language'
import * as Backend from '../api/backend'
import { useApp } from '../state/AppContext'
import { DesktopOverrides } from './SettingsPage'

export function DesktopConfiguration({ onPreview, onEdit, portOverride }: {
  onPreview(): void
  onEdit(): void
  portOverride: ConfigPortOverrideProps
}) {
  const app = useApp()
  const { t } = useLanguage()
  return <div className="service-settings-page">
    <SettingsCard title={t("Current profile")} icon={<Code16Regular aria-hidden="true" />}>
      <div className="service-current-profile">
        <span>{app.activeProfile?.name || t('No profile selected')}</span>
        <div className="service-settings-actions">
          <Button appearance="secondary" onClick={onPreview} disabled={!app.activeProfile}>{t("Preview")}</Button>
          <Button appearance="secondary" onClick={onEdit} disabled={app.isProcessing}>{t("Manage profiles")}</Button>
        </div>
      </div>
    </SettingsCard>
    <DesktopOverrides ports={<ConfigPortOverride {...portOverride}
      disabled={portOverride.disabled || app.isProcessing || app.isModeSaving || app.isSavingProfiles} />} />
  </div>
}

export function useDesktopPortOverride(): ConfigPortOverrideProps {
  const app = useApp()
  const id = app.activeProfile?.id
  const updated = app.activeProfile?.updated
  const [result, setResult] = useState<{ id: string; updated?: string; enabled: boolean | null; error?: string }>()
  const [failure, setFailure] = useState<{ id: string; updated?: string; message: string }>()
  const [busy, setBusy] = useState(false)
  const writing = useRef(false)
  const current = result?.id === id && result?.updated === updated ? result : undefined
  const disabled = !app.initialized || !app.coreExists
  useEffect(() => {
    if (!id || !app.initialized || busy) return
    let active = true
    void Backend.GetUnrestrictedPorts(id).then(enabled => {
      if (active) setResult({ id, updated, enabled })
    }).catch(() => {
      if (active) setResult({ id, updated, enabled: null, error: 'Could not check port override' })
    })
    return () => { active = false }
  }, [id, updated, app.initialized, busy])

  const apply = useEventCallback(async (checked: boolean) => {
    if (!id || writing.current || disabled || app.isProcessing || app.isModeSaving || app.isSavingProfiles) return
    if (typeof current?.enabled !== 'boolean' || current.enabled === checked) return
    writing.current = true
    setBusy(true)
    setFailure(undefined)
    try {
      await Backend.SetUnrestrictedPorts(id, checked)
      setResult(value => value?.id === id && value.updated === updated ? { id, updated, enabled: checked } : value)
    } catch (error) {
      setFailure({ id, updated, message: error instanceof Error ? error.message : String(error) })
    } finally {
      writing.current = false
      setBusy(false)
    }
  })
  const error = failure?.id === id && failure?.updated === updated ? failure?.message : current?.error
  return { enabled: current?.enabled, busy, disabled, error: error ?? '', onChange: apply }
}

export function ConfigurationBack({ onBack }: { onBack(): void }) {
  const { t } = useLanguage()
  return <div className="service-settings-actions"><Button appearance="subtle" icon={<ArrowLeft16Regular />} onClick={onBack}>{t("Back to configuration")}</Button></div>
}
