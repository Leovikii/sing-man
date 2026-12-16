import { HostError, emptySnapshot, type AppearancePreferences, type FrontendHost, type HostSnapshot } from 'sing-ui'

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

export function makeHost(identity: Identity, onReset: () => void): FrontendHost {
  let awaitingUpdate = false
  let dashboardWaitSince: number | undefined
  let checkedOnLoad = false
  let backgroundCheck: AbortController | undefined
  let invalidateSnapshot: (() => void) | undefined
  let schedulePoll: (() => void) | undefined
  const pollDelay = () => awaitingUpdate ? 1500 :
    dashboardWaitSince !== undefined && Date.now() - dashboardWaitSince < 30000 ? 3000 : 60000
  const track = (snapshot: HostSnapshot) => {
    const previousDelay = pollDelay()
    awaitingUpdate = Boolean(snapshot.coreRemovalPending) || Object.values(snapshot.updates ?? {}).some(update => update.state === 'updating')
    const awaitingDashboard = snapshot.status === 'running' &&
      (snapshot.dashboard.state === 'loading' || snapshot.dashboard.state === 'downloading')
    dashboardWaitSince = awaitingDashboard ? dashboardWaitSince ?? Date.now() : undefined
    if (previousDelay !== pollDelay()) schedulePoll?.()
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
        const result = await request<HostSnapshot | { jobId: string } | { reset: true }>('commands', { method: 'POST', body: JSON.stringify(command), signal })
        if ('reset' in result) {
          onReset()
          return emptySnapshot()
        }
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
    previewDraft: (input, signal) => request('configuration', { method: 'POST', body: JSON.stringify(input), signal }),
    readConfiguration: (id, signal, preview) => request(`configuration?profileId=${encodeURIComponent(id)}${preview ? '&preview=1' : ''}`, { signal }),
  }
}
