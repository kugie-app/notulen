import { useEffect, useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Button, Dialog, EmptyState, formatIDR, Select, Spinner, sumAmounts, Table, TBody, TD, TH, THead, TR } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { assetKeys, thisMonth, useDepreciationDue, type RunResult } from '../lib/assets'
import { useSave } from '../lib/mutation'

/** The current month and the eleven before it, newest first, as YYYY-MM. */
function recentMonths(n = 12): string[] {
  const d = new Date()
  const out: string[] = []
  for (let i = 0; i < n; i++) out.push(thisMonth(new Date(d.getFullYear(), d.getMonth() - i, 1)))
  return out
}

/** "Jalankan penyusutan": shows what is due through a month, then posts it. */
export function AssetRunDialog({ businessId, open, onClose }: { businessId: string; open: boolean; onClose: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const months = useMemo(() => recentMonths(), [])
  const [through, setThrough] = useState(months[0]!)
  useEffect(() => {
    if (open) setThrough(months[0]!)
  }, [open, months])

  const due = useDepreciationDue(businessId, through, open)
  const rows = due.data?.assets ?? []
  const total = sumAmounts(rows.map((r) => r.amount))
  // The run posts every due asset in one go, so one locked month refuses the whole run.
  const locked = rows.filter((r) => r.locked).length

  const run = useSave({
    mutationFn: (v: { through: string }, ctx) => api.post<RunResult>(biz(businessId, '/assets/depreciation/run'), v, ctx),
    invalidate: () => [assetKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: (r) => t('assets.run.done', { amount: formatIDR(r.total) }),
    onSuccess: onClose,
  })

  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={t('assets.run.title')}
      description={t('assets.run.body')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('assets.run.submit', { count: rows.length })} disabled={rows.length === 0 || locked > 0} loading={run.isPending} onClick={() => run.mutate({ through })} />
        </>
      }
    >
      <Select
        className="w-56"
        label={t('assets.run.through')}
        value={through}
        onChange={setThrough}
        options={months.map((m) => ({ value: m, label: formatDate(`${m}-01`, locale, 'monthYear') }))}
      />
      {locked > 0 && (
        <div role="alert" className="rounded-[8px] bg-warning-tint px-4 py-3 text-[13px] leading-[19px] text-warning">
          {t('assets.run.locked', { count: locked })}
        </div>
      )}
      <div className="max-h-[360px] overflow-auto rounded-[10px] border border-border">
        {due.isPending ? (
          <div className="flex justify-center py-10">
            <Spinner />
          </div>
        ) : due.error ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : rows.length === 0 ? (
          <EmptyState title={t('assets.run.none')} />
        ) : (
          <Table>
            <THead>
              <tr>
                <TH className="w-28">{t('assets.col.number')}</TH>
                <TH>{t('assets.col.name')}</TH>
                <TH className="w-32">{t('assets.run.from')}</TH>
                <TH align="right" className="w-20">
                  {t('assets.run.months')}
                </TH>
                <TH align="right" className="w-40">
                  {t('assets.run.amount')}
                </TH>
              </tr>
            </THead>
            <TBody>
              {rows.map((r) => (
                <TR key={r.asset_id}>
                  <TD mono muted>
                    {r.number}
                  </TD>
                  <TD className="text-[13px]">
                    <span className="flex items-center gap-2">
                      {r.name}
                      {r.locked && <Badge tone="warning">{t('assets.run.lockedBadge')}</Badge>}
                    </span>
                  </TD>
                  <TD muted className="text-[13px]">
                    {formatDate(`${r.from}-01`, locale, 'monthYear')}
                  </TD>
                  <TD align="right" mono>
                    {r.months}
                  </TD>
                  <TD align="right" mono>
                    <Amount value={r.amount} symbol={false} />
                  </TD>
                </TR>
              ))}
              <TR className="bg-canvas/50">
                <TD colSpan={4} className="text-[13px] font-medium">
                  {t('assets.total')}
                </TD>
                <TD align="right" mono className="font-medium">
                  <Amount value={total} symbol={false} />
                </TD>
              </TR>
            </TBody>
          </Table>
        )}
      </div>
    </Dialog>
  )
}
