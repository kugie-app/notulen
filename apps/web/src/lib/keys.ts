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

/** Whether a key press belongs to a text field or an open dialog rather than the page. */
export function isTyping(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null
  return Boolean(el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName) || el.closest?.('[role="dialog"],[role="listbox"],[role="menu"]')))
}

/**
 * Page shortcuts: { j: down, ' ': toggle, 'mod+enter': send }. Plain keys are
 * ignored while typing, in dialogs, and on a focused button for Enter and
 * Space; "mod+" ones (⌘ or Ctrl) work in fields too.
 */
export function useKeys(map: Record<string, (() => void) | undefined>, enabled = true) {
  const ref = useRef(map)
  useEffect(() => {
    ref.current = map
  })
  useEffect(() => {
    if (!enabled) return
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.altKey || (e.repeat && e.key === 'Enter') || document.querySelector('[role="dialog"]')) return
      const mod = e.metaKey || e.ctrlKey
      const key = e.key.toLowerCase()
      if (!mod && isTyping(e.target)) return
      if (!mod && (key === 'enter' || key === ' ') && (e.target as HTMLElement | null)?.closest?.('button,a')) return
      const fn = ref.current[mod ? `mod+${key}` : key]
      if (!fn) return
      e.preventDefault()
      fn()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [enabled])
}
