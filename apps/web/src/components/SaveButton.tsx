import { useEffect, useRef } from 'react'
import { Button, type ButtonProps } from '@notulen/ui'
import { isMac } from './CommandPalette'

/** The button that saves a page. ⌘S / Ctrl+S presses it, unless a dialog is open or it is disabled. */
export function SaveButton(props: ButtonProps) {
  const ref = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== 's' || !(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey) return
      e.preventDefault()
      if (!e.repeat && !document.querySelector('[role="dialog"]')) ref.current?.click()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  return <Button ref={ref} shortcut={isMac ? '⌘S' : 'Ctrl S'} {...props} />
}
