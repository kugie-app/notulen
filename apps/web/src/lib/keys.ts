import { useEffect, useRef, type KeyboardEvent } from 'react'

/** Marks one line of a line editor for useNextLine. */
export const LINE = { 'data-line': '' }

const box = 'input:not([disabled]):not([type="hidden"])'

/**
 * Enter in a line editor goes to the next line, adding one after the last.
 * Put the returned handler on the element around the lines, and LINE on each.
 * Pickers keep Enter for choosing. In a form it also stops Enter from saving
 * a document that is still being typed. Leave `add` out where lines are fixed.
 */
export function useNextLine(count: number, add?: () => void) {
  const waiting = useRef<HTMLElement | null>(null)
  useEffect(() => {
    const root = waiting.current
    waiting.current = null
    const lines = root?.querySelectorAll('[data-line]')
    lines?.[lines.length - 1]?.querySelector<HTMLInputElement>(box)?.focus()
  }, [count])
  return (e: KeyboardEvent<HTMLElement>) => {
    if (e.key !== 'Enter' || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey || e.defaultPrevented || e.nativeEvent.isComposing) return
    const el = e.target
    // Dialogs opened from a line are children in React but not in the page.
    if (!(el instanceof HTMLInputElement) || !e.currentTarget.contains(el)) return
    const line = el.closest('[data-line]')
    if (!line) return
    e.preventDefault()
    if (e.repeat || el.getAttribute('role') === 'combobox') return
    const lines = [...e.currentTarget.querySelectorAll('[data-line]')]
    const next = lines[lines.indexOf(line) + 1]
    if (next) return next.querySelector<HTMLInputElement>(box)?.focus()
    if (!add) return
    waiting.current = e.currentTarget
    add()
  }
}
