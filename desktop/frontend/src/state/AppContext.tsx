import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import * as Backend from '../api/backend'
import { EventsOn } from '../api/backend'
import type { InitDataDto, ProfileDto, StateSyncDto, UWPAppDto } from '../api/backend'
import type { ServiceOperation } from 'sing-ui/service-shell'
import type { InboundOverrideState, ProfileCommand } from 'sing-ui'
import type { ColorScheme, ThemeMode } from 'sing-ui/appearance'
import type { useAppearance } from 'sing-ui/preferences'
import { appendLog, cleanLog } from '../utils/logUtils'
import { isNewerVersion, isVersion } from '../utils/versionCompare'
import type { UpdateState } from 'sing-ui/update-action'

export type EditingType = 'tun' | 'mixed' | 'mirror'
type LifecycleRevision = Record<'core' | 'startup' | 'permission' | 'failure' | 'proxy' | 'inbound', number>
type ConnectionMode = { tunMode: boolean; sysProxy: boolean }
type PendingConnectionMode = ConnectionMode & { wasRunning: boolean }
const fixedInboundOverride: InboundOverrideState = { enabled: true, editable: false }

interface AppContextValue {
  elevated: boolean
  permissionDialog: 'connect' | 'uwp' | null
  setPermissionDialog: (value: 'connect' | 'uwp' | null) => void
  authorizing: boolean
  authorize: () => Promise<void>
  initialHandoff: Backend.HandoffAction | null
  continueHandoff: () => Promise<void>
  initialized: boolean
  initializationFailed: boolean
  retryInitialization: () => void
  running: boolean
  coreExists: boolean
  profileReady: boolean
  proxyError: string | null
  serviceOperation: ServiceOperation | undefined
  startupStatus: Backend.StartupStatus
  serviceFailure: Backend.ServiceFailure
  permissionPending: boolean
  restartRequired: boolean
  inboundOverride: InboundOverrideState
  savingInboundOverride: boolean
  changeInboundOverride: (enabled: boolean) => Promise<void>
  tunMode: boolean
  sysProxy: boolean
  isProcessing: boolean
  pendingMode: PendingConnectionMode | undefined
  showErrorAlert: boolean
  errorAlertMessage: string
  autoConnectState: string
  mirrorUrl: string
  mirrorEnabled: boolean
  ipv6Enabled: boolean
  preRelease: boolean
  logLevel: string
  logToFile: boolean
  closeBehavior: string
  windowCloseRequested: boolean
  setWindowCloseRequested: (requested: boolean) => void
  refreshData: () => Promise<InitDataDto>
  handleServiceToggle: () => Promise<{ error: string } | undefined>
  handleSwitchMode: (target: ConnectionMode) => Promise<{ error: string } | undefined>
  handleRestartCore: () => Promise<void>
  handleMirrorToggle: () => Promise<void>
  handleAutoConnectChange: (state: string) => Promise<void>
  handleIPv6Toggle: () => Promise<void>
  handlePreReleaseToggle: () => Promise<void>
  handleLogLevelChange: (level: string) => Promise<void>
  handleLogToFileToggle: () => Promise<void>
  handleCloseBehaviorChange: (behavior: string) => Promise<void>
  setErrorAlert: (message: string) => void

  profiles: ProfileDto[]
  activeProfile: ProfileDto | null
  switchProfile: (id: string) => Promise<void>
  updateActiveProfile: () => Promise<boolean>
  mutateProfile: (command: ProfileCommand) => Promise<void>
  isSavingProfiles: boolean

  localVer: string
  remoteVer: string
  updateState: UpdateState
  downloadProgress: number
  checkUpdate: () => Promise<void>
  performUpdate: () => Promise<void>
  showEditor: boolean
  setShowEditor: (open: boolean) => void
  editingType: EditingType
  editorContent: string
  setEditorContent: (content: string) => void
  editorDefaultContent: string
  isEditorChanged: boolean
  saveBtnText: string
  showResetConfirm: boolean
  setShowResetConfirm: (open: boolean) => void
  editorError: string
  editorBusy: boolean
  switchEditorTab: (type: 'tun' | 'mixed') => Promise<void>
  openEditor: (type: EditingType) => Promise<void>
  saveEditor: () => Promise<void>
  confirmReset: () => Promise<void>

  programUpdatesEnabled: boolean
  programLocalVer: string
  programRemoteVer: string
  programUpdateState: UpdateState
  programDownloadProgress: number
  programChangelog: string
  checkProgramUpdate: (background?: boolean) => Promise<void>
  performProgramUpdate: () => Promise<void>
  isChangingUpdateChannel: boolean

  colorScheme: ColorScheme
  themeMode: ThemeMode
  isDark: boolean
  setColorScheme: (scheme: ColorScheme) => void
  setThemeMode: (mode: ThemeMode) => void
  appearanceReady: boolean
  appearanceError: string

  uwpApps: UWPAppDto[]
  uwpSelectedSIDs: string[]
  uwpLoading: boolean
  uwpSaving: boolean
  uwpHasChanges: boolean
  loadUwpApps: (draft?: string[]) => Promise<void>
  toggleUwpApp: (sid: string) => void
  selectAllUwp: () => void
  deselectAllUwp: () => void
  saveExemptions: () => Promise<boolean>
}

const AppContext = createContext<AppContextValue | null>(null)

interface LogContextValue {
  appLogContent: string
  copyState: string
  clearAppLog: () => Promise<void>
  copyAppLog: () => Promise<void>
}

const LogContext = createContext<LogContextValue | null>(null)
const ThemeContext = createContext<{ isDark: boolean; initialized: boolean } | null>(null)

