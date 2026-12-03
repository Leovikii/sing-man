import { useCallback, useEffect, useRef, useState } from 'react'
import { emptySnapshot, HostError, type FrontendHost, type HostCommand, type HostNotice } from './host'

export function useHost(client: FrontendHost) {
  const [snapshot, setSnapshot] = useState(emptySnapshot)
  const [pending, setPending] = useState<HostCommand | null>(null)
  const [unavailable, setUnavailable] = useState(false)
  const [notice, setNotice] = useState<HostNotice | null>(null)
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
    setPending(null)
    setNotice(null)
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
    request.result = (async () => {
      try {
        const next = await client.execute(command, controller.signal)
        if (controller.signal.aborted) return false
        setSnapshot(next)
        setUnavailable(false)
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

  return { snapshot, status: unavailable ? 'unavailable' as const : snapshot.status, pending, notice, setNotice, execute }
}
