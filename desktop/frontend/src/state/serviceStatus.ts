import type { ServiceIssue, ServiceOperation, ServiceStatus } from 'sing-ui/service-shell'
import type { ServiceFailure, StartupStatus } from '../api/backend'

export function desktopServiceStatus(data: {
  initialized: boolean
  initializationFailed: boolean
  running: boolean
  coreExists: boolean
  profileReady: boolean
  permissionPending: boolean
  proxyError: string | null
  serviceOperation?: ServiceOperation
  serviceFailure: ServiceFailure
  startupStatus: StartupStatus
}, operation = data.serviceOperation): ServiceStatus {
  if (!data.initialized) return { state: data.initializationFailed ? 'unavailable' : 'loading' }

  let issue: ServiceIssue | undefined
  if (data.proxyError) issue = 'recoveryFailed'
  else if (data.running) issue = data.permissionPending ? 'permissionRequired' : undefined
  else if (!data.coreExists) issue = 'coreMissing'
  else if (!data.profileReady) issue = 'configMissing'
  else if (data.permissionPending) issue = 'permissionRequired'
  else if (data.startupStatus === 'Detecting') issue = 'detecting'
  else if (data.serviceFailure) issue = data.serviceFailure
  else if (data.startupStatus === 'Standby') issue = 'standby'
  else if (data.startupStatus === 'Net Timeout') issue = 'networkTimeout'
  else if (data.startupStatus === 'Network Unverified') issue = 'networkUnverified'

  return { state: data.running ? 'running' : 'stopped', operation, issue }
}
