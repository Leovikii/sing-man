import { HostError, type AppearancePreferences, type FrontendHost, type HostSnapshot } from 'sing-ui'

type Identity = { platform: string; version: string; authenticated: boolean; setupRequired: boolean }

export async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const reply = await fetch(`/api/v1/${path}`, {
    ...options,
    headers: options?.body ? { 'Content-Type': 'application/json' } : undefined,
    signal: options?.signal ? AbortSignal.any([options.signal, AbortSignal.timeout(90000)]) : AbortSignal.timeout(90000),
  })
  if (reply.status === 409 && (path === 'setup' || path === 'login')) return request<T>('identity', { signal: options?.signal })
  if (reply.status === 401 && path !== 'login' && path !== 'setup' && path !== 'identity') {
    window.dispatchEvent(new Event('sing-man-sign-out'))
    throw new HostError('operationFailed')
  }
  if (!reply.ok) throw new HostError('operationFailed')
  return reply.json() as Promise<T>
}

export const getIdentity = (signal?: AbortSignal) => request<Identity>('identity', { signal })

export function authenticate(path: 'login' | 'setup', username: string, password: string, remember: boolean) {
  return request<Identity>(path, { method: 'POST', body: JSON.stringify({ username, password, remember }) })
}

async function connectDashboard(path: string) {
  const { url } = await request<{ url: string }>(`dashboard?path=${encodeURIComponent(path)}`, { method: 'POST', body: '{}' })
  return url
}

function waitForJob(signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    const stop = () => {
      window.clearTimeout(timer)
      reject(signal.reason)
    }
    const timer = window.setTimeout(() => {
      signal.removeEventListener('abort', stop)
      resolve()
    }, 1000)
    if (signal.aborted) stop()
    else signal.addEventListener('abort', stop, { once: true })
  })
}

export function makeHost(identity: Identity): FrontendHost {
  let awaitingUpdate = false
  let dashboardWaitSince: number | undefined
  let checkedOnLoad = false
  let backgroundCheck: AbortController | undefined
  let invalidateSnapshot: (() => void) | undefined
  let handshake: Promise<void> | undefined
  let connected = false
  let refreshPreferences: (() => void) | undefined
  let preferenceTimer: number | undefined
  const pollDelay = () => awaitingUpdate ? 1500 :
    dashboardWaitSince !== undefined && Date.now() - dashboardWaitSince < 30000 ? 3000 : connected ? 180000 : 60000
  const track = (snapshot: HostSnapshot) => {
    awaitingUpdate = Boolean(snapshot.coreRemovalPending) || Object.values(snapshot.updates ?? {}).some(update => update.state === 'updating')
    const awaitingDashboard = snapshot.status === 'running' &&
      (snapshot.dashboard.state === 'loading' || snapshot.dashboard.state === 'downloading')
    dashboardWaitSince = awaitingDashboard ? dashboardWaitSince ?? Date.now() : undefined
    return snapshot
  }
  return {
    platform: identity.platform,
    appVersion: identity.version,
    connectDashboard,
    signOut: async () => {
      await request('logout', { method: 'POST', body: '{}' })
      window.dispatchEvent(new Event('sing-man-sign-out'))
    },
    openDashboard: path => {
      const tab = window.open('about:blank', '_blank')
      if (!tab) return
      tab.opener = null
      void connectDashboard(path).then(url => tab.location.replace(url), () => tab.close())
    },
    preferences: {
      read: async () => {
        await handshake
        return request<AppearancePreferences>('preferences')
      },
      save: (_, change) => request<AppearancePreferences>('preferences', { method: 'PUT', body: JSON.stringify(change) }),
      subscribe: refresh => {
        refreshPreferences = refresh
        return () => { refreshPreferences = undefined }
      },
    },
    read: async signal => {
      await handshake
      signal.throwIfAborted()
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
        const result = await request<HostSnapshot | { jobId: string }>('commands', { method: 'POST', body: JSON.stringify(command), signal })
        if (!('jobId' in result)) return signal.aborted ? result : track(result)
        while (!signal.aborted) {
          const job = await request<{ state: string; error?: string }>(`jobs/${encodeURIComponent(result.jobId)}`, { signal })
          if (job.state !== 'updating') {
            const snapshot = await request<HostSnapshot>('snapshot', { signal })
            signal.throwIfAborted()
            if (job.error) snapshot.notice = { intent: 'error', message: { text: job.error } }
            return track(snapshot)
          }
          await waitForJob(signal)
        }
        throw signal.reason
      } catch (error) {
        if (command.kind === 'update' && error instanceof DOMException && error.name === 'TimeoutError') {
          throw new HostError('configurationUpdateUnconfirmed')
        }
        throw error
      }
    },
    pollDelay,
    refreshPreferences: () => refreshPreferences?.(),
    subscribe: (invalidate, schedule) => {
      invalidateSnapshot = invalidate
      let reconnect: number | undefined
      let stream: EventSource | undefined
      let release: (() => void) | undefined
      const connect = () => {
        if (document.hidden || !window.EventSource) return
        const source = stream = new EventSource('/api/v1/events')
        source.onopen = () => {
          connected = true
          schedule()
          if (release) release()
          else {
            invalidate()
            refreshPreferences?.()
          }
        }
        source.onmessage = ({ data }) => {
          if (data === 'preferences' || data === 'all') {
            window.clearTimeout(preferenceTimer)
            preferenceTimer = window.setTimeout(() => refreshPreferences?.(), 60)
          }
          if (data === 'all' || data === 'state') invalidate()
          if (data.startsWith('state:')) {
            const revision = Number(data.slice(6))
            invalidate(Number.isSafeInteger(revision) && revision > 0 ? revision : undefined)
          }
        }
        source.onerror = () => {
          release?.()
          if (connected) {
            connected = false
            schedule()
          }
          if (source.readyState === EventSource.CLOSED) {
            reconnect = window.setTimeout(connect, 30000)
          }
        }
      }
      if (window.EventSource) {
        // Subscribe before the initial reads so a concurrent commit cannot fall in the gap.
        handshake = new Promise<void>(resolve => {
          const timeout = window.setTimeout(() => release?.(), 250)
          release = () => {
            window.clearTimeout(timeout)
            release = undefined
            handshake = undefined
            resolve()
          }
        })
        connect()
      }
      return () => {
        stream?.close()
        connected = false
        release?.()
        window.clearTimeout(reconnect)
        window.clearTimeout(preferenceTimer)
        if (backgroundCheck) {
          backgroundCheck.abort()
          backgroundCheck = undefined
          checkedOnLoad = false
        }
        invalidateSnapshot = undefined
      }
    },
    previewDraft: (input, signal) => request('configuration', { method: 'POST', body: JSON.stringify(input), signal }),
    readConfiguration: (id, signal, preview) => request(`configuration?profileId=${encodeURIComponent(id)}${preview ? '&preview=1' : ''}`, { signal }),
  }
}
