export type ServiceOperation = 'starting' | 'stopping' | 'restarting' | 'working' | 'recovering' | 'installingCore'
export type ServiceState = 'loading' | 'unavailable' | 'running' | 'stopped'
export type ServiceIssue = 'coreMissing' | 'configMissing' | 'detecting' | 'standby' | 'networkTimeout' | 'networkUnverified'
  | 'permissionRequired' | 'startupFailed' | 'startFailed' | 'coreExited' | 'recoveryFailed'

export interface ServiceStatus {
  state: ServiceState
  operation?: ServiceOperation
  issue?: ServiceIssue
}

const serviceIssueCopy: Record<ServiceIssue, readonly [title: string, description?: string]> = {
  coreMissing: ['Core missing'],
  configMissing: ['Configuration missing', 'Add a configuration or update the selected one.'],
  detecting: ['Checking network'],
  standby: ['Smart standby', 'Direct access is available.'],
  networkTimeout: ['Network check timed out', 'Check your connection.'],
  networkUnverified: ['Could not verify the network', 'Check your connection or sign in.'],
  permissionRequired: ['Administrator permission needed'],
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
  networkTimeout: 'Network timeout', networkUnverified: 'Network unverified', permissionRequired: 'Needs approval', startupFailed: 'Auto-start failed',
  startFailed: 'Start failed', coreExited: 'Core exited', recoveryFailed: 'Proxy recovery failed',
}

export function serviceStatusLabel({ state, operation, issue }: ServiceStatus) {
  if (state === 'loading') return 'Loading…'
  if (state === 'unavailable') return 'Status unavailable'
  if (operation) return operationLabels[operation]
  if (issue && (state === 'stopped' || issue === 'permissionRequired' || issue === 'recoveryFailed')) return issueLabels[issue]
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
  return { title: 'Ready to start', description: 'Start sing-box to see connections and traffic.' }
}
