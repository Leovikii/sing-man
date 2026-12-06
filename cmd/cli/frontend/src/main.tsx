import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { createRoot } from 'react-dom/client'
import { Checkbox, Field, Input, Spinner } from '@fluentui/react-components'
import { Button } from 'sing-ui/button'
import { SettingsCard } from 'sing-ui/settings'
import { translate, useDisplayLanguage } from 'sing-ui/language'
import { FrontendApp } from 'sing-ui'
import { AppearanceProvider } from 'sing-ui/appearance'
import { useSystemDark } from 'sing-ui/preferences'
import { authenticate, getIdentity, makeHost } from './client'
import './sign-in.css'

function BrowserEntry() {
  const [identity, setIdentity] = useState<Awaited<ReturnType<typeof getIdentity>>>()
  const [password, setPassword] = useState('')
  const [username, setUsername] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [remember, setRemember] = useState(true)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(false)
  const identityRequest = useRef<AbortController>(null)
  const client = useMemo(() => identity?.authenticated ? makeHost(identity) : undefined, [identity])
  const locale = useDisplayLanguage('system')
  const systemDark = useSystemDark()
  const t = (message: string) => translate(locale, message)
  const setup = identity?.setupRequired === true
  const shortPassword = setup && password !== '' && [...password].length < 4
  const canSubmit = !busy && Boolean(username.trim() && password) && (!setup || (!shortPassword && confirmation === password))
  const refreshIdentity = useCallback(() => {
    identityRequest.current?.abort()
    const current = new AbortController()
    identityRequest.current = current
    setLoading(true)
    void getIdentity(current.signal).then(value => {
      if (!current.signal.aborted) setIdentity(value)
    }).catch(() => {
      if (!current.signal.aborted) setIdentity(undefined)
    }).finally(() => {
      if (!current.signal.aborted) setLoading(false)
    })
  }, [])
  useEffect(() => {
    refreshIdentity()
    window.addEventListener('sing-man-sign-out', refreshIdentity)
    return () => {
      identityRequest.current?.abort()
      window.removeEventListener('sing-man-sign-out', refreshIdentity)
    }
  }, [refreshIdentity])

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!canSubmit) return
    setBusy(true)
    setError(false)
    try {
      setIdentity(await authenticate(setup ? 'setup' : 'login', username, password, remember))
      setPassword('')
      setConfirmation('')
    } catch {
      setError(true)
    }
    finally { setBusy(false) }
  }

  if (client) return <div className="server-signed-in"><FrontendApp client={client} /></div>
  return <AppearanceProvider mode="system" systemDark={systemDark} scheme="blue">
    <main className="server-sign-in" lang={locale}>
      {loading ? <Spinner label={t('Connecting…')} /> : !identity
        ? <><p role="alert">{t('Check your connection.')}</p>
          <Button appearance="primary" onClick={refreshIdentity}>{t('Retry')}</Button></>
        : <SettingsCard title={setup ? t('Set up administrator credentials') : 'Sing Man'} icon={null}>
          <form className="server-sign-in-form" onSubmit={submit}>
            <Field label={t('Administrator username')}>
              <Input autoComplete="username" required readOnly={busy} value={username}
                onChange={(_, value) => { setUsername(value.value); setError(false) }} />
            </Field>
            <Field label={t('Admin password')} validationState={error || shortPassword ? 'error' : 'none'}
              validationMessage={shortPassword ? t('Use at least 4 characters') : error ? t(setup ? 'Could not set up credentials. Check the username and password.' : 'Sign-in failed. Try again.') : undefined}>
              <Input type="password" autoComplete={setup ? 'new-password' : 'current-password'} value={password} readOnly={busy} required
                onChange={(_, value) => { setPassword(value.value); setError(false) }} />
            </Field>
            {setup && <Field label={t('Confirm password')} validationMessage={confirmation && confirmation !== password ? t('Passwords do not match') : undefined}>
              <Input type="password" autoComplete="new-password" value={confirmation} readOnly={busy} required
                onChange={(_, value) => { setConfirmation(value.value); setError(false) }} />
            </Field>}
            <Checkbox label={t('Remember this device for 30 days')} checked={remember} disabled={busy}
              onChange={(_, value) => setRemember(value.checked === true)} />
            <Button type="submit" appearance="primary" disabledFocusable={!canSubmit} aria-busy={busy}
              icon={busy ? <Spinner size="tiny" aria-hidden="true" /> : undefined}>{t(setup ? 'Create account' : 'Sign in')}</Button>
          </form>
        </SettingsCard>}
    </main>
  </AppearanceProvider>
}

createRoot(document.getElementById('root')!).render(<BrowserEntry />)
