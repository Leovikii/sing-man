import type { ReactNode } from 'react'
import logo from '../assets/sing-man.svg'

export function WindowTitleBar({ children, indicator, nativeDrag = false }: {
  children: ReactNode
  indicator?: ReactNode
  nativeDrag?: boolean
}) {
  const drag = nativeDrag || undefined
  return <header className="winbox-titlebar">
    <div className={nativeDrag ? 'winbox-title winbox-drag-region native-drag-region' : 'winbox-title'} data-tauri-drag-region={drag}>
      <img src={logo} className="winbox-logo" alt="" data-tauri-drag-region={drag} />
      <span data-tauri-drag-region={drag}>Sing Man</span>{indicator}
    </div>
    <div className="winbox-window-actions">{children}</div>
  </header>
}
