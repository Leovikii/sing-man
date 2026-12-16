import { useEffect, useMemo, useRef, useState } from 'react'
import { Checkbox, Input, Spinner } from '@fluentui/react-components'
import { Button, SettingsAction } from './Button'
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
      <SettingsAction disabled={disabled} onClick={() => setOpen(true)}>{t('Edit')}</SettingsAction>
    </SettingsRow>
    <LoopbackDialog client={client} open={open} close={() => setOpen(false)} />
  </>
}

function LoopbackDialog({ client, open, close }: {
  client: NonNullable<FrontendHost['loopbackExemptions']>
  open: boolean
  close(): void
}) {
  const { t } = useLanguage()
  const [apps, setApps] = useState<LoopbackApp[]>()
  const [selection, setSelection] = useState<Record<string, boolean>>({})
  const [revision, retry] = useState(0)
  const [saving, setSaving] = useState(false)
  const [readFailed, setReadFailed] = useState(false)
  const [saveFailed, setSaveFailed] = useState(false)
  const [search, setSearch] = useState('')
  const epoch = useRef(0)
  const visibleApps = useMemo(() => {
    const query = search.trim().toLocaleLowerCase()
    return (apps ?? []).filter(app => `${app.name} ${app.packageName ?? ''}`.toLocaleLowerCase().includes(query))
      .sort((left, right) => left.name.localeCompare(right.name))
  }, [apps, search])

  useEffect(() => {
    if (!open) return
    const current = ++epoch.current
    setSaving(false)
    setApps(undefined)
    setSelection({})
    setReadFailed(false)
    setSaveFailed(false)
    setSearch('')
    client.read().then(value => {
      if (epoch.current === current) setApps(value)
    }, () => {
      if (epoch.current === current) setReadFailed(true)
    })
    return () => { epoch.current++ }
  }, [client, open, revision])

  const changes: LoopbackChange[] = (apps ?? []).flatMap(app => {
    const exempt = selection[app.sid]
    return exempt === undefined || exempt === app.exempt ? [] : [{ sid: app.sid, exempt }]
  })
  const reload = () => {
    retry(value => value + 1)
  }
  const selectVisible = (exempt: boolean) => setSelection(previous => ({ ...previous, ...Object.fromEntries(visibleApps.map(app => [app.sid, exempt])) }))
  const save = async () => {
    const current = epoch.current
    setSaving(true)
    setSaveFailed(false)
    try {
      await client.save(changes)
      if (epoch.current === current) close()
    } catch {
      if (epoch.current === current) setSaveFailed(true)
    } finally {
      if (epoch.current === current) setSaving(false)
    }
  }

  return <ProductDialog open={open} title={t('UWP loopback exemption')} closeLabel={t('Close')}
    busy={saving} dirty={changes.length > 0} onOpenChange={value => { if (!value) close() }} footer={<>
      <Button appearance="secondary" disabled={saving} onClick={close}>{t('Cancel')}</Button>
      <Button appearance="primary" disabled={saving || !changes.length} onClick={() => void save()}>{t('Save')}</Button>
    </>}>
    {saveFailed && <p role="alert">{t('Could not save UWP loopback exemptions.')}</p>}
    {readFailed ? <><p role="alert">{t('Could not read UWP loopback exemptions.')}</p>
      <Button onClick={reload}>{t('Retry')}</Button></> : !apps ? <Spinner label={t('Loading UWP applications…')} />
      : apps.length ? <><Input value={search} onChange={(_, data) => setSearch(data.value)}
        disabled={saving} aria-label={t('Search applications')} placeholder={t('Search applications')} />
      <div className="loopback-actions">
        <Button size="small" disabled={saving || !visibleApps.length} onClick={() => selectVisible(true)}>{t('All')}</Button>
        <Button size="small" disabled={saving || !visibleApps.length} onClick={() => selectVisible(false)}>{t('None')}</Button>
        <span>{t('Selected')} {apps.filter(app => selection[app.sid] ?? app.exempt).length}</span>
      </div>
      <div className="loopback-apps">
        {visibleApps.map(app =>
          <Checkbox key={app.sid} checked={selection[app.sid] ?? app.exempt} disabled={saving}
            onChange={(_, data) => setSelection(previous => ({ ...previous, [app.sid]: data.checked === true }))}
            label={<>{app.name}{app.packageName && app.packageName !== app.name && <small>{app.packageName}</small>}</>} />)}
      </div>
      {!visibleApps.length && <p role="status">{t('No matching applications')}</p>}</> : <p>{t('No UWP applications found')}</p>}
  </ProductDialog>
}
