import { useQuery } from '@tanstack/react-query'
import { useLocale } from '@notulen/i18n'
import { isoDate } from '@notulen/ui'
import { api, biz } from './api'
import type { Module } from './types'

// "Perlu tindakan" (PRO-2002): GET /actions merges every module's action source.

export type ActionTone = 'negative' | 'warning' | 'neutral'

/** One item of GET /actions (app.Action plus its snooze state). */
export interface ActionView {
  key: string
  source: string
  /** i18n group, e.g. bank_unmatched */
  kind: string
  /** In the language asked for (lang), from the server */
  title: string
  detail: string
  tone: ActionTone | string
  label: string
  priority: number
  count?: number
  amount?: string
  due_date?: string
  entity?: string
  entity_id?: string
  /** Web route hint relative to the business, e.g. "/bank/<id>/reconcile" */
  path?: string
  module?: Module | ''
  snoozed_until?: string
  dismissed?: boolean
  /** Done list only (GET /actions?status=done): resolved in the last 7 days. */
  done?: boolean
  resolved_at?: string
}

export const actionKeys = {
  all: (id: string) => ['biz', id, 'actions'] as const,
  list: (id: string, all: boolean, lang: string) => ['biz', id, 'actions', all ? 'all' : 'open', lang] as const,
  done: (id: string, lang: string) => ['biz', id, 'actions', 'done', lang] as const,
}

/** Open actions (all=false) or every action including snoozed and dismissed ones, in the UI language. */
export const useActions = (businessId: string, all = false, enabled = true) => {
  const { locale } = useLocale()
  return useQuery({
    queryKey: actionKeys.list(businessId, all, locale),
    queryFn: ({ signal }) => api.get<ActionView[]>(biz(businessId, '/actions'), { all: all ? 'true' : undefined, lang: locale }, signal),
    enabled,
    staleTime: 60_000,
    refetchInterval: 5 * 60_000,
  })
}

/** Actions resolved in the last 7 days (the "Selesai" list). */
export const useDoneActions = (businessId: string, enabled = true) => {
  const { locale } = useLocale()
  return useQuery({
    queryKey: actionKeys.done(businessId, locale),
    queryFn: ({ signal }) => api.get<ActionView[]>(biz(businessId, '/actions'), { status: 'done', lang: locale }, signal),
    enabled,
    staleTime: 60_000,
  })
}

export type ActionState = 'open' | 'snoozed' | 'dismissed' | 'done'

export function actionState(a: Pick<ActionView, 'snoozed_until' | 'dismissed' | 'done'>): ActionState {
  if (a.done) return 'done'
  if (a.dismissed) return 'dismissed'
  if (a.snoozed_until) return 'snoozed'
  return 'open'
}

/** Priority bands of the page: overdue money (<20), this week (20–39), later (40+). */
export type ActionBand = 'late' | 'soon' | 'later'

export function actionBand(a: Pick<ActionView, 'priority' | 'tone'> & { due_date?: string | null }, today?: string): ActionBand {
  if (a.priority < 20 || a.tone === 'negative') return 'late'
  // Past its due date counts as late whatever the priority (e.g. an unclosed month).
  if (today && a.due_date && a.due_date.slice(0, 10) < today) return 'late'
  if (a.priority < 40) return 'soon'
  return 'later'
}

/** Groups actions by band, keeping the server's order (priority first) inside each band. */
export function groupActions<T extends Pick<ActionView, 'priority' | 'tone'> & { due_date?: string | null }>(list: T[], today?: string): Array<{ band: ActionBand; items: T[] }> {
  const bands: ActionBand[] = ['late', 'soon', 'later']
  const sorted = [...list].sort((a, b) => a.priority - b.priority)
  return bands.map((band) => ({ band, items: sorted.filter((a) => actionBand(a, today) === band) })).filter((g) => g.items.length > 0)
}

