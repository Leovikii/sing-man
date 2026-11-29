import type { Mode, Operation, PortMode, Status } from '../ui/types'
import type { UiMessage } from '../ui/text'
export { configAddress } from '../ui/host.ts'

export type Scenario = 'standby' | 'running' | 'start-failure' | 'update-failure' | 'unavailable' | 'config-missing' | 'recovery-failure'
export type ConfigurationFixture = 'profiles' | 'source'

type Entry = { time: string; level: 'INFO' | 'ERROR'; message: UiMessage }

export interface PreviewModel {
  configuration: ConfigurationFixture
  status: Status
  mode: Mode
  profile: string
  source: string
  coreVersion: string
  fault: 'start' | 'update' | null
  logs: Entry[]
  notice: { message: UiMessage; intent: 'success' | 'error' } | null
  updated: boolean
}

export function createPreview(configuration: ConfigurationFixture, scenario: Scenario): PreviewModel {
  const singleSource = configuration === 'source'
  const running = scenario === 'running' || scenario === 'update-failure'
  return {
    configuration,
    status: running ? 'running' : scenario === 'unavailable' ? 'unavailable' : scenario === 'config-missing' ? 'configMissing'
      : scenario === 'recovery-failure' ? 'recoveryFailed' : singleSource ? 'stopped' : 'standby',
    fault: scenario === 'start-failure' ? 'start' : scenario === 'update-failure' ? 'update' : null,
    mode: singleSource ? 'config' : 'tun',
    profile: 'Home',
    source: 'https://example.net/router.json',
    updated: false,
    coreVersion: '1.14.0',
    logs: singleSource ? [
      { time: '09:42:08', level: 'INFO', message: 'configLoaded' },
      { time: '09:42:09', level: 'INFO', message: 'configValid' },
      { time: '09:42:09', level: 'INFO', message: 'configuredPorts' },
    ] : [
      { time: '17:53:14', level: 'INFO', message: 'networkWaiting' },
      { time: '17:53:15', level: 'INFO', message: 'networkReady' },
      { time: '17:53:15', level: 'INFO', message: 'activeHome' },
    ],
    notice: null,
  }
}

function report(model: PreviewModel, message: UiMessage, level: Entry['level'], time: string) {
  return {
    ...model,
    logs: [...model.logs.slice(-49), { time, level, message }],
    notice: { message, intent: level === 'ERROR' ? 'error' : 'success' } as const,
  }
}

const portMessages: Record<PortMode, UiMessage> = { config: 'portConfig', common: 'portCommon', all: 'portAll' }

export function finishOperation(model: PreviewModel, operation: Operation, time: string): PreviewModel {
  const singleSource = model.configuration === 'source'
  const next = { ...model, notice: null }
  if (operation.kind === 'start' && model.fault === 'start') {
    return report({ ...next, status: 'error', fault: null }, 'startFailed', 'ERROR', time)
  }
  if (operation.kind === 'update' && model.fault === 'update') {
    return report({ ...next, fault: null }, 'updateFailed', 'ERROR', time)
  }
  switch (operation.kind) {
    case 'start':
    case 'restart': {
      const message = operation.kind === 'start' ? 'started' : 'restarted'
      return { ...report({ ...next, status: 'running' }, message, 'INFO', time), notice: null }
    }
    case 'stop':
      return { ...report({ ...next, status: 'stopped' }, 'stopped', 'INFO', time), notice: null }
    case 'retry':
      return report({ ...next, status: 'stopped' }, 'reconnected', 'INFO', time)
    case 'restore':
      return report({ ...next, updated: true }, 'restored', 'INFO', time)
    case 'dashboard':
      return report(next, 'dashboardPreview', 'INFO', time)
    case 'update': {
      const message = singleSource ? (model.status === 'running' ? 'configApplied' : 'configStaged') : 'profileUpdated'
      return report({ ...next, updated: true }, message, 'INFO', time)
    }
    case 'mode': {
      const message = singleSource ? portMessages[operation.value as PortMode] : 'modeChanged'
      if (!message) return next
      return report({ ...next, mode: operation.value }, message, 'INFO', time)
    }
  }
}
