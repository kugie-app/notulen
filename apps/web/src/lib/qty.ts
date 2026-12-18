// Quantities are numeric(20,4) on the server and travel as decimal strings.
// They are shown without trailing zeros, grouped Indonesian style.

import { groupThousands } from '@notulen/ui'

/** "1250.5000" → "1.250,5" (id) or "1,250.5" (en). Empty or invalid → "–". */
export function formatQty(v: string | number | null | undefined, locale: 'id' | 'en' = 'id'): string {
  if (v === null || v === undefined || v === '') return '–'
  const s = typeof v === 'number' ? String(v) : v.trim()
  const m = /^(-)?(\d+)(?:\.(\d+))?$/.exec(s)
  if (!m) return '–'
  const [, sign = '', int = '0', frac = ''] = m
  const f = frac.replace(/0+$/, '')
  const grouped = groupThousands(int)
  const body = locale === 'id' ? grouped : grouped.replace(/\./g, ',')
  return `${sign}${body}${f ? (locale === 'id' ? ',' : '.') + f : ''}`
}

/**
 * Parses a typed quantity ("1.250,5" or "1250.5") into an API decimal
 * string. A single "." followed by 1-4 digits and no "," is read as a
 * decimal point; "," is always the decimal mark. Returns null if invalid.
 */
export function parseQty(input: string): string | null {
  let s = input.trim().replace(/\s+/g, '')
  if (s === '') return null
  let neg = false
  if (s.startsWith('-')) {
    neg = true
    s = s.slice(1)
  }
  if (s.includes(',')) {
    s = s.replace(/\./g, '').replace(',', '.')
  } else if (/^\d+\.\d{1,4}$/.test(s) && !/^\d{1,3}\.\d{3}$/.test(s)) {
    // "12.5" is a decimal; "1.250" is a thousands group.
  } else {
    s = s.replace(/\./g, '')
  }
  if (!/^\d+(\.\d{1,4})?$/.test(s)) return null
  const [int = '0', frac = ''] = s.split('.')
  const norm = `${int.replace(/^0+(?=\d)/, '')}${frac ? '.' + frac : ''}`
  return neg && norm !== '0' ? `-${norm}` : norm
}

/** Compares two decimal strings numerically (enough precision for 4-place quantities). */
export function qtyNumber(v: string | null | undefined): number {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}
