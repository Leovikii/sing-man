import { ApplicationLogs } from 'sing-ui/application-logs'
import { useLogs } from '../state/AppContext'

export function AppLogs() {
  const live = useLogs()
  return <ApplicationLogs text={live.appLogContent} copied={live.copyState === 'COPIED!'}
    onCopy={() => void live.copyAppLog()} onClear={() => void live.clearAppLog()} />
}
