export async function copyText(text: string) {
  if (navigator.clipboard) return navigator.clipboard.writeText(text)
  const focused = document.activeElement
  const selection = document.createElement('textarea')
  selection.value = text
  selection.readOnly = true
  selection.style.cssText = 'position:fixed; opacity:0; inset:0; pointer-events:none'
  document.body.append(selection)
  try {
    selection.select()
    if (!document.execCommand('copy')) throw new Error('Clipboard unavailable')
  } finally {
    selection.remove()
    if (focused instanceof HTMLElement) focused.focus({ preventScroll: true })
  }
}
