import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useT } from '@notulen/i18n'
import { cx, formatIDR, Spinner, toCents, TotalRow } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { errorMessage } from '../lib/errors'
import type { CalcRequest, CalcResult } from '../lib/tax'

export interface TotalsFigures {
  subtotal: string
  discount: string
  dpp: string
  other_dpp: string
  ppn: string
  ppnbm: string
  total: string
  withholding: string
  amount_due: string
}

const nz = (v: string | undefined) => (toCents(v ?? '0') ?? 0n) !== 0n

/**
 * The totals block of a sales document (Paper S2 right column): subtotal,
 * discount, DPP, DPP nilai lain for code 04, PPN, PPnBM, total. Figures are
 * the server's (tax.Calculate), never recomputed here.
 */
export function TotalsBlock({ totals, code, stale, paid, balance }: { totals: TotalsFigures | null; code: string; stale?: boolean; paid?: string; balance?: string }) {
  const t = useT()
  if (!totals) return <p className="text-[13px] text-ink-faint">{t('sales.totals.empty')}</p>
  const otherBase = code === '04' || (nz(totals.other_dpp) && totals.other_dpp !== totals.dpp)
  return (
    <div className={cx('flex flex-col gap-2.5 transition-opacity', stale && 'opacity-60')}>
      <TotalRow label={t('sales.totals.subtotal')} value={formatIDR(totals.subtotal)} />
      {nz(totals.discount) && <TotalRow label={t('sales.totals.discount')} value={formatIDR(`-${totals.discount}`)} />}
      <TotalRow label={t('sales.totals.dpp')} value={formatIDR(totals.dpp)} />
      {otherBase && <TotalRow label={t('sales.totals.otherDpp')} hint={t('sales.totals.otherDppHint')} value={formatIDR(totals.other_dpp)} />}
      <TotalRow label={t('sales.totals.ppn')} hint={otherBase ? t('sales.totals.ppnHintOther') : undefined} value={formatIDR(totals.ppn)} />
      {nz(totals.ppnbm) && <TotalRow label={t('sales.totals.ppnbm')} value={formatIDR(totals.ppnbm)} />}
      <TotalRow label={t('sales.totals.total')} value={formatIDR(totals.total)} emphasis className="mt-1" />
      {nz(totals.withholding) && (
        <>
          <TotalRow label={t('sales.totals.withholding')} value={formatIDR(`-${totals.withholding}`)} />
          <TotalRow label={t('sales.totals.amountDue')} value={formatIDR(totals.amount_due)} />
        </>
      )}
      {paid !== undefined && nz(paid) && <TotalRow label={t('sales.totals.paid')} value={formatIDR(`-${paid}`)} />}
      {balance !== undefined && paid !== undefined && nz(paid) && <TotalRow label={t('sales.totals.balance')} value={formatIDR(balance)} />}
    </div>
  )
}

/** Values change on every keystroke; the server is asked once they settle. */
export function useDebounced<T>(value: T, ms = 350): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const id = setTimeout(() => setV(value), ms)
    return () => clearTimeout(id)
  }, [value, ms])
  return v
}

/**
 * Live totals from POST /tax/calculate for the editor, debounced. Keeps the
 * last answer while a new one is on its way (stale = true).
 */
export function useLiveCalc(businessId: string, req: CalcRequest | null) {
  const key = req ? JSON.stringify(req) : ''
  const debounced = useDebounced(key)
  const q = useQuery({
    queryKey: ['biz', businessId, 'tax-calc', debounced],
    queryFn: ({ signal }) => api.post<CalcResult>(biz(businessId, '/tax/calculate'), JSON.parse(debounced) as CalcRequest, { signal }),
    enabled: debounced !== '',
    placeholderData: keepPreviousData,
    staleTime: 60_000,
    retry: false,
  })
  return { result: key === '' ? null : (q.data ?? null), stale: key !== debounced || q.isFetching, error: q.error }
}

export function figuresFromCalc(r: CalcResult): TotalsFigures {
  return { subtotal: r.subtotal, discount: r.discount, dpp: r.dpp, other_dpp: r.other_dpp, ppn: r.ppn, ppnbm: r.ppnbm, total: r.total, withholding: r.withholding, amount_due: r.amount_due }
}

export function figuresFromDoc(d: { subtotal: string; discount_total: string; dpp: string; other_dpp: string; ppn: string; ppnbm: string; total: string; withholding: string; amount_due: string }): TotalsFigures {
  return { subtotal: d.subtotal, discount: d.discount_total, dpp: d.dpp, other_dpp: d.other_dpp, ppn: d.ppn, ppnbm: d.ppnbm, total: d.total, withholding: d.withholding, amount_due: d.amount_due }
}

export function CalcStatus({ stale, error }: { stale: boolean; error: unknown }) {
  const t = useT()
  if (error) return <p className="text-[12px] text-negative">{errorMessage(error, t)}</p>
  if (stale) return <Spinner size={12} />
  return null
}
