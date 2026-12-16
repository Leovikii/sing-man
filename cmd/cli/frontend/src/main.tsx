import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { createRoot } from 'react-dom/client'
import { Checkbox, Field, Input, Spinner, type InputProps } from '@fluentui/react-components'
import { Button, PasswordVisibilityButton } from 'sing-ui/button'
import { translate, useDisplayLanguage } from 'sing-ui/language'
import { FrontendApp, SettingsMotion } from 'sing-ui'
import { AppearanceProvider } from 'sing-ui/appearance'
import { useSystemDark } from 'sing-ui/preferences'
import { authenticate, getIdentity, makeHost } from './client'
import logo from '../../../../ui/src/assets/sing-man.svg'
import './sign-in.css'

function PasswordInput({ showLabel, hideLabel, ...props }: InputProps & { showLabel: string; hideLabel: string }) {
  const [visible, setVisible] = useState(false)
  return <Input {...props} type={visible ? 'text' : 'password'} contentAfter={
    <PasswordVisibilityButton visible={visible} label={visible ? hideLabel : showLabel}
      onToggle={() => setVisible(value => !value)} />
  } />
}

type Identity = Awaited<ReturnType<typeof getIdentity>>

function BrowserEntry() {
  const [identity, setIdentity] = useState<Identity>()
  const [reset, setReset] = useState(false)
  const [loading, setLoading] = useState(true)
  const identityRequest = useRef<AbortController>(null)
  const client = useMemo(() => identity?.authenticated ? makeHost(identity, () => setReset(true)) : undefined, [identity])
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
    if (reset) return
    refreshIdentity()
    window.addEventListener('sing-man-sign-out', refreshIdentity)
    return () => {
      identityRequest.current?.abort()
      window.removeEventListener('sing-man-sign-out', refreshIdentity)
    }
  }, [refreshIdentity, reset])

  return <SettingsMotion visible key={client && !reset ? 'app' : 'sign-in'}>
    {client && !reset ? <div className="server-signed-in"><FrontendApp client={client} /></div>
      : <div className="server-entry"><SignIn {...{ identity, reset, loading, refreshIdentity, setIdentity }} /></div>}
  </SettingsMotion>
}

function SignIn({ identity, loading, reset, refreshIdentity, setIdentity }: {
  identity?: Identity
  loading: boolean
  reset: boolean
  refreshIdentity(): void
  setIdentity(value: Identity): void
}) {
  const [password, setPassword] = useState('')
  const [username, setUsername] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [remember, setRemember] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(false)
  const locale = useDisplayLanguage('system')
  const systemDark = useSystemDark()
  const t = (message: string) => translate(locale, message)
  const passwordLabels = { showLabel: t('Show password'), hideLabel: t('Hide password') }
  const setup = identity?.setupRequired === true
  const shortPassword = setup && password !== '' && [...password].length < 4
  const mismatch = confirmation !== '' && confirmation !== password
  const canSubmit = !busy && Boolean(username.trim() && password) && (!setup || (!shortPassword && confirmation === password))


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

  return <AppearanceProvider mode="system" systemDark={systemDark} scheme="blue">
    <main className="server-sign-in" lang={locale}>
      <section className="settings-card server-sign-in-card" aria-labelledby="server-sign-in-title">
        <header className="server-sign-in-heading">
          <img src={logo} width={24} height={24} alt="" />
          <h1 id="server-sign-in-title">{setup ? t('Set up administrator credentials') : 'Sing Man'}</h1>
        </header>
        {reset ? <p role="status">{t('WebUI stopped')}</p> : loading ? <Spinner label={t('Connecting…')} /> : !identity
          ? <div className="server-sign-in-form"><p role="alert">{t('Check your connection.')}</p>
            <Button className="server-sign-in-action" appearance="primary" onClick={refreshIdentity}>{t('Retry')}</Button></div>
          :
          <form className="server-sign-in-form" onSubmit={submit}>
            <Field label={t('Administrator username')}>
              <Input autoComplete="username" required readOnly={busy} value={username}
                onChange={(_, value) => { setUsername(value.value); setError(false) }} />
            </Field>
            <Field label={t('Admin password')} validationState={error || shortPassword ? 'error' : 'none'}
              validationMessage={shortPassword ? t('Use at least 4 characters') : error ? t(setup ? 'Could not set up credentials. Check the username and password.' : 'Sign-in failed. Try again.') : undefined}>
              <PasswordInput {...passwordLabels} autoComplete={setup ? 'new-password' : 'current-password'} value={password} readOnly={busy} required
                onChange={(_, value) => { setPassword(value.value); setError(false) }} />
            </Field>
            {setup && <Field label={t('Confirm password')} validationState={mismatch ? 'error' : 'none'}
              validationMessage={mismatch ? t('Passwords do not match') : undefined}>
              <PasswordInput {...passwordLabels} autoComplete="new-password" value={confirmation} readOnly={busy} required
                onChange={(_, value) => { setConfirmation(value.value); setError(false) }} />
            </Field>}
            <Checkbox label={t('Remember this device for 30 days')} checked={remember} disabled={busy}
              onChange={(_, value) => setRemember(value.checked === true)} />
            <Button className="server-sign-in-action" type="submit" appearance="primary" disabledFocusable={!canSubmit} aria-busy={busy}
              icon={busy ? <Spinner size="tiny" aria-hidden="true" /> : undefined}>{t(setup ? 'Create account' : 'Sign in')}</Button>
          </form>}
      </section>
    </main>
  </AppearanceProvider>
}

createRoot(document.getElementById('root')!).render(<BrowserEntry />)
