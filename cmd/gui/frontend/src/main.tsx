import { createRoot } from 'react-dom/client'
import { FrontendApp, type FrontendHost } from 'sing-ui'
import './window.css'

type WailsRuntime = {
  Call: { ByName<T>(method: string, ...args: unknown[]): Promise<T> }
  Events: { On(name: string, listener: () => void): () => void }
}

const runtimePath = '/wails/runtime.js'
const runtime: WailsRuntime = await import(/* @vite-ignore */ runtimePath)
const service = 'main.Backend.'
const call = <T,>(method: string, ...args: unknown[]) => runtime.Call.ByName<T>(service + method, ...args)
const checked = async <T,>(signal: AbortSignal, request: () => Promise<T>) => {
  signal.throwIfAborted()
  const result = await request()
  signal.throwIfAborted()
  return result
}

const client: FrontendHost = {
  platform: 'windows',
  appVersion: await call<string>('Version'),
  preferences: {
    read: () => call('Preferences'),
    save: preferences => call('SetPreferences', preferences),
  },
  read: signal => checked(signal, () => call('Snapshot')),
  acknowledgeTrayNotice: id => call('AcknowledgeTrayNotice', id),
  execute: (command, signal) => checked(signal, () => call('Execute', command)),
  connectDashboard: () => call('DashboardURL'),
  openDirectory: kind => call('OpenDirectory', kind),
  previewDraft: (input, signal) => checked(signal, () => call('PreviewDraft', input)),
  readConfiguration: (id, signal, preview = false) => checked(signal, () => call('Configuration', id, preview)),
  loopbackExemptions: {
    read: () => call('UWPApps'),
    save: changes => call('SetUWPExemptions', changes),
  },
  subscribe: invalidate => {
    const stop = runtime.Events.On('sing-man:snapshot', invalidate)
    let timer: number | undefined
    const schedule = () => {
      window.clearInterval(timer)
      if (!document.hidden) timer = window.setInterval(invalidate, 30000)
    }
    schedule()
    document.addEventListener('visibilitychange', schedule)
    return () => {
      stop()
      document.removeEventListener('visibilitychange', schedule)
      window.clearInterval(timer)
    }
  },
  windowControls: {
    minimize: () => call('Minimize'),
    close: () => call('CloseWindow'),
    onNativeClose: listener => runtime.Events.On('sing-man:window-close-request', listener),
    onQuitRequest: listener => runtime.Events.On('sing-man:quit-request', listener),
    hideEditor: () => call('HideEditor'),
    onCloseRequest: listener => runtime.Events.On('sing-man:close', listener),
    resolveClose: quit => call('ResolveClose', quit),
  },
}

createRoot(document.getElementById('root')!).render(<FrontendApp client={client} mica={{
  platform: 'windows',
  setWindowTheme: (mode, dark) => call('SetWindowTheme', mode, dark),
}} />)
