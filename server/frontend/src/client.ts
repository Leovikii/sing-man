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
  let checkedOnLoad = false
  let invalidateSnapshot: (() => void) | undefined
  const track = (snapshot: HostSnapshot) => {
    awaitingUpdate = Object.values(snapshot.updates ?? {}).some(update => update.state === 'updating')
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
      const snapshot = track(await request<HostSnapshot>('snapshot', { signal }))
      if (!checkedOnLoad && snapshot.updates?.app && snapshot.updates.app.state !== 'updating') {
        checkedOnLoad = true
        window.setTimeout(() => {
          void request('commands', {
            method: 'POST', body: JSON.stringify({ kind: 'checkUpdate', target: 'app', background: true }),
          }).then(() => invalidateSnapshot?.()).catch(() => undefined)
        }, 0)
      }
      if (snapshot.appVersion && snapshot.appVersion !== identity.version &&
          snapshot.updates?.app?.state !== 'updating') window.location.reload()
      return snapshot
    },
    execute: async (command, signal) => track(await request<HostSnapshot>('commands', {
      method: 'POST', body: JSON.stringify(command), signal,
    })),
    subscribe: invalidate => {
      invalidateSnapshot = invalidate
      let last = Date.now()
      const timer = window.setInterval(() => {
        if (!document.hidden && (awaitingUpdate || Date.now() - last >= 15000)) {
          last = Date.now()
          invalidate()
        }
      }, 1500)
      return () => {
        window.clearInterval(timer)
        invalidateSnapshot = undefined
      }
    },
    readConfiguration: (id, signal) => request(id ? `configuration?profileId=${encodeURIComponent(id)}` : 'configuration', { signal }),
  }
}
