import type { DraftLine } from '../components/purchases/LinesEditor'
import { addDays, daysBetween, type EditorLine } from './sales'

/** The second date (due, expiry, expected) of a copy that starts on `start`: as many days later as on the original. */
export function sameGap(date: string, second: string, start: string): string {
  return second ? addDays(start, Math.max(0, daysBetween(date, second))) : ''
}

/** A sales line for a new document: same goods and price, no tie to the original's quote, order or delivery. */
export function copySalesLine(l: EditorLine): EditorLine {
  return { ...l, key: crypto.randomUUID(), id: undefined, quote_line_id: null, order_line_id: null, delivery_line_id: null }
}

/** A purchase line for a new document, with no tie to the original's order or goods receipt. */
export function copyPurchaseLine(l: DraftLine): DraftLine {
  return { ...l, key: crypto.randomUUID(), id: undefined, order_line_id: null, receipt_line_id: null }
}
