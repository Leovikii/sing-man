import type { Status } from './types'
import type { HostCommand } from './host'
import type { UpdateState } from './UpdateAction'

// Only the submitting section needs per-control feedback. Lock other writers as a group.
export function settingsActivity(command: HostCommand | null) {
  switch (command?.kind) {
    case undefined: return undefined
    case 'selectProfile': case 'update': return 'profile'
    case 'setConfigOverrides': case 'setInboundOverride': case 'setIPv6Override': case 'setLogLevel': return 'overrides'
    case 'mode': return command.value === 'config' || command.value === 'all' ? 'ports' : 'service'
    case 'saveSettings': case 'setAccelerate': return 'general'
    case 'setUpdatePreview': case 'checkUpdate': case 'installUpdate': case 'cancelDownload': return 'versions'
    default: return 'service'
  }
}

export function powerActionState(status: Status, busy: boolean, changingMode: boolean) {
  const canStart = status === 'stopped' || status === 'standby' || status === 'error' || status === 'coreExited' ||
    status === 'networkTimeout' || status === 'detecting' || status === 'networkUnverified'
  return { canStart, powerBusy: (!canStart && status !== 'running') || (busy && !(changingMode && canStart)) }
}

export function updateLocksActions(state: UpdateState) {
  return state === 'checking' || state === 'updating'
}

export type ServiceOperation = 'starting' | 'stopping' | 'restarting' | 'working' | 'recovering' | 'installingCore'
export type ServiceState = 'loading' | 'unavailable' | 'running' | 'stopped'
export type ServiceIssue = 'coreMissing' | 'configMissing' | 'detecting' | 'standby' | 'networkTimeout' | 'networkUnverified'
  | 'kernelServiceUnavailable' | 'startupFailed' | 'startFailed' | 'coreExited' | 'recoveryFailed'

export interface ServiceStatus {
  state: ServiceState
  operation?: ServiceOperation
  issue?: ServiceIssue
}

const serviceIssueCopy: Record<ServiceIssue, readonly [title: string, description?: string]> = {
  coreMissing: ['Core missing'],
  configMissing: ['Configuration missing', 'Add a configuration or update the selected one.'],
  detecting: ['Checking network'],
  standby: ['Smart standby'],
  networkTimeout: ['Network check timed out', 'Check your connection.'],
  networkUnverified: ['Could not verify the network', 'Check your connection or sign in.'],
  kernelServiceUnavailable: ['Kernel service unavailable', 'Run the Sing Man installer to repair the kernel service.'],
  startupFailed: ['Auto-start failed'],
  startFailed: ['Could not start sing-box'],
  coreExited: ['sing-box stopped unexpectedly'],
  recoveryFailed: ['System proxy recovery failed', 'Restore the system proxy to continue.'],
}

const operationLabels: Record<ServiceOperation, string> = {
  starting: 'Starting…', stopping: 'Stopping…', restarting: 'Restarting…', working: 'Working…',
  recovering: 'Restoring system proxy…', installingCore: 'Downloading sing-box…',
}

const issueLabels: Record<ServiceIssue, string> = {
  coreMissing: 'Core missing', configMissing: 'No configuration', detecting: 'Checking network', standby: 'Smart standby',
  networkTimeout: 'Network timeout', networkUnverified: 'Network unverified', kernelServiceUnavailable: 'Kernel service unavailable', startupFailed: 'Auto-start failed',
  startFailed: 'Start failed', coreExited: 'Core exited', recoveryFailed: 'Proxy recovery failed',
}

export function serviceStatusLabel({ state, operation, issue }: ServiceStatus) {
  if (state === 'loading') return 'Loading…'
  if (state === 'unavailable') return 'Status unavailable'
  if (operation) return operationLabels[operation]
  if (issue && state === 'stopped') return issueLabels[issue]
  return state === 'running' ? 'Running' : 'Stopped'
}

export function serviceStatusContent(status: ServiceStatus) {
  const { state, operation, issue } = status
  if (state === 'loading') return { title: 'Loading Sing Man…', loading: true }
  if (state === 'unavailable') return { title: 'Could not load Sing Man' }
  if (operation) return { title: operationLabels[operation], loading: operation !== 'installingCore' }
  if (issue) {
    const [title, description] = serviceIssueCopy[issue]
    const offerLogs = issue === 'startupFailed' || issue === 'startFailed' || issue === 'coreExited'
    return { title, description, loading: issue === 'detecting', offerLogs }
  }
  if (state === 'running') return { title: 'Running' }
  return { title: 'Ready to start' }
}
