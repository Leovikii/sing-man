import { useEffect, useState } from 'react'
import { Checkbox, Spinner } from '@fluentui/react-components'
import { Button } from './Button'
import type { FrontendHost, LoopbackApp, LoopbackChange } from './host'
import { useLanguage } from './LanguageProvider'
import { ProductDialog } from './ProductDialog'
import { SettingsRow } from './SettingsLayout'

export function LoopbackSettings({ client, disabled }: {
  client: NonNullable<FrontendHost['loopbackExemptions']>
  disabled: boolean
}) {
  const { t } = useLanguage()
  const [open, setOpen] = useState(false)
  return <>
    <SettingsRow label={t('UWP loopback')}>
      <Button appearance="secondary" disabled={disabled} onClick={() => setOpen(true)}>{t('Edit')}</Button>
    </SettingsRow>
    {open && <LoopbackDialog client={client} close={() => setOpen(false)} />}
  </>
}

function LoopbackDialog({ client, close }: {
  client: NonNullable<FrontendHost['loopbackExemptions']>
  close(): void
}) {
  const { t } = useLanguage()
  const [apps, setApps] = useState<LoopbackApp[]>()
  const [selection, setSelection] = useState<Record<string, boolean>>({})
  const [revision, retry] = useState(0)
  const [saving, setSaving] = useState(false)
  const [readFailed, setReadFailed] = useState(false)
  const [saveFailed, setSaveFailed] = useState(false)

  useEffect(() => {
    let active = true
    client.read().then(value => {
      if (active) setApps(value)
    }, () => {
      if (active) setReadFailed(true)
    })
    return () => { active = false }
  }, [client, revision])

  const changes: LoopbackChange[] = (apps ?? []).flatMap(app => {
    const exempt = selection[app.sid]
    return exempt === undefined || exempt === app.exempt ? [] : [{ sid: app.sid, exempt }]
  })
  const reload = () => {
    setReadFailed(false)
    setApps(undefined)
    setSelection({})
    retry(value => value + 1)
  }
  const save = async () => {
    setSaving(true)
    setSaveFailed(false)
    try {
      await client.save(changes)
      close()
    } catch {
      setSaveFailed(true)
      reload()
      setSaving(false)
    }
  }

  return <ProductDialog open title={t('UWP loopback exemption')} closeLabel={t('Close')}
    busy={saving} onOpenChange={value => { if (!value) close() }} footer={<>
      <Button appearance="primary" disabled={saving || !changes.length} onClick={() => void save()}>{t('Save')}</Button>
      <Button appearance="secondary" disabled={saving} onClick={close}>{t('Cancel')}</Button>
    </>}>
    {saveFailed && <p role="alert">{t('Could not save UWP loopback exemptions.')}</p>}
    {readFailed ? <><p role="alert">{t('Could not read UWP loopback exemptions.')}</p>
      <Button onClick={reload}>{t('Retry')}</Button></> : !apps ? <Spinner label={t('Loading UWP applications…')} />
      : apps.length ? <div className="loopback-apps">
        {[...apps].sort((left, right) => left.name.localeCompare(right.name)).map(app =>
          <Checkbox key={app.sid} checked={selection[app.sid] ?? app.exempt} disabled={saving}
            onChange={(_, data) => setSelection(previous => ({ ...previous, [app.sid]: data.checked === true }))}
            label={<>{app.name}{app.packageName && app.packageName !== app.name && <small>{app.packageName}</small>}</>} />)}
      </div> : <p>{t('No UWP applications found')}</p>}
  </ProductDialog>
}
