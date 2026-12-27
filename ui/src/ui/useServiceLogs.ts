import { useEffect, useMemo, useRef, useState } from 'react'
import { copyText } from './clipboard'
import { hostMessage, type HostSnapshot, type UpdateTarget } from './host'
import type { UiText } from './text'

export function useServiceLogs(snapshot: HostSnapshot, visible: boolean, text: UiText, diagnostic: string, reportWindowError: () => void) {
  const [clearedLogs, setClearedLogs] = useState<{ lines: string[]; sequence?: number; errors: string[] }>({ lines: [], errors: [] })
  const [lastError, setLastError] = useState('')
  const logPosition = useRef({ top: 0, follow: true })
  const [copiedLogs, setCopiedLogs] = useState<string>()
  useEffect(() => {
    if (!diagnostic) return
    setLastError(diagnostic)
    setClearedLogs(previous => previous.errors.includes(diagnostic)
      ? { ...previous, errors: previous.errors.filter(error => error !== diagnostic) }
      : previous)
  }, [diagnostic])
  const logLines = useMemo(() => visible ? snapshot.logs.map(log => [
    log.time ? '[' + log.time + '] ' : '', '[', log.level, '] ', hostMessage(log.message, text),
  ].join('')) : [], [visible, snapshot.logs, text])
  const logErrors = useMemo(() => [...new Set([lastError, ...Object.values(snapshot.updates ?? {}).filter(update => update.state === 'checkError' || update.state === 'installError').map(update => update.error)])]
    .filter((detail): detail is string => Boolean(detail)), [lastError, snapshot.updates])
  const lastSequence = snapshot.logs.at(-1)?.sequence
  const sequenceReset = lastSequence !== undefined && clearedLogs.sequence !== undefined && lastSequence < clearedLogs.sequence
  useEffect(() => {
    if (sequenceReset) setClearedLogs(previous => ({ ...previous, lines: [], sequence: undefined }))
  }, [sequenceReset])
  const lastLogText = useRef('')
  const formattedLogs = useMemo(() => {
    let lines: string[]
    const clearedSequence = clearedLogs.sequence
    if (sequenceReset) {
      lines = [...logLines]
    } else if (clearedSequence !== undefined && lastSequence !== undefined) {
      lines = logLines.filter((_, i) => (snapshot.logs[i]?.sequence ?? 0) > clearedSequence)
    } else {
      let overlap = Math.min(clearedLogs.lines.length, logLines.length)
      while (overlap > 0 && !clearedLogs.lines.slice(-overlap).every((line, i) => line === logLines[i])) overlap--
      lines = logLines.slice(overlap)
    }
    for (const detail of logErrors) {
      if (!clearedLogs.errors.includes(detail) && !lines.some(line => line.includes(detail))) lines.push(`[ERROR] ${detail}`)
    }
    return lines.join('\n')
  }, [clearedLogs, logErrors, logLines, snapshot.logs, lastSequence, sequenceReset])
  // SettingsMotion keeps the previous tab mounted during exit.
  const logText = visible ? formattedLogs : lastLogText.current
  useEffect(() => {
    if (visible) lastLogText.current = formattedLogs
  }, [visible, formattedLogs])
  useEffect(() => {
    if (copiedLogs === undefined) return
    if (copiedLogs !== logText) {
      setCopiedLogs(undefined)
      return
    }
    const timer = window.setTimeout(() => setCopiedLogs(undefined), 2000)
    return () => window.clearTimeout(timer)
  }, [copiedLogs, logText])
  function retry(target: UpdateTarget) {
    const detail = snapshot.updates?.[target]?.error
    if (detail) setClearedLogs(previous => ({ ...previous, errors: previous.errors.filter(error => error !== detail) }))
  }
  const onClear = () => {
    logPosition.current = { top: 0, follow: true }
    setClearedLogs({ lines: logLines, sequence: lastSequence, errors: logErrors })
    setLastError('')
    setCopiedLogs(undefined)
  }
  const onCopy = () => void copyText(logText).then(() => setCopiedLogs(logText)).catch(reportWindowError)
  return { retry, props: { position: logPosition, text: logText, copied: copiedLogs === logText, onCopy, onClear } }
}
