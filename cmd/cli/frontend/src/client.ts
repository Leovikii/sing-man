import { HostError, type AppearancePreferences, type FrontendHost, type HostSnapshot } from 'sing-ui'

type Identity = { platform: string; version: string; authenticated: boolean }

export async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const reply = await fetch(`/api/v1/${path}`, {
    ...options,
    headers: options?.body ? { 'Content-Type': 'application/json' } : undefined,
    signal: options?.signal ? AbortSignal.any([options.signal, AbortSignal.timeout(90000)]) : AbortSignal.timeout(90000),
  })
  if (reply.status === 401 && path !== 'login') {
    window.dispatchEvent(new Event('sing-man-sign-out'))
    throw new HostError('operationFailed')
  }
  if (!reply.ok) throw new HostError('operationFailed')
  return reply.json() as Promise<T>
}

export const getIdentity = () => request<Identity>('identity')

export async function login(password: string) {
  return request<Identity>('login', { method: 'POST', body: JSON.stringify({ password }) })
}

export function makeHost(identity: Identity): FrontendHost {
  let awaitingUpdate = false
  let dashboardWaitSince: number | undefined
  let checkedOnLoad = false
  let backgroundCheck: AbortController | undefined
  let invalidateSnapshot: (() => void) | undefined
  let schedulePoll: (() => void) | undefined
  const pollDelay = () => awaitingUpdate ? 1500 :
    dashboardWaitSince !== undefined && Date.now() - dashboardWaitSince < 30000 ? 3000 : 15000
  const track = (snapshot: HostSnapshot) => {
    const previousDelay = pollDelay()
    awaitingUpdate = Object.values(snapshot.updates ?? {}).some(update => update.state === 'updating')
    const awaitingDashboard = snapshot.status === 'running' &&
      (snapshot.dashboard.state === 'loading' || snapshot.dashboard.state === 'downloading')
    dashboardWaitSince = awaitingDashboard ? dashboardWaitSince ?? Date.now() : undefined
    if (previousDelay !== pollDelay()) schedulePoll?.()
    return snapshot
  }
  return {
    platform: identity.platform,
    appVersion: identity.version,
    preferences: {
      read: () => request<AppearancePreferences>('preferences'),
      save: async value => { await request('preferences', { method: 'PUT', body: JSON.stringify(value) }) },
    },
    read: async signal => {
      const snapshot = await request<HostSnapshot>('snapshot', { signal })
      if (signal.aborted) return snapshot
      track(snapshot)
      if (!checkedOnLoad && snapshot.updates?.app && snapshot.updates.app.state !== 'updating') {
        checkedOnLoad = true
        const check = new AbortController()
        backgroundCheck = check
        void request<{ refresh: boolean }>('commands', {
          method: 'POST', body: JSON.stringify({ kind: 'checkUpdate', target: 'app', background: true }), signal: check.signal,
        }).then(({ refresh }) => {
          if (refresh && !check.signal.aborted) invalidateSnapshot?.()
        }).catch(() => undefined).finally(() => {
          if (backgroundCheck === check) backgroundCheck = undefined
        })
      }
      if (snapshot.appVersion && snapshot.appVersion !== identity.version &&
          snapshot.updates?.app?.state !== 'updating') window.location.reload()
      return snapshot
    },
    execute: async (command, signal) => {
      try {
        const snapshot = await request<HostSnapshot>('commands', { method: 'POST', body: JSON.stringify(command), signal })
        return signal.aborted ? snapshot : track(snapshot)
      } catch (error) {
        if (command.kind === 'update' && error instanceof DOMException && error.name === 'TimeoutError') {
          throw new HostError('configurationUpdateUnconfirmed')
        }
        throw error
      }
    },
    subscribe: invalidate => {
      invalidateSnapshot = invalidate
      let timer: number | undefined
      const schedule = () => {
        window.clearTimeout(timer)
        if (!document.hidden) timer = window.setTimeout(() => {
          invalidate()
          schedule()
        }, pollDelay())
      }
      schedulePoll = schedule
      schedule()
      document.addEventListener('visibilitychange', schedule)
      return () => {
        window.clearTimeout(timer)
        document.removeEventListener('visibilitychange', schedule)
        if (backgroundCheck) {
          backgroundCheck.abort()
          backgroundCheck = undefined
          checkedOnLoad = false
        }
        schedulePoll = undefined
        invalidateSnapshot = undefined
      }
    },
    readConfiguration: (id, signal) => request(id ? `configuration?profileId=${encodeURIComponent(id)}` : 'configuration', { signal }),
  }
}
