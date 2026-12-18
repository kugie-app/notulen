import { useQuery } from '@tanstack/react-query'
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
  /** Indonesian, from the server */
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
}

export const actionKeys = {
  all: (id: string) => ['biz', id, 'actions'] as const,
  list: (id: string, all: boolean) => ['biz', id, 'actions', all ? 'all' : 'open'] as const,
}

/** Open actions (all=false) or every action including snoozed and dismissed ones. */
export const useActions = (businessId: string, all = false, enabled = true) =>
  useQuery({
    queryKey: actionKeys.list(businessId, all),
    queryFn: ({ signal }) => api.get<ActionView[]>(biz(businessId, '/actions'), { all: all ? 'true' : undefined }, signal),
    enabled,
    staleTime: 60_000,
    refetchInterval: 5 * 60_000,
  })

export type ActionState = 'open' | 'snoozed' | 'dismissed'

export function actionState(a: Pick<ActionView, 'snoozed_until' | 'dismissed'>): ActionState {
  if (a.dismissed) return 'dismissed'
  if (a.snoozed_until) return 'snoozed'
  return 'open'
}

/** Priority bands of the page: overdue money (<20), this week (20–39), later (40+). */
export type ActionBand = 'late' | 'soon' | 'later'

export function actionBand(a: Pick<ActionView, 'priority' | 'tone'>): ActionBand {
  if (a.priority < 20 || a.tone === 'negative') return 'late'
  if (a.priority < 40) return 'soon'
  return 'later'
}

/** Groups actions by band, keeping the server's order (priority first) inside each band. */
export function groupActions<T extends Pick<ActionView, 'priority' | 'tone'>>(list: T[]): Array<{ band: ActionBand; items: T[] }> {
  const bands: ActionBand[] = ['late', 'soon', 'later']
  const sorted = [...list].sort((a, b) => a.priority - b.priority)
  return bands.map((band) => ({ band, items: sorted.filter((a) => actionBand(a) === band) })).filter((g) => g.items.length > 0)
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
