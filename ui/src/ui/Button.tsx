import { Button as FluentButton, mergeClasses, type ButtonProps } from '@fluentui/react-components'
import type { Ref } from 'react'

export function Button({ appearance = 'secondary', className, ...props }: ButtonProps & { ref?: Ref<HTMLButtonElement> }) {
  const raised = appearance === 'secondary' || appearance === 'primary'
  return <FluentButton {...props} appearance={appearance} className={mergeClasses(raised && 'ui-raised-button', className)} />
}
