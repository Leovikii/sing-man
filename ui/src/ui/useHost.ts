import { useCallback, useEffect, useRef, useState } from 'react'
import { profileFailure, emptySnapshot, HostError, type FrontendHost, type HostCommand, type HostNotice, type HostSnapshot } from './host'

export function useHost(client: FrontendHost) {
  const [snapshot, setSnapshot] = useState(emptySnapshot)
  const [dashboardReady, setDashboardReady] = useState(!client.windowControls)
  const sleeping = useRef(false)
  const [pending, setPending] = useState<HostCommand | null>(null)
  const [unavailable, setUnavailable] = useState(false)
  const [notice, setNotice] = useState<HostNotice | null>(null)
  const [noticeProfile, setNoticeProfile] = useState<string>()
  const lastTray = useRef(0)
  const retryAfter = useRef(0)
  const reading = useRef<AbortController | null>(null)
  const writing = useRef<{ controller: AbortController; command: HostCommand; result?: Promise<HostSnapshot | null> } | null>(null)
  const revision = useRef(0)
  // Zero means no work. Unversioned notifications always require a read.
  const queued = useRef(0)
  const schedule = useRef<(() => void) | undefined>(undefined)
  const accept = useCallback((next: HostSnapshot) => {
    revision.current = next.revision ?? 0
    if (queued.current <= revision.current) queued.current = 0
    setSnapshot(next)
    if (client.windowControls && !document.hidden && !sleeping.current) setDashboardReady(true)
    setUnavailable(false)
    retryAfter.current = 0
  }, [client])

  const refresh = useCallback(async (target = Infinity): Promise<void> => {
    if (document.hidden || sleeping.current || target <= revision.current) return
    if (writing.current || reading.current) {
      queued.current = Math.max(queued.current, target)
      return
    }
    const request = new AbortController()
    reading.current = request
    try {
      const next = await client.read(request.signal)
      if (!request.signal.aborted) accept(next)
    } catch {
      if (!request.signal.aborted) {
        if (client.windowControls && !document.hidden && !sleeping.current) setDashboardReady(true)
        setUnavailable(true)
        queued.current = 0
        retryAfter.current = Date.now() + 5000
      }
    } finally {
      if (reading.current === request) {
        reading.current = null
        schedule.current?.()
      }
    }
  }, [accept, client])

  useEffect(() => {
    const tray = snapshot.trayNotice
    if (!tray || document.hidden || sleeping.current || !client.acknowledgeTrayNotice) return
    if (tray.id > lastTray.current) {
      lastTray.current = tray.id
      setNoticeProfile(undefined)
      setNotice(tray)
    }
    void client.acknowledgeTrayNotice(tray.id).catch(() => undefined)
  }, [client, snapshot.trayNotice])

  useEffect(() => {
    setPending(null)
    setNotice(null)
    setNoticeProfile(undefined)
    lastTray.current = 0
    retryAfter.current = 0
    revision.current = 0
    let timer: number | undefined
    let batch: number | undefined
    let target = 0
    let unsubscribe: (() => void) | undefined
    const arm = () => {
      window.clearTimeout(timer)
      if (document.hidden || sleeping.current) return
      if (queued.current && !reading.current && !writing.current) {
        const next = queued.current
        queued.current = 0
        void refresh(next)
        return
      }
      const normal = client.pollDelay?.() ?? (client.subscribe ? 180000 : 15000)
      const delay = retryAfter.current ? Math.min(normal, Math.max(60, retryAfter.current - Date.now())) : normal
      timer = window.setTimeout(() => {
        if (delay >= 60000) client.refreshPreferences?.()
        void refresh()
      }, delay)
    }
    const invalidate = (next = Infinity) => {
      if (document.hidden || sleeping.current || next <= revision.current) return
      target = Math.max(target, next)
      if (batch !== undefined) return
      batch = window.setTimeout(() => {
        batch = undefined
        const requested = target
        target = 0
        void refresh(requested)
      }, Math.max(60, retryAfter.current - Date.now()))
    }
    const stop = () => {
      unsubscribe?.()
      unsubscribe = undefined
      window.clearTimeout(timer)
      window.clearTimeout(batch)
      batch = undefined
      target = queued.current = 0
    }
    const visible = (event?: Event | boolean) => {
      if (typeof event === 'boolean') sleeping.current = event
      stop()
      if (document.hidden || sleeping.current) {
        if (client.windowControls) {
          setDashboardReady(false)
          reading.current?.abort()
          reading.current = null
        }
        return
      }
      unsubscribe = client.subscribe?.(invalidate, arm)
      if (event !== undefined) {
        client.refreshPreferences?.()
        invalidate()
      } else void refresh()
    }
    const online = () => { void refresh() }
    schedule.current = arm
    const stopSleep = client.windowControls?.onSleep(visible)
    visible()
    document.addEventListener('visibilitychange', visible)
    window.addEventListener('online', online)
    return () => {
      stopSleep?.()
      schedule.current = undefined
      stop()
      document.removeEventListener('visibilitychange', visible)
      window.removeEventListener('online', online)
      reading.current?.abort()
      reading.current = null
      writing.current?.controller.abort()
      writing.current = null
    }
  }, [client, refresh])

  const execute = useCallback(async (command: HostCommand, report?: (message: string) => void): Promise<HostSnapshot | null> => {
    const current = writing.current
    if (current) {
      if (command.kind !== 'start' || current.command.kind !== 'mode') return null
      if (!await current.result || current.controller.signal.aborted || writing.current) return null
    }
    const controller = new AbortController()
    const request: NonNullable<typeof writing.current> = { controller, command }
    reading.current?.abort()
    reading.current = null
    writing.current = request
    setPending(command)
    const profile = command.kind === 'update' ? command.id : undefined
    // Keep the inline failure in place until the same profile's retry finishes.
    if (!profile || profile !== noticeProfile) setNotice(null)
    setNoticeProfile(profile)
    request.result = (async () => {
      try {
        const next = await client.execute(command, controller.signal)
        if (controller.signal.aborted) return null
        accept(next)
        if (next.notice?.intent === 'error') {
          const reason = next.notice.message
          const failure = 'text' in reason ? profileFailure(reason.text, reason.code) : profileFailure(reason.key)
          if (failure) report?.(failure)
        }
        setNotice(report ? null : next.notice ?? null)
        return next.notice?.intent === 'error' ? null : next
      } catch (error) {
        if (!controller.signal.aborted) {
          if (error instanceof HostError && error.key === 'configurationInvalid') report?.('Invalid configuration')
          if (!report) setNotice({ intent: 'error', message: { key: error instanceof HostError ? error.key : 'operationFailed' } })
          queued.current = Infinity
        }
        return null
      } finally {
        if (writing.current === request) {
          writing.current = null
          setPending(null)
          schedule.current?.()
        }
      }
    })()
    return request.result
  }, [accept, client, noticeProfile])

  const reportNotice = useCallback((value: HostNotice | null) => {
    setNoticeProfile(undefined)
    setNotice(value)
  }, [])

  return { snapshot, dashboardReady, status: unavailable ? 'unavailable' as const : snapshot.status, pending, notice, noticeProfile,
    setNotice: reportNotice, execute }
}
