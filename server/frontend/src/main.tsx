import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { createRoot } from 'react-dom/client'
import { Field, Input, Spinner } from '@fluentui/react-components'
import { Button } from 'sing-ui/button'
import { SettingsCard } from 'sing-ui/settings'
import { translate, useDisplayLanguage } from 'sing-ui/language'
import { FrontendApp } from 'sing-ui'
import { AppearanceProvider } from 'sing-ui/appearance'
import { useSystemDark } from 'sing-ui/preferences'
import { getIdentity, login, makeHost } from './client'
import './sign-in.css'

function BrowserEntry() {
  const [identity, setIdentity] = useState<Awaited<ReturnType<typeof getIdentity>>>()
  const [password, setPassword] = useState('')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(false)
  const client = useMemo(() => identity?.authenticated ? makeHost(identity) : undefined, [identity])
  const locale = useDisplayLanguage('system')
  const systemDark = useSystemDark()
  const t = (message: string) => translate(locale, message)
  const refreshIdentity = () => {
    setLoading(true)
    void getIdentity().then(setIdentity).catch(() => setIdentity(undefined)).finally(() => setLoading(false))
  }
  useEffect(() => {
    refreshIdentity()
    window.addEventListener('sing-man-sign-out', refreshIdentity)
    return () => window.removeEventListener('sing-man-sign-out', refreshIdentity)
  }, [])

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setBusy(true)
    setError(false)
    try { setIdentity(await login(password)); setPassword('') }
    catch { setError(true) }
    finally { setBusy(false) }
  }

  if (client) return <FrontendApp client={client} />
  return <AppearanceProvider mode="system" systemDark={systemDark} scheme="blue">
    <main className="server-sign-in" lang={locale}>
      {loading ? <Spinner label={t('Connecting…')} /> : !identity
        ? <Button appearance="primary" onClick={refreshIdentity}>{t('Retry')}</Button>
        : <SettingsCard title="Sing Man" icon={null}>
          <form className="server-sign-in-form" onSubmit={submit}>
            <Field label={t('Admin password')} validationState={error ? 'error' : 'none'}
              validationMessage={error ? t('Sign-in failed. Try again.') : undefined}>
              <Input type="password" autoComplete="current-password" value={password} required
                onChange={(_, value) => setPassword(value.value)} />
            </Field>
            <Button type="submit" appearance="primary" disabled={busy || !password}>{t('Sign in')}</Button>
          </form>
        </SettingsCard>}
    </main>
  </AppearanceProvider>
}

createRoot(document.getElementById('root')!).render(<BrowserEntry />)
