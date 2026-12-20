import { useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'

export type FloatingSide = 'top' | 'bottom'

/**
 * A hover card or popover that can never be clipped: it renders in a portal
 * on document.body with fixed positioning, placed under its anchor (or
 * above when there is no room below) and kept inside the viewport. Use it
 * for anything that floats over a list or card with overflow hidden.
 */
export function FloatingCard({
  anchor,
  open,
  align = 'start',
  offsetX = 0,
  gap = 6,
  interactive = false,
  onMouseEnter,
  onMouseLeave,
  children,
}: {
  anchor: RefObject<HTMLElement | null>
  open: boolean
  /** Line up the card's left (start) or right (end) edge with the anchor's. */
  align?: 'start' | 'end'
  /** Shift along the row, e.g. to sit under a column. */
  offsetX?: number
  gap?: number
  /** Let the pointer into the card (links, buttons). */
  interactive?: boolean
  onMouseEnter?: () => void
  onMouseLeave?: () => void
  children: ReactNode | ((side: FloatingSide) => ReactNode)
}) {
  const card = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState<{ top: number; left: number; side: FloatingSide } | null>(null)

  useLayoutEffect(() => {
    if (!open) {
      setPos(null)
      return
    }
    const place = () => {
      const a = anchor.current?.getBoundingClientRect()
      const c = card.current
      if (!a || !c) return
      const w = c.offsetWidth
      const h = c.offsetHeight
      const vw = window.innerWidth
      const vh = window.innerHeight
      const m = 8
      let side: FloatingSide = 'bottom'
      let top = a.bottom + gap
      if (top + h > vh - m && a.top - gap - h >= m) {
        side = 'top'
        top = a.top - gap - h
      }
      top = Math.max(m, Math.min(top, vh - h - m))
      let left = align === 'start' ? a.left + offsetX : a.right - w - offsetX
      left = Math.max(m, Math.min(left, vw - w - m))
      setPos((p) => (p && p.top === top && p.left === left && p.side === side ? p : { top, left, side }))
    }
    place()
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(place) : null
    if (card.current) ro?.observe(card.current)
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
    return () => {
      ro?.disconnect()
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
    }
  }, [open, anchor, align, offsetX, gap])

  if (!open || typeof document === 'undefined') return null
  const side = pos?.side ?? 'bottom'
  return createPortal(
    <div
      ref={card}
      onMouseEnter={onMouseEnter}
      onMouseLeave={onMouseLeave}
      style={{ position: 'fixed', top: pos?.top ?? -9999, left: pos?.left ?? -9999, visibility: pos ? 'visible' : 'hidden' }}
      className={interactive ? 'z-50' : 'pointer-events-none z-50'}
    >
      {typeof children === 'function' ? children(side) : children}
    </div>,
    document.body,
  )
}
