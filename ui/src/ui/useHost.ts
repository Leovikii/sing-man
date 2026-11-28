import { useCallback, useEffect, useRef, useState } from 'react'
import { emptySnapshot, HostError, type FrontendHost, type HostCommand, type HostNotice } from './host'

export function useHost(client: FrontendHost, active: boolean) {
  const [snapshot, setSnapshot] = useState(() => emptySnapshot(client.kind))
  const [pending, setPending] = useState<HostCommand | null>(null)
  const [unavailable, setUnavailable] = useState(false)
  const [notice, setNotice] = useState<HostNotice | null>(null)
  const reading = useRef<AbortController | null>(null)
  const writing = useRef<AbortController | null>(null)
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
      }
    } catch {
      if (!request.signal.aborted && !refreshQueued.current) setUnavailable(true)
    } finally {
      if (reading.current === request) {
        reading.current = null
        if (refreshQueued.current) {
          refreshQueued.current = false
          void refresh()
        }
      }
    }
  }, [client])

  useEffect(() => {
    if (!active) return
    void refresh()
    const visibleRefresh = () => { if (!document.hidden) void refresh() }
    const unsubscribe = client.subscribe?.(visibleRefresh)
    const timer = unsubscribe ? undefined : window.setInterval(visibleRefresh, 15000)
    document.addEventListener('visibilitychange', visibleRefresh)
    window.addEventListener('online', visibleRefresh)
    return () => {
      unsubscribe?.()
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', visibleRefresh)
      window.removeEventListener('online', visibleRefresh)
      reading.current?.abort()
      reading.current = null
      refreshQueued.current = false
    }
  }, [active, client, refresh])

  useEffect(() => () => { writing.current?.abort() }, [client])

  const execute = useCallback(async (command: HostCommand) => {
    if (writing.current) return false
    const request = new AbortController()
    reading.current?.abort()
    reading.current = null
    writing.current = request
    setPending(command)
    setNotice(null)
    try {
      const next = await client.execute(command, request.signal)
      if (request.signal.aborted) return false
      setSnapshot(next)
      setUnavailable(false)
      setNotice(next.notice ?? null)
      return next.notice?.intent !== 'error'
    } catch (error) {
      if (!request.signal.aborted) {
        setNotice({ intent: 'error', message: { key: error instanceof HostError ? error.key : 'operationFailed' } })
        refreshQueued.current = true
      }
      return false
    } finally {
      writing.current = null
      if (!request.signal.aborted) {
        setPending(null)
        if (refreshQueued.current) {
          refreshQueued.current = false
          void refresh()
        }
      }
    }
  }, [client, refresh])

  return { snapshot, status: unavailable ? 'unavailable' as const : snapshot.status, pending, notice, setNotice, execute }
}
