import { useCallback, useEffect, useRef, useState } from 'react'
import { useUpdatePrompt, type VersionInfo } from './UpdateAction'
import type { HostSnapshot, HostCommand, UpdateTarget } from './host'
import type { useHost } from './useHost'

export function useServiceUpdates(snapshot: HostSnapshot, pending: HostCommand | null | undefined, execute: ReturnType<typeof useHost>['execute'],
  busy: boolean, versionBusy: boolean, deferPrompt: boolean, retry: (target: UpdateTarget) => void) {
  const { app: appUpdate, core: coreUpdate } = snapshot.updates ?? {}
  const availableAppVersion = appUpdate?.state === 'available' ? appUpdate.version : undefined
  const updateTarget = pending?.kind === 'checkUpdate' || pending?.kind === 'installUpdate' ? pending.target : undefined
  const previousUpdate = useRef({ updates: snapshot.updates, target: updateTarget })
  const appCheckError = appUpdate?.error === 'No stable release available' ? appUpdate.error : 'Update check failed'
  const [updateFailure, setUpdateFailure] = useState<{ title: string; detail?: string }>()
  useEffect(() => {
    const previous = previousUpdate.current
    previousUpdate.current = { updates: snapshot.updates, target: updateTarget }
    if (!previous.updates) return
    for (const target of ['app', 'core'] as const) {
      const state = snapshot.updates?.[target]?.state
      if (updateTarget === target || (state === previous.updates[target]?.state && previous.target !== target)) continue
      if (state === 'checkError' || state === 'installError') {
        setUpdateFailure({ detail: snapshot.updates?.[target]?.error, title: state === 'checkError' ? (target === 'app' ? appCheckError : 'Update check failed')
          : target === 'core' && !snapshot.coreVersion ? 'Download failed' : 'Update failed' })
      }
    }
  }, [snapshot.updates, snapshot.coreVersion, updateTarget, appCheckError])
  const dismissUpdateFailure = useCallback(() => setUpdateFailure(undefined), [])
  const selectedKernelPreview = coreUpdate?.preview ?? false
  const updatePrompt = useUpdatePrompt(availableAppVersion, deferPrompt)
  const runUpdate = (target: UpdateTarget, kind: 'checkUpdate' | 'installUpdate') => {
    const options = target === 'core' ? { corePreview: selectedKernelPreview } : {}
    retry(target)
    dismissUpdateFailure()
    const update = snapshot.updates?.[target]
    if (kind === 'installUpdate' && update?.state === 'available') {
      void execute({ kind, target, ...options, expectedVersion: update.version })
    } else {
      void execute({ kind, target, ...options })
    }
  }
  const cancelDownload = (target: UpdateTarget) => {
    const id = snapshot.updates?.[target]?.id
    return id && !busy ? () => void execute({ kind: 'cancelDownload', target, id }) : undefined
  }
  const versionInfo = (target: UpdateTarget, version: string | null): VersionInfo => {
    const update = snapshot.updates?.[target]
    const install = () => runUpdate(target, 'installUpdate')
    return { version,
      update: update && {
      kind: target === 'app' ? 'program' : 'kernel',
      checkError: target === 'app' ? appCheckError : undefined,
      state: pending?.kind === 'checkUpdate' && pending.target === target ? 'checking'
        : update.state,
      awaitingInstaller: update.awaitingInstaller, progress: update.progress ?? 0, remoteVersion: update.version ?? '', onUpdate: target === 'app' ? updatePrompt.show : install,
      onRetry: target === 'app' ? () => {
        updatePrompt.allowRetry()
        runUpdate(target, 'checkUpdate')
      } : version ? () => runUpdate('core', 'checkUpdate') : install,
      onCheck: () => runUpdate(target, 'checkUpdate'),
      onCancel: cancelDownload(target),
      disabled: versionBusy, restartOnSuccess: false,
    } }
  }
  return { availableAppVersion, updateFailure, dismissUpdateFailure, updatePrompt, runUpdate, cancelDownload, versionInfo, selectedKernelPreview }
}
