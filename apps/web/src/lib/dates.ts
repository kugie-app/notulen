import { isoDate } from '@notulen/ui'

export { isoDate }

const jakarta = new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Jakarta', year: 'numeric', month: '2-digit', day: '2-digit' })

/** Today in Jakarta, as the API counts days, whatever the time zone of the device. */
export function today(now = new Date()): string {
  const p = Object.fromEntries(jakarta.formatToParts(now).map((x) => [x.type, x.value]))
  return `${p.year}-${p.month}-${p.day}`
}

/** First and last day of the month containing d. */
export function monthRange(d = new Date()): { from: string; to: string } {
  return { from: isoDate(new Date(d.getFullYear(), d.getMonth(), 1)), to: isoDate(new Date(d.getFullYear(), d.getMonth() + 1, 0)) }
}

/** "2026-12-18T00:00:00Z" → "2026-12-18". Plain dates pass through. */
export function dateOnly(v: string | null | undefined): string {
  if (!v) return ''
  return v.slice(0, 10)
}

const ISO = /^\d{4}-\d{2}-\d{2}$/

/** validateSearch for screens with an optional ?from=&to= range. */
export function rangeSearch(s: Record<string, unknown>): { from?: string; to?: string } {
  return {
    from: typeof s.from === 'string' && ISO.test(s.from) ? s.from : undefined,
    to: typeof s.to === 'string' && ISO.test(s.to) ? s.to : undefined,
  }
}

/** The range from search params, defaulting to this month. */
export function withMonthDefault(s: { from?: string; to?: string }): { from: string; to: string } {
  const m = monthRange()
  return { from: s.from ?? m.from, to: s.to ?? m.to }
}
