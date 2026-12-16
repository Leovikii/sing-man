import { Button as FluentButton, mergeClasses, Tooltip, type ButtonProps } from '@fluentui/react-components'
import { Eye20Regular, EyeOff20Regular } from '@fluentui/react-icons'
import type { Ref } from 'react'

export function Button({ appearance = 'secondary', className, ...props }: ButtonProps & { ref?: Ref<HTMLButtonElement> }) {
  const raised = appearance === 'secondary' || appearance === 'primary'
  return <FluentButton {...props} appearance={appearance} className={mergeClasses(raised && 'ui-raised-button', className)} />
}

export function SettingsAction(props: ButtonProps) {
  return <Button {...props} className="settings-action" />
}

export function IconButton({ label, description, className, ...props }: Omit<Extract<ButtonProps, { as?: 'button' }>, 'aria-label'> & {
  label: string
  description?: string
  ref?: Ref<HTMLButtonElement>
}) {
  return <Tooltip content={description ?? label} relationship={description ? 'description' : 'label'}>
    <Button {...props} className={mergeClasses('ui-icon-button', className)} aria-label={label} />
  </Tooltip>
}

export function PasswordVisibilityButton({ visible, label, onToggle }: {
  visible: boolean
  label: string
  onToggle(): void
}) {
  return <IconButton type="button" appearance="subtle" size="small" label={label}
    icon={visible ? <EyeOff20Regular /> : <Eye20Regular />} onClick={onToggle} />
}

export function showOverflowTitle({ currentTarget }: { currentTarget: HTMLElement }) {
  const el = currentTarget
  if (el.scrollWidth > el.clientWidth || el.scrollHeight > el.clientHeight) el.title = el.textContent ?? ''
  else el.removeAttribute('title')
}