/**
 * Turns a server path hint into an app URL under /b/:id. Hints for screens
 * that live elsewhere in the web app are mapped; unknown ones fall back to
 * the hint itself.
 */
export function actionHref(businessId: string, path: string | undefined): string | null {
  if (!path) return null
  const base = `/b/${businessId}`
  const [p = '', query = ''] = path.split('?')
  const qs = query ? `?${query}` : ''
  if (p === '/assets/depreciation') return `${base}/assets?run=1`
  if (p === '/settings/lock-date') return `${base}/accounting/periods`
  // "/bank/<id>/reconcile" → the account's page, statement inbox.
  const m = /^\/bank\/([0-9a-f-]{36})\/reconcile$/.exec(p)
  if (m) return `${base}/bank/${m[1]}`
  return `${base}${p}${qs}`
}

/** Snooze presets: tomorrow, next working day, in a week, after month-end close (the 4th of next month). */
export function snoozeDates(today = new Date()): Array<{ key: 'tomorrow' | 'nextWorkday' | 'week' | 'afterClose'; date: string }> {
  const d = (n: number) => new Date(today.getFullYear(), today.getMonth(), today.getDate() + n)
  let next = d(1)
  let k = 1
  while (next.getDay() === 0 || next.getDay() === 6) next = d(++k)
  return [
    { key: 'tomorrow', date: isoDate(d(1)) },
    { key: 'nextWorkday', date: isoDate(next) },
    { key: 'week', date: isoDate(d(7)) },
    { key: 'afterClose', date: isoDate(new Date(today.getFullYear(), today.getMonth() + 1, 4)) },
  ]
}

/** Whole days from today to a due date (negative = late). Dates compare as calendar days. */
export function daysUntil(due: string, today: string): number {
  const d = (s: string) => {
    const [y = 1970, m = 1, dd = 1] = s.slice(0, 10).split('-').map(Number)
    return Date.UTC(y, m - 1, dd)
  }
  return Math.round((d(due) - d(today)) / 86_400_000)
}

/** The age chip: how late, or how long is left. */
export function ageOf(due: string | undefined, today: string): { key: 'late' | 'today' | 'left'; n: number } | null {
  if (!due) return null
  const n = daysUntil(due, today)
  if (n < 0) return { key: 'late', n: -n }
  if (n === 0) return { key: 'today', n: 0 }
  return { key: 'left', n }
}

/** Action kinds the web app has its own words and icons for. */
export const KNOWN_KINDS = [
  'receivables_overdue',
  'payables_overdue',
  'expenses_overdue',
  'bank_unmatched',
  'giro_due',
  'depreciation_due',
  'mappings_missing',
  'close_month',
  'payment_claims',
  'vat_period_due',
  'withholding_slips_missing',
  'approvals_overdue',
] as const
export type KnownKind = (typeof KNOWN_KINDS)[number]

export function knownKind(kind: string): KnownKind | null {
  return (KNOWN_KINDS as readonly string[]).includes(kind) ? (kind as KnownKind) : null
}

/** NavIcon for an action's area. */
export function actionIcon(kind: string): 'faktur' | 'tagihan' | 'rekonsiliasi' | 'kas' | 'aset' | 'pengaturan' | 'jurnal' | 'pajak' | 'persetujuan' | 'tindakan' {
  switch (kind) {
    case 'receivables_overdue':
      return 'faktur'
    case 'payables_overdue':
    case 'expenses_overdue':
      return 'tagihan'
    case 'bank_unmatched':
      return 'rekonsiliasi'
    case 'giro_due':
      return 'kas'
    case 'depreciation_due':
      return 'aset'
    case 'mappings_missing':
      return 'pengaturan'
    case 'close_month':
      return 'jurnal'
    case 'payment_claims':
      return 'faktur'
    case 'vat_period_due':
    case 'withholding_slips_missing':
      return 'pajak'
    case 'approvals_overdue':
      return 'persetujuan'
    default:
      return 'tindakan'
  }
}
