import { Button as FluentButton, mergeClasses, Tooltip, type ButtonProps } from '@fluentui/react-components'
import type { Ref } from 'react'

export function Button({ appearance = 'secondary', className, ...props }: ButtonProps & { ref?: Ref<HTMLButtonElement> }) {
  const raised = appearance === 'secondary' || appearance === 'primary'
  return <FluentButton {...props} appearance={appearance} className={mergeClasses(raised && 'ui-raised-button', className)} />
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
