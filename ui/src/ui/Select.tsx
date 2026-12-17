import { showOverflowTitle } from './Button'
import { Dropdown, Option, mergeClasses, type DropdownProps, type OptionProps } from '@fluentui/react-components'
import { useId } from 'react'

export function Select({ className, value, ...props }: Omit<DropdownProps, 'button' | 'expandIcon' | 'listbox'> & { value: string }) {
  const id = useId()
  return <Dropdown {...props} className={mergeClasses('ui-select', className)} appearance="outline" value={value} aria-describedby={id}
    button={{ className: 'ui-select-button', children: <span id={id} className="ui-select-value" onMouseEnter={showOverflowTitle}>{value}</span> }}
    expandIcon={{ className: 'ui-select-chevron' }} listbox={{ className: 'ui-select-options' }} />
}

export function DropdownOption(props: OptionProps) {
  return <Option {...props} checkIcon={{ className: 'dropdown-selection-marker', children: <span className="dropdown-selection-bar" aria-hidden="true" /> }} />
}
