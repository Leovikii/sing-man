import type { ReactNode } from 'react'
import { Tooltip } from '@fluentui/react-components'
import { Button } from './Button'
import { Dismiss16Regular, Subtract16Regular } from '@fluentui/react-icons'
import logo from '../assets/sing-man.svg'
import './window-title-bar.css'

export function WindowCaptionButtons({ label, minimize, close }: {
  label: string
  minimize: { label: string; onClick: () => void }
  close: { label: string; onClick: () => void }
}) {
  return <div className="window-caption-controls" role="group" aria-label={label}>
    <Tooltip content={minimize.label} relationship="label">
      <Button appearance="subtle" className="window-caption-button" icon={<Subtract16Regular />} aria-label={minimize.label} onClick={minimize.onClick} />
    </Tooltip>
    <Tooltip content={close.label} relationship="label">
      <Button appearance="subtle" className="window-caption-button window-caption-close" icon={<Dismiss16Regular />} aria-label={close.label} onClick={close.onClick} />
    </Tooltip>
  </div>
}

export function WindowTitleBar({ children }: { children: ReactNode }) {
  return <header className="sing-man-titlebar">
    <div className="sing-man-title">
      <img src={logo} className="sing-man-logo" alt="" />
      <span className="window-brand-title">Sing Man</span>
    </div>
    <div className="sing-man-window-actions">{children}</div>
  </header>
}
