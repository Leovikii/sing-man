import { useCallback, useEffect, useRef, useState } from 'react'
import { emptySnapshot, HostError, type FrontendHost, type HostCommand, type HostNotice } from './host'

export function useHost(client: FrontendHost) {
  const [snapshot, setSnapshot] = useState(emptySnapshot)
  const [pending, setPending] = useState<HostCommand | null>(null)
  const [unavailable, setUnavailable] = useState(false)
  const [notice, setNotice] = useState<HostNotice | null>(null)
  const [noticeProfile, setNoticeProfile] = useState<string>()
  const lastTray = useRef(0)
  const retryAfter = useRef(0)
  const reading = useRef<AbortController | null>(null)
  const writing = useRef<{ controller: AbortController; command: HostCommand; result?: Promise<boolean> } | null>(null)
  const refreshQueued = useRef(false)

  const refresh = useCallback(async (): Promise<void> => {
    if (writing.current || reading.current) {
      refreshQueued.current = true
      return
    }
    const request = new AbortController()
    reading.current = request
    try {
      const next = await client.read(request.signal)
      // An invalidation queues another read without discarding the completed snapshot.
      if (!request.signal.aborted) {
        setSnapshot(next)
        setUnavailable(false)
        retryAfter.current = 0
      }
    } catch {
      if (!request.signal.aborted) {
        setUnavailable(true)
        refreshQueued.current = false
        retryAfter.current = Date.now() + 5000
      }
    } finally {
      if (reading.current === request) {
        reading.current = null
        if (refreshQueued.current) {
          refreshQueued.current = false
          if (!document.hidden) void refresh()
        }
      }
    }
  }, [client])

  useEffect(() => {
    const tray = snapshot.trayNotice
    if (!tray || document.hidden || !client.acknowledgeTrayNotice) return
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
    void refresh()
    const visibleRefresh = () => { if (!document.hidden) void refresh() }
    const poll = () => { if (Date.now() >= retryAfter.current) visibleRefresh() }
    const unsubscribe = client.subscribe?.(poll)
    const timer = unsubscribe ? undefined : window.setInterval(poll, 15000)
    document.addEventListener('visibilitychange', visibleRefresh)
    window.addEventListener('online', visibleRefresh)
    return () => {
      unsubscribe?.()
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', visibleRefresh)
      window.removeEventListener('online', visibleRefresh)
      reading.current?.abort()
      reading.current = null
      writing.current?.controller.abort()
      writing.current = null
      refreshQueued.current = false
    }
  }, [client, refresh])

  const execute = useCallback(async (command: HostCommand): Promise<boolean> => {
    const current = writing.current
    if (current) {
      if (command.kind !== 'start' || current.command.kind !== 'mode') return false
      if (!await current.result || current.controller.signal.aborted || writing.current) return false
    }
    const controller = new AbortController()
    const request: NonNullable<typeof writing.current> = { controller, command }
    reading.current?.abort()
    reading.current = null
    writing.current = request
    setPending(command)
    setNotice(null)
    setNoticeProfile(command.kind === 'update' ? command.id : undefined)
    request.result = (async () => {
      try {
        const next = await client.execute(command, controller.signal)
        if (controller.signal.aborted) return false
        setSnapshot(next)
        setUnavailable(false)
        retryAfter.current = 0
        setNotice(next.notice ?? null)
        return next.notice?.intent !== 'error'
      } catch (error) {
        if (!controller.signal.aborted) {
          setNotice({ intent: 'error', message: { key: error instanceof HostError ? error.key : 'operationFailed' } })
          refreshQueued.current = true
        }
        return false
      } finally {
        if (writing.current === request) {
          writing.current = null
          setPending(null)
          if (refreshQueued.current) {
            refreshQueued.current = false
            void refresh()
          }
        }
      }
    })()
    return request.result
  }, [client, refresh])

  const reportNotice = useCallback((value: HostNotice | null) => {
    setNoticeProfile(undefined)
    setNotice(value)
  }, [])

  return { snapshot, status: unavailable ? 'unavailable' as const : snapshot.status, pending, notice, noticeProfile,
    setNotice: reportNotice, execute }
}