export function AppProvider({ children, appearance }: { children: ReactNode; appearance: ReturnType<typeof useAppearance> }) {
  const [initialized, setInitialized] = useState(false)
  const [initializationFailed, setInitializationFailed] = useState(false)
  const [initializationAttempt, setInitializationAttempt] = useState(0)
  const retryInitialization = useCallback(() => setInitializationAttempt(value => value + 1), [])
  const lifecycleRevision = useRef<LifecycleRevision>({ core: 0, startup: 0, permission: 0, failure: 0, proxy: 0, inbound: 0 })
  const initReadRevision = useRef(0)
  const modeRevision = useRef(0)
  const [running, setRunning] = useState(false)
  const [coreExists, setCoreExists] = useState(true)
  const [profileReady, setProfileReady] = useState(false)
  const [proxyError, setProxyError] = useState<string | null>(null)
  const [startupStatus, setStartupStatus] = useState<Backend.StartupStatus>(null)
  const [serviceFailure, setServiceFailure] = useState<Backend.ServiceFailure>(null)
  const [startFailed, setStartFailed] = useState(false)
  const [permissionPending, setPermissionPending] = useState(false)
  const [restartRequired, setRestartRequired] = useState(false)
  const [inboundOverride, setInboundOverride] = useState(fixedInboundOverride)
  const inboundOverrideRef = useRef(inboundOverride)
  const inboundOverrideWrite = useRef(false)
  const [savingInboundOverride, setSavingInboundOverride] = useState(false)
  const confirmInboundOverride = useCallback((state: InboundOverrideState) => {
    inboundOverrideRef.current = state
    setInboundOverride(state)
  }, [])
  const [localOperation, setLocalOperation] = useState<ServiceOperation>()
  const [nativeOperation, setNativeOperation] = useState<ServiceOperation>()
  const nativeOperationRef = useRef<ServiceOperation>(undefined)
  const [{ tunMode, sysProxy }, setMode] = useState<ConnectionMode>({ tunMode: false, sysProxy: false })
  const confirmedMode = useRef<ConnectionMode>({ tunMode, sysProxy })
  const confirmMode = useCallback((mode: ConnectionMode) => {
    if (mode.tunMode === confirmedMode.current.tunMode && mode.sysProxy === confirmedMode.current.sysProxy) return
    confirmedMode.current = mode
    setMode(mode)
  }, [])
  const [localProcessing, setIsProcessing] = useState(false)
  const [pendingMode, setPendingMode] = useState<PendingConnectionMode>()
  const modeSaveInFlight = useRef<Promise<ConnectionMode | undefined> | 'applying' | null>(null)
  const serviceToggleInFlight = useRef(false)
  const [coreBusy, setCoreBusy] = useState(false)
  const [showErrorAlert, setShowErrorAlert] = useState(false)
  const [errorAlertMessage, setErrorAlertMessage] = useState('')
  const [elevated, setElevated] = useState(false)
  const [permissionDialog, setPermissionDialog] = useState<'connect' | 'uwp' | null>(null)
  const [authorizing, setAuthorizing] = useState(false)
  const isProcessing = !initialized || localProcessing || coreBusy || authorizing
  const [initialHandoff, setInitialHandoff] = useState<Backend.HandoffAction | null>(null)
  const authorizationInFlight = useRef(false)
  const [autoConnectState, setAutoConnectState] = useState('smart')
  const [mirrorUrl, setMirrorUrl] = useState('')
  const [mirrorEnabled, setMirrorEnabled] = useState(false)
  const [ipv6Enabled, setIpv6Enabled] = useState(true)
  const [preRelease, setPreRelease] = useState(false)
  const [logLevel, setLogLevel] = useState('')
  const [logToFile, setLogToFile] = useState(true)
  const [closeBehavior, setCloseBehavior] = useState('ask')
  const [windowCloseRequested, setWindowCloseRequested] = useState(false)

  const [profiles, setProfiles] = useState<ProfileDto[]>([])
  const [activeProfile, setActiveProfile] = useState<ProfileDto | null>(null)
  const [isSavingProfiles, setIsSavingProfiles] = useState(false)
  const profilesSaving = useRef(false)

  const [appLogContent, setAppLogContent] = useState('')
  const pendingLog = useRef('')
  const logTimer = useRef<number | undefined>(undefined)
  const logRevision = useRef(0)
  const [copyState, setCopyState] = useState('Copy')

  const [localVer, setLocalVer] = useState('Unknown')
  const [remoteVer, setRemoteVer] = useState('Unknown')
  const [updateState, setUpdateStateValue] = useState<UpdateState>('idle')
  const [downloadProgress, setDownloadProgress] = useState(0)
  const [showEditor, setShowEditorState] = useState(false)
  const editorRevision = useRef(0)
  const editorInFlight = useRef(false)
  const [editorBusy, setEditorBusy] = useState(false)
  const setShowEditor = useCallback((open: boolean) => {
    editorRevision.current++
    editorInFlight.current = false
    setEditorBusy(false)
    setShowResetConfirm(false)
    setShowEditorState(open)
  }, [])
  const [editingType, setEditingType] = useState<EditingType>('tun')
  const [editorContent, setEditorContent] = useState('')
  const [editorOriginalContent, setEditorOriginalContent] = useState('')
  const [editorDefaultContent, setEditorDefaultContent] = useState('')
  const [saveBtnText, setSaveBtnText] = useState('Save')
  const [showResetConfirm, setShowResetConfirm] = useState(false)
  const [editorError, setEditorError] = useState('')

  const [programUpdatesEnabled, setProgramUpdatesEnabled] = useState(false)
  const [programLocalVer, setProgramLocalVer] = useState('—')
  const [programRemoteVer, setProgramRemoteVer] = useState('Unknown')
  const [programUpdateState, setProgramUpdateStateValue] = useState<UpdateState>('idle')
  const [programDownloadProgress, setProgramDownloadProgress] = useState(0)
  const [programChangelog, setProgramChangelog] = useState('')

  const { theme: themeMode, scheme: colorScheme, dark: isDark, onTheme: setThemeMode, onScheme: setColorScheme,
    ready: appearanceReady, error: appearanceError } = appearance

  const [uwpApps, setUwpApps] = useState<UWPAppDto[]>([])
  const [uwpSelectedSIDs, setUwpSelectedSIDs] = useState<string[]>([])
  const [uwpLoading, setUwpLoading] = useState(false)
  const [uwpSaving, setUwpSaving] = useState(false)

  const defaultModePersisted = useRef(false)
  const updateStateRef = useRef(updateState)
  const programUpdateStateRef = useRef(programUpdateState)
  const programUpdateCheckInFlight = useRef(false)
  const kernelUpdateInFlight = useRef(false)
  const updateChannelChanging = useRef(false)
  const [isChangingUpdateChannel, setIsChangingUpdateChannel] = useState(false)
  const timeoutRefs = useRef<number[]>([])

  // Progress can arrive before React commits the corresponding request state.
  const setUpdateState = useCallback((state: UpdateState) => {
    updateStateRef.current = state
    setUpdateStateValue(state)
  }, [])
  const setProgramUpdateState = useCallback((state: UpdateState) => {
    programUpdateStateRef.current = state
    setProgramUpdateStateValue(state)
  }, [])

  const setOperation = useCallback((operation?: ServiceOperation) => {
    nativeOperationRef.current = operation
    setNativeOperation(operation)
  }, [])
  const serviceOperation = nativeOperation ?? localOperation ?? (coreBusy ? 'working' : undefined)

  const setErrorAlert = useCallback((message: string) => {
    const cleaned = cleanLog(message)
    setErrorAlertMessage(cleaned)
    setShowErrorAlert(Boolean(cleaned))
  }, [])

  const persistMode = useCallback(async (tun: boolean, proxy: boolean) => {
    const result = await Backend.SaveMode(tun, proxy)
    if (result !== 'Success') {
      setErrorAlert(result)
      return false
    }
    return true
  }, [setErrorAlert])

  const applyInitData = useCallback((data: InitDataDto, revision: LifecycleRevision, modeVersion: number, initial = false) => {
    const current = lifecycleRevision.current
    if (revision.inbound === current.inbound) confirmInboundOverride(data.inboundOverride)
    let nextTun = data.tunMode
    let nextProxy = data.sysProxy
    if (inboundOverrideRef.current.enabled && modeVersion === modeRevision.current && !nextTun && !nextProxy) {
      nextProxy = true
      if (!defaultModePersisted.current) {
        defaultModePersisted.current = true
        void persistMode(false, true)
      }
    }

    // A delayed snapshot must not overwrite newer lifecycle events.
    if (revision.permission === current.permission) {
      if (initial && data.permissionPending && !data.autostart) setPermissionDialog('connect')
      setPermissionPending(data.permissionPending)
    }
    if (revision.startup === current.startup) setStartupStatus(data.startupStatus)
    if (revision.failure === current.failure) setServiceFailure(data.serviceFailure ?? null)
    if (revision.proxy === current.proxy) setProxyError(data.proxyError)
    if (revision.core === current.core) {
      setCoreBusy(data.coreBusy)
      setRunning(data.running)
      if (!data.coreBusy) setOperation()
    }
    if (modeVersion === modeRevision.current) {
      confirmMode({ tunMode: nextTun, sysProxy: nextProxy })
    }
    setElevated(Boolean(data.elevated))
    setInitialHandoff(data.handoffAction ?? null)
    setProgramUpdatesEnabled(data.programUpdatesEnabled)
    setCoreExists(data.coreExists)
    setLocalVer(data.localVersion || 'Unknown')
    setProfiles(data.profiles || [])
    setActiveProfile(data.activeProfile || null)
    setProfileReady(data.profileReady ?? Boolean(data.activeProfile))
    setAutoConnectState(data.autoConnectState)
    setMirrorUrl(data.mirror)
    setMirrorEnabled(data.mirrorEnabled)
    setIpv6Enabled(data.ipv6Enabled)
    setPreRelease(data.preRelease)
    setLogLevel(data.logLevel)
    setLogToFile(data.logToFile)
    setCloseBehavior(data.closeBehavior || 'ask')
  }, [confirmInboundOverride, confirmMode, persistMode, setOperation])

  const refreshData = useCallback(async () => {
    const request = ++initReadRevision.current
    const revision = { ...lifecycleRevision.current }
    const modeVersion = modeRevision.current
    const data = await Backend.getInitData()
    if (request === initReadRevision.current) applyInitData(data, revision, modeVersion)
    return data
  }, [applyInitData])

  const applyLogSnapshot = useCallback((content: string, revision: number) => {
    if (revision !== logRevision.current) return false
    window.clearTimeout(logTimer.current)
    logTimer.current = undefined
    pendingLog.current = ''
    setAppLogContent(appendLog('', content))
    return true
  }, [])

  const readLogSnapshot = useCallback(async (cancelled?: () => boolean) => {
    for (let attempt = 0; attempt < 3 && !cancelled?.(); attempt++) {
      const revision = logRevision.current
      const log = await Backend.GetAppLog()
      if (cancelled?.() || applyLogSnapshot(log, revision)) return
    }
  }, [applyLogSnapshot])

  useEffect(() => {
    let cancelled = false
    setInitialized(false)
    setInitializationFailed(false)
    const unlisten = [
      EventsOn('show-authorization', () => setPermissionDialog('connect')),
      EventsOn<{ pending: boolean; prompt: boolean }>('permission-required', ({ pending, prompt }) => {
        lifecycleRevision.current.permission++
        setPermissionPending(pending)
        if (pending && prompt) setPermissionDialog('connect')
        else if (!pending) setPermissionDialog(current => current === 'connect' ? null : current)
      }),
      EventsOn('window-close-requested', () => setWindowCloseRequested(true)),
      EventsOn('core-starting', () => {
        lifecycleRevision.current.core++
        setOperation('starting')
        setStartFailed(false)
      }),
      EventsOn('core-stopping', () => {
        lifecycleRevision.current.core++
        setOperation('stopping')
      }),
      EventsOn('core-restarting', () => {
        lifecycleRevision.current.core++
        setOperation('restarting')
      }),
      EventsOn<Backend.StartupStatus>('startup-status', status => {
        lifecycleRevision.current.startup++
        setStartupStatus(status)
      }),
      EventsOn<Backend.ServiceFailure>('service-failure', failure => {
        lifecycleRevision.current.failure++
        setServiceFailure(failure)
      }),
      EventsOn<string | null>('proxy-recovery-error', error => {
        lifecycleRevision.current.proxy++
        setProxyError(error)
      }),
      EventsOn<boolean>('core-busy', busy => {
        lifecycleRevision.current.core++
        setCoreBusy(busy)
        if (!busy) setOperation()
      }),
      EventsOn<boolean>('status', (isRunning) => {
        lifecycleRevision.current.core++
        setRunning(isRunning)
        if (isRunning) {
          setStartFailed(false)
          if (nativeOperationRef.current === 'starting' || nativeOperationRef.current === 'restarting') setRestartRequired(false)
        }
      }),
      EventsOn<StateSyncDto>('state-sync', (state) => {
        modeRevision.current++
        if (inboundOverrideRef.current.enabled && !state.tunMode && !state.sysProxy && !defaultModePersisted.current) {
          defaultModePersisted.current = true
          confirmMode({ tunMode: false, sysProxy: true })
          void persistMode(false, true)
        } else confirmMode(state)
      }),
      EventsOn<number>('download-progress', (progress) => {
        if (updateStateRef.current === 'updating') setDownloadProgress(progress)
        if (programUpdateStateRef.current === 'updating') setProgramDownloadProgress(progress)
      }),
      EventsOn<string>('onAppLog', (line) => {
        logRevision.current++
        pendingLog.current = appendLog(pendingLog.current, line)
        if (logTimer.current !== undefined) return
        logTimer.current = window.setTimeout(() => {
          const batch = pendingLog.current
          pendingLog.current = ''
          logTimer.current = undefined
          setAppLogContent(previous => appendLog(previous, batch))
        }, 100)
      }),
    ]

    void (async () => {
      try {
        await Backend.waitForEventsReady()
        if (cancelled) return
        void Backend.getProductVersion().then(version => {
          if (!cancelled && isVersion(version)) setProgramLocalVer(version)
        }).catch(() => {})
        const revision = { ...lifecycleRevision.current }
        const modeVersion = modeRevision.current
        const request = ++initReadRevision.current
        const data = await Backend.getInitData()
        if (!cancelled) {
          if (request === initReadRevision.current) applyInitData(data, revision, modeVersion, true)
          setInitialized(true)
        }
        await readLogSnapshot(() => cancelled).catch(() => {})
      } catch {
        if (!cancelled) setInitializationFailed(true)
      }
    })()

    return () => {
      cancelled = true
      window.clearTimeout(logTimer.current)
      logTimer.current = undefined
      pendingLog.current = ''
      unlisten.forEach((remove) => remove())
      timeoutRefs.current.splice(0).forEach((timeout) => window.clearTimeout(timeout))
    }
  }, [applyInitData, confirmMode, readLogSnapshot, persistMode, initializationAttempt, setOperation])

  const handleServiceToggle = useCallback(async () => {
    const saving = modeSaveInFlight.current
    if (isProcessing || serviceToggleInFlight.current || saving === 'applying' || authorizationInFlight.current || inboundOverrideWrite.current) return undefined
    if (!coreExists) {
      return { error: 'kernel-missing' }
    }

    serviceToggleInFlight.current = true
    setIsProcessing(true)
    const willStart = !running
    setLocalOperation(willStart ? 'starting' : 'stopping')
    if (willStart) setStartFailed(false)
    try {
      if (saving && !await saving) return undefined
      const result = await Backend.SetServiceRunning(willStart)
      if (result === 'permission-required') { setPermissionPending(true); setPermissionDialog('connect'); return }
      if (!['Success', 'Stopped', 'Already stopped'].includes(result)) {
        if (result === 'config-missing') { setProfileReady(false); return { error: result } }
        if (willStart) setStartFailed(true)
        else if (result !== 'Error: Failed to restore system proxy') setErrorAlert(result)
      } else if (inboundOverrideRef.current.restartRequired) {
        await refreshData().catch(error => setErrorAlert(error instanceof Error ? error.message : String(error)))
      }
    } catch (error) {
      if (willStart) setStartFailed(true)
      else setErrorAlert(error instanceof Error ? error.message : String(error))
    } finally {
      serviceToggleInFlight.current = false
      setLocalOperation(undefined)
      setIsProcessing(false)
    }
  }, [coreExists, isProcessing, refreshData, running, setErrorAlert])

  const changeInboundOverride = useCallback(async (enabled: boolean) => {
    const state = inboundOverrideRef.current
    if (!state.editable || state.enabled === enabled || isProcessing || modeSaveInFlight.current
      || serviceToggleInFlight.current || inboundOverrideWrite.current) return
    inboundOverrideWrite.current = true
    setSavingInboundOverride(true)
    setErrorAlert('')
    try {
      const next = await Backend.SetInboundOverride(enabled)
      lifecycleRevision.current.inbound++
      confirmInboundOverride(next)
    } catch (error) {
      setErrorAlert(error instanceof Error ? error.message : String(error))
    } finally {
      inboundOverrideWrite.current = false
      setSavingInboundOverride(false)
    }
  }, [confirmInboundOverride, isProcessing, setErrorAlert])

  const handleSwitchMode = useCallback(async (target: ConnectionMode) => {
    if (isProcessing || serviceToggleInFlight.current || modeSaveInFlight.current || inboundOverrideWrite.current || !inboundOverrideRef.current.enabled) return undefined
    const previous = confirmedMode.current
    if (target.tunMode === previous.tunMode && target.sysProxy === previous.sysProxy) return undefined
    if (!coreExists) {
      return { error: 'kernel-missing' }
    }
    modeSaveInFlight.current = 'applying'
    setPendingMode({ ...target, wasRunning: running })
    if (running) setIsProcessing(true)
    const revision = modeRevision.current
    try {
      if (!running) {
        const saving = persistMode(target.tunMode, target.sysProxy).then(saved => {
          if (!saved || revision !== modeRevision.current) return
          modeRevision.current++
          confirmMode(target)
          return target
        })
        modeSaveInFlight.current = saving
        await saving
        return undefined
      }
      setLocalOperation('restarting')
      const result = await Backend.ApplyState(target.tunMode, target.sysProxy)
      if (result === 'permission-required') { setPermissionPending(true); setPermissionDialog('connect'); return }
      if (result === 'Success' && revision === modeRevision.current) {
        modeRevision.current++
        confirmMode(target)
      } else if (!['Success', 'Stopped', 'Already stopped'].includes(result)) {
        confirmMode(previous)
        if (result !== 'config-missing') setErrorAlert(cleanLog(result))
      }
      return result === 'config-missing' ? { error: 'config-missing' } : undefined
    } catch (error) {
      const message = cleanLog(error instanceof Error ? error.message : String(error))
      confirmMode(previous)
      setErrorAlert(message)
      return undefined
    } finally {
      modeSaveInFlight.current = null
      setPendingMode(undefined)
      if (running) {
        setLocalOperation(undefined)
        setIsProcessing(false)
      }
    }
  }, [confirmMode, coreExists, isProcessing, persistMode, running, setErrorAlert])

  const handleRestartCore = useCallback(async () => {
    if (isProcessing || modeSaveInFlight.current || inboundOverrideWrite.current) return
    setIsProcessing(true)
    setLocalOperation('restarting')
    try {
      const result = await Backend.RestartCore()
      if (result === 'permission-required') { setPermissionPending(true); setPermissionDialog('connect'); return }
      if (result !== 'Success') {
        setStartFailed(true)
        setErrorAlert(result)
      } else if (inboundOverrideRef.current.restartRequired) {
        await refreshData().catch(error => setErrorAlert(error instanceof Error ? error.message : String(error)))
      }
    } catch (error) {
      const message = cleanLog(error instanceof Error ? error.message : String(error))
      setStartFailed(true)
      setErrorAlert(message)
    } finally {
      setLocalOperation(undefined)
      setIsProcessing(false)
    }
  }, [isProcessing, refreshData, setErrorAlert])

  const handleMirrorToggle = useCallback(async () => {
    const next = !mirrorEnabled
    const result = await Backend.SaveSettings(mirrorUrl, next)
    if (result === 'Success') setMirrorEnabled(next)
    else setErrorAlert(result)
  }, [mirrorEnabled, mirrorUrl, setErrorAlert])

  const handleAutoConnectChange = useCallback(async (state: string) => {
    const result = await Backend.SetAutoConnect(state)
    if (result === 'Success') setAutoConnectState(state)
    else setErrorAlert(result)
  }, [setErrorAlert])

  const handleIPv6Toggle = useCallback(async () => {
    const next = !ipv6Enabled
    const result = await Backend.ToggleIPv6(next)
    if (result === 'Success') setIpv6Enabled(next)
    else setErrorAlert(result)
  }, [ipv6Enabled, setErrorAlert])

  const handlePreReleaseToggle = useCallback(async () => {
    if (updateChannelChanging.current || kernelUpdateInFlight.current || programUpdateCheckInFlight.current || programUpdateStateRef.current === 'updating') return
    updateChannelChanging.current = true
    setIsChangingUpdateChannel(true)
    try {
      const next = !preRelease
      const result = await Backend.SetPreRelease(next)
      if (result !== 'Success') throw new Error(result)
      setPreRelease(next)
      setRemoteVer('Unknown')
      setUpdateState('idle')
      setProgramUpdateState('idle')
    } catch (error) {
      setErrorAlert(error instanceof Error ? error.message : String(error))
    } finally {
      updateChannelChanging.current = false
      setIsChangingUpdateChannel(false)
    }
  }, [preRelease, setErrorAlert, setProgramUpdateState, setUpdateState])

  const handleLogLevelChange = useCallback(async (level: string) => {
    const result = await Backend.SetLogConfig(level, logToFile)
    if (result === 'Success') setLogLevel(level)
    else setErrorAlert(result)
  }, [logToFile, setErrorAlert])

  const handleLogToFileToggle = useCallback(async () => {
    const next = !logToFile
    const result = await Backend.SetLogConfig(logLevel, next)
    if (result === 'Success') setLogToFile(next)
    else setErrorAlert(result)
  }, [logLevel, logToFile, setErrorAlert])

  const handleCloseBehaviorChange = useCallback(async (behavior: string) => {
    const result = await Backend.SetCloseBehavior(behavior)
    if (result === 'Success') setCloseBehavior(behavior)
    else setErrorAlert(result)
  }, [setErrorAlert])

  const switchProfile = useCallback(async (id: string) => {
    if (activeProfile?.id === id) return
    if (isProcessing || profilesSaving.current || modeSaveInFlight.current) throw new Error('Could not switch profile')
    profilesSaving.current = true
    setIsProcessing(true)
    try {
      const result = await Backend.SelectProfile(id)
      if (result !== 'Success') throw new Error(cleanLog(result))
      await refreshData()
    } catch (error) {
      await refreshData().catch(() => {})
      throw error
    } finally {
      profilesSaving.current = false
      setIsProcessing(false)
    }
  }, [activeProfile?.id, isProcessing, refreshData])

  const updateActiveProfile = useCallback(async () => {
    if (isProcessing || modeSaveInFlight.current) return false
    setIsProcessing(true)
    try {
      const result = await Backend.UpdateActiveProfile()
      if (result !== 'Success') {
        setErrorAlert(cleanLog(result))
        return false
      }
      await refreshData()
      return true
    } catch (error) {
      const message = cleanLog(error instanceof Error ? error.message : String(error))
      setErrorAlert(message)
      return false
    } finally {
      setIsProcessing(false)
    }
  }, [isProcessing, refreshData, setErrorAlert])

  const mutateProfile = useCallback(async (command: ProfileCommand) => {
    if (profilesSaving.current || isProcessing || modeSaveInFlight.current) throw new Error('Operation failed')
    profilesSaving.current = true
    setIsSavingProfiles(true)
    try {
      if (command.kind === 'removeProfile') await Backend.DeleteProfile(command.id)
      else if (command.id === null) await Backend.AddProfile(command.requestId ?? crypto.randomUUID(), command.name, command.address)
      else {
        const result = await Backend.EditProfile(command.id, command.name, command.address)
        if (result !== 'Success') throw new Error(cleanLog(result))
      }
      await refreshData()
    } finally {
      profilesSaving.current = false
      setIsSavingProfiles(false)
    }
  }, [isProcessing, refreshData])

  const loadAppLog = useCallback(async () => {
    try {
      await readLogSnapshot()
    } catch {
      setErrorAlert('Failed to load app log')
    }
  }, [readLogSnapshot, setErrorAlert])

  const clearAppLog = useCallback(async () => {
    const result = await Backend.ClearAppLog()
    if (result === 'Success') {
      logRevision.current++
      pendingLog.current = ''
      window.clearTimeout(logTimer.current)
      logTimer.current = undefined
      setAppLogContent('')
      await loadAppLog()
    } else setErrorAlert(result)
  }, [loadAppLog, setErrorAlert])

  const copyAppLog = useCallback(async () => {
    if (!appLogContent) return
    try {
      await navigator.clipboard.writeText(appLogContent)
      setCopyState('COPIED!')
      window.setTimeout(() => setCopyState('Copy'), 2000)
    } catch {
      setErrorAlert('Failed to copy app log')
    }
  }, [appLogContent, setErrorAlert])

  const checkUpdate = useCallback(async () => {
    if (kernelUpdateInFlight.current || updateChannelChanging.current || programUpdateStateRef.current === 'updating') return
    kernelUpdateInFlight.current = true
    setUpdateState('checking')
    try {
      const release = await Backend.CheckUpdate()
      const version = release.version.trim()
      if (!isVersion(version)) throw new Error('The release service returned an invalid kernel version')
      setRemoteVer(version)
      setUpdateState(!coreExists || !isVersion(localVer) || isNewerVersion(version, localVer) ? 'available' : 'latest')
    } catch {
      setUpdateState('checkError')
    } finally {
      kernelUpdateInFlight.current = false
    }
  }, [coreExists, localVer, setUpdateState])

  const performUpdate = useCallback(async () => {
    if (kernelUpdateInFlight.current || updateChannelChanging.current || programUpdateStateRef.current === 'updating') return
    kernelUpdateInFlight.current = true
    setUpdateState('updating')
    setDownloadProgress(0)
    try {
      // update_kernel already resolves the release, verifies and installs it.
      const result = await Backend.UpdateKernel(mirrorEnabled ? mirrorUrl : '', isVersion(remoteVer) ? remoteVer : null)
      if (result !== 'Success') throw new Error(result)
      const data = await refreshData()
      if (!data.coreExists || !isVersion(data.localVersion)) throw new Error('Could not verify the installed kernel version')
      setUpdateState('success')
      timeoutRefs.current.push(window.setTimeout(() => {
        if (updateStateRef.current === 'success') setUpdateState('idle')
      }, 2000))
    } catch {
      setUpdateState('installError')
    } finally {
      kernelUpdateInFlight.current = false
    }
  }, [remoteVer, mirrorEnabled, mirrorUrl, refreshData, setUpdateState])

  const loadOverrideEditor = useCallback(async (type: 'tun' | 'mixed') => {
    const revision = ++editorRevision.current
    editorInFlight.current = true
    setEditorBusy(true)
    setEditingType(type)
    setEditorError('')
    setEditorContent('')
    setEditorOriginalContent('')
    setEditorDefaultContent('')
    try {
      const [content, defaultRaw] = await Promise.all([Backend.getOverride(type), Backend.getDefaultOverride(type)])
      if (revision !== editorRevision.current) return
      const format = (value: string) => { try { return JSON.stringify(JSON.parse(value), null, 2) } catch { return value } }
      setEditorContent(format(content))
      setEditorOriginalContent(format(content))
      setEditorDefaultContent(format(defaultRaw))
      setSaveBtnText('Save')
    } catch (error) {
      if (revision === editorRevision.current) setEditorError(error instanceof Error ? error.message : 'Failed to load override configuration')
    } finally {
      if (revision === editorRevision.current) { editorInFlight.current = false; setEditorBusy(false) }
    }
  }, [])

  const openEditor = useCallback(async (type: EditingType) => {
    setShowEditor(true)
    setEditingType(type)
    setSaveBtnText('Save')
    setEditorError('')
    setEditorContent('')
    setEditorOriginalContent('')
    if (type === 'mirror') {
      setEditorContent(mirrorUrl)
      setEditorOriginalContent(mirrorUrl)
      setEditorDefaultContent('https://gh-proxy.com/')
    } else await loadOverrideEditor(type)
  }, [loadOverrideEditor, mirrorUrl, setShowEditor])

  const saveEditor = useCallback(async () => {
    if (editorInFlight.current) return
    let savedContent = editorContent
    try {
      if (editingType === 'mirror') {
        const url = new URL(editorContent)
        if (!['http:', 'https:'].includes(url.protocol)) throw new Error()
      } else savedContent = JSON.stringify(JSON.parse(editorContent), null, 2)
    } catch { setEditorError(editingType === 'mirror' ? 'Invalid Mirror URL format' : 'Invalid JSON format'); return }
    const revision = editorRevision.current
    editorInFlight.current = true
    setEditorBusy(true)
    setEditorError('')
    try {
      if (editingType === 'mirror') {
        const result = await Backend.SaveSettings(savedContent, mirrorEnabled)
        if (result !== 'Success') throw new Error(result)
        setMirrorUrl(savedContent)
      } else await Backend.saveOverride(editingType, savedContent)
      if (revision !== editorRevision.current) return
      setEditorContent(savedContent)
      setEditorOriginalContent(savedContent)
      setSaveBtnText('Saved')
      if (running && editingType !== 'mirror') setRestartRequired(true)
      setShowEditor(false)
    } catch (error) {
      if (revision === editorRevision.current) setEditorError(error instanceof Error ? error.message : String(error))
    } finally {
      if (revision === editorRevision.current) { editorInFlight.current = false; setEditorBusy(false) }
    }
  }, [editorContent, editingType, mirrorEnabled, running, setShowEditor])

  const confirmReset = useCallback(async () => {
    if (editorInFlight.current) return
    setShowResetConfirm(false)
    if (editingType === 'mirror') { setEditorContent('https://gh-proxy.com/'); return }
    const revision = editorRevision.current
    editorInFlight.current = true
    setEditorBusy(true)
    try {
      await Backend.resetOverride(editingType)
      if (running) setRestartRequired(true)
      if (revision === editorRevision.current) await loadOverrideEditor(editingType)
    } catch (error) {
      if (revision === editorRevision.current) setEditorError(error instanceof Error ? error.message : String(error))
    } finally {
      if (revision === editorRevision.current) { editorInFlight.current = false; setEditorBusy(false) }
    }
  }, [editingType, loadOverrideEditor, running])

  const switchEditorTab = useCallback(async (type: 'tun' | 'mixed') => {
    if (!editorInFlight.current && type !== editingType) await loadOverrideEditor(type)
  }, [editingType, loadOverrideEditor])

  const checkProgramUpdate = useCallback(async (background = false) => {
    if (!programUpdatesEnabled) return
    if (programUpdateCheckInFlight.current || updateChannelChanging.current || programUpdateStateRef.current === 'updating') return
    programUpdateCheckInFlight.current = true
    setProgramUpdateState('checking')
    try {
      let localVersion = programLocalVer
      if (!isVersion(localVersion)) {
        localVersion = await Backend.getProductVersion()
        if (!isVersion(localVersion)) throw new Error('Could not read the application version')
        setProgramLocalVer(localVersion)
      }
      const result = await Backend.CheckProgramUpdate()
      if (!isVersion(result.version)) throw new Error('The release service returned an invalid application version')
      setProgramRemoteVer(result.version)
      setProgramChangelog(result.changelog)
      setProgramUpdateState(isNewerVersion(result.version, localVersion) ? 'available' : 'latest')
    } catch {
      setProgramUpdateState(background ? 'idle' : 'checkError')
    } finally {
      programUpdateCheckInFlight.current = false
    }
  }, [programLocalVer, programUpdatesEnabled, setProgramUpdateState])

  const performProgramUpdate = useCallback(async () => {
    if (programUpdateCheckInFlight.current || updateChannelChanging.current || updateStateRef.current === 'updating' || programUpdateStateRef.current === 'updating') return
    setProgramUpdateState('updating')
    setProgramDownloadProgress(0)
    try {
      const result = await Backend.UpdateProgram(mirrorEnabled ? mirrorUrl : '', programRemoteVer)
      if (result !== 'Success') throw new Error(result)
      setProgramUpdateState('success')
    } catch {
      setProgramUpdateState('installError')
    }
  }, [programRemoteVer, mirrorEnabled, mirrorUrl, setProgramUpdateState])

  const loadUwpApps = useCallback(async (draft?: string[]) => {
    setUwpLoading(true)
    try {
      const apps = await Backend.GetUWPApps()
      setUwpApps(apps || [])
      setUwpSelectedSIDs(draft ? draft.filter(sid => apps.some(app => app.sid === sid)) : (apps || []).filter((app) => app.isExempt).map((app) => app.sid))
    } catch (error) {
      setUwpApps([])
      setErrorAlert(error instanceof Error ? error.message : 'Failed to load UWP applications')
    } finally {
      setUwpLoading(false)
    }
  }, [setErrorAlert])

  const toggleUwpApp = useCallback((sid: string) => {
    setUwpSelectedSIDs((current) => current.includes(sid) ? current.filter((value) => value !== sid) : [...current, sid])
  }, [])

  const selectAllUwp = useCallback(() => setUwpSelectedSIDs(uwpApps.map((app) => app.sid)), [uwpApps])
  const deselectAllUwp = useCallback(() => setUwpSelectedSIDs([]), [])
  const uwpHasChanges = useMemo(() => {
    const current = uwpApps.filter((app) => app.isExempt).map((app) => app.sid).sort()
    const selected = [...uwpSelectedSIDs].sort()
    return current.length !== selected.length || current.some((sid, index) => sid !== selected[index])
  }, [uwpApps, uwpSelectedSIDs])

  const saveExemptions = useCallback(async () => {
    if (!elevated) { setPermissionDialog('uwp'); return false }
    setUwpSaving(true)
    try {
      const result = await Backend.SetUWPLoopbackExemptions(uwpSelectedSIDs)
      if (result === 'permission-required') { setPermissionDialog('uwp'); return false }
      if (result !== 'Success') { setErrorAlert(result); return false }
      setUwpApps((current) => current.map((app) => ({ ...app, isExempt: uwpSelectedSIDs.includes(app.sid) })))
      return true
    } catch (error) {
      setErrorAlert(error instanceof Error ? error.message : String(error))
      return false
    } finally {
      setUwpSaving(false)
    }
  }, [elevated, setErrorAlert, uwpSelectedSIDs])

  const continueHandoff = useCallback(async () => {
    const updating = initialHandoff?.kind === 'update'
    if (updating) {
      setProgramRemoteVer(initialHandoff.version)
      setProgramUpdateState('updating')
      setProgramDownloadProgress(0)
    }
    try {
      if (updating) setProgramLocalVer(await Backend.getProductVersion())
      await Backend.ContinueHandoff()
      if (updating) setProgramUpdateState('success')
      else setInitialHandoff(null)
    } catch (error) {
      if (updating) setProgramUpdateState('installError')
      else setErrorAlert(error instanceof Error ? error.message : String(error))
    }
  }, [initialHandoff, setErrorAlert, setProgramUpdateState])

  const authorize = useCallback(async () => {
    if (authorizationInFlight.current) return
    authorizationInFlight.current = true
    setAuthorizing(true)
    try {
      await Backend.Authorize(permissionDialog === 'uwp' ? uwpSelectedSIDs : undefined)
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error)
      if (!message.includes('Authorization cancelled')) setErrorAlert(message)
    } finally {
      authorizationInFlight.current = false
      setAuthorizing(false)
      setPermissionDialog(null)
    }
  }, [permissionDialog, setErrorAlert, uwpSelectedSIDs])

  const isEditorChanged = editorContent !== editorOriginalContent

  const value = useMemo<AppContextValue>(() => ({
    initialized, initializationFailed, retryInitialization, running, coreExists, profileReady, proxyError, serviceOperation,
    startupStatus, serviceFailure: startFailed ? 'startFailed' : serviceFailure, permissionPending, restartRequired,
    inboundOverride, savingInboundOverride, changeInboundOverride,
    tunMode, sysProxy, isProcessing, pendingMode, showErrorAlert, errorAlertMessage,
    elevated, permissionDialog, setPermissionDialog, authorizing, authorize, initialHandoff, continueHandoff,
    autoConnectState, mirrorUrl, mirrorEnabled, ipv6Enabled, preRelease, logLevel, logToFile, closeBehavior,
    windowCloseRequested, setWindowCloseRequested,
    refreshData, handleServiceToggle, handleSwitchMode, handleRestartCore, handleMirrorToggle,
    handleAutoConnectChange, handleIPv6Toggle, handlePreReleaseToggle, handleLogLevelChange, handleLogToFileToggle,
    handleCloseBehaviorChange, setErrorAlert,
    profiles, activeProfile, switchProfile, updateActiveProfile, mutateProfile, isSavingProfiles,
    localVer, remoteVer, updateState, downloadProgress, checkUpdate, performUpdate, showEditor, setShowEditor,
    editingType, editorContent, setEditorContent, editorDefaultContent, isEditorChanged, saveBtnText, showResetConfirm,
    setShowResetConfirm, editorError, editorBusy, switchEditorTab, openEditor, saveEditor, confirmReset,
    programUpdatesEnabled, programLocalVer, programRemoteVer, programUpdateState, programDownloadProgress, programChangelog, checkProgramUpdate,
    performProgramUpdate, isChangingUpdateChannel, colorScheme, themeMode, isDark, setColorScheme, setThemeMode,
    appearanceReady, appearanceError,
    uwpApps, uwpSelectedSIDs, uwpLoading, uwpSaving, uwpHasChanges, loadUwpApps, toggleUwpApp, selectAllUwp,
    deselectAllUwp, saveExemptions,
  }), [
    elevated, permissionDialog, authorizing, authorize, initialHandoff, continueHandoff,
    appearanceReady, appearanceError,
    inboundOverride, savingInboundOverride, changeInboundOverride,
    colorScheme, activeProfile, autoConnectState, closeBehavior,
    coreExists, profileReady, proxyError, downloadProgress, editorContent, editorDefaultContent, editorError, editorBusy,
    handleAutoConnectChange, handleCloseBehaviorChange, handleIPv6Toggle, handleLogLevelChange, handleLogToFileToggle,
    handleMirrorToggle, handlePreReleaseToggle, handleServiceToggle, handleSwitchMode, handleRestartCore,
    initialized, initializationFailed, retryInitialization, running, isDark, isEditorChanged, isProcessing, pendingMode, isSavingProfiles,
    loadUwpApps, localVer, mutateProfile, mirrorEnabled,
    mirrorUrl, serviceOperation, startupStatus, serviceFailure, startFailed, permissionPending, restartRequired,
    openEditor, performProgramUpdate, performUpdate, preRelease, profiles, checkProgramUpdate, checkUpdate,
    programChangelog, programDownloadProgress, programLocalVer, programRemoteVer, programUpdatesEnabled, programUpdateState, refreshData,
    remoteVer, isChangingUpdateChannel, saveBtnText, saveEditor, saveExemptions, setEditorContent,
    setErrorAlert, showEditor, showErrorAlert, showResetConfirm,
    switchEditorTab, switchProfile, sysProxy, themeMode, tunMode, updateActiveProfile,
    updateState, uwpApps, uwpHasChanges, uwpLoading, uwpSaving, uwpSelectedSIDs, windowCloseRequested,
    ipv6Enabled, logLevel, logToFile, errorAlertMessage,
    setShowResetConfirm, setWindowCloseRequested, setColorScheme, setThemeMode,
    deselectAllUwp, selectAllUwp, toggleUwpApp, confirmReset,
  ])

  const themeValue = useMemo(() => ({ isDark, initialized }), [isDark, initialized])
  const logValue = useMemo<LogContextValue>(() => ({
    appLogContent, copyState, clearAppLog, copyAppLog,
  }), [appLogContent, clearAppLog, copyAppLog, copyState])

  return (
    <ThemeContext.Provider value={themeValue}>
      <AppContext.Provider value={value}>
        <LogContext.Provider value={logValue}>{children}</LogContext.Provider>
      </AppContext.Provider>
    </ThemeContext.Provider>
  )
}

export function useApp() {
  const value = useContext(AppContext)
  if (!value) throw new Error('useApp must be used inside AppProvider')
  return value
}

export function useLogs() {
  const value = useContext(LogContext)
  if (!value) throw new Error('useLogs must be used inside AppProvider')
  return value
}

export function useTheme() {
  const value = useContext(ThemeContext)
  if (!value) throw new Error('useTheme must be used inside AppProvider')
  return value
}
