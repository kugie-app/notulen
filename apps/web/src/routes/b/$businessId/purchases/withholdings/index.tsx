import type { QueryKey } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Combobox, DateInput, DateRangePicker, Dialog, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TextField, TopBar, TR } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { api, biz } from '../../../../../lib/api'
import { formatTaxNumber } from '../../../../../lib/contacts'
import { withMonthDefault } from '../../../../../lib/dates'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { purKeys, sumMoney, usePphWithheld, type PphWithheldRow } from '../../../../../lib/purchases'
import { useBusiness } from '../../../../../lib/queries'
import { formatRate, usePphObjectCodes } from '../../../../../lib/tax'

const ISO = /^\d{4}-\d{2}-\d{2}$/

export const Route = createFileRoute('/b/$businessId/purchases/withholdings/')({
  validateSearch: (s: Record<string, unknown>): { from?: string; to?: string; object?: string } => ({
    from: typeof s.from === 'string' && ISO.test(s.from) ? s.from : undefined,
    to: typeof s.to === 'string' && ISO.test(s.to) ? s.to : undefined,
    object: typeof s.object === 'string' && s.object ? s.object : undefined,
  }),
  component: WithholdingsPage,
})

function WithholdingsPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const s = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const { from, to } = withMonthDefault(s)
  const codes = usePphObjectCodes(businessId)
  // With tax access the list also shows PPh withheld on expenses (GET /pph/withholdings).
  const combined = can(grants, 'tax', 'view')
  const q = usePphWithheld(businessId, from, to, combined)
  const listKey = [...purKeys.withholdings(businessId, { from, to }), combined ? 'all' : 'purchases'] as const
  const rows = (q.data ?? []).filter((w) => !s.object || w.object_code === s.object)
  const [editing, setEditing] = useState<PphWithheldRow | null>(null)
  const canEditRow = (w: PphWithheldRow) => can(grants, w.source_type === 'expense' ? 'expenses' : 'purchases', 'edit')
  return (
    <>
      <TopBar title={t('nav.purchases.withholdings')} actions={<DateRangePicker value={{ from, to }} onChange={(r) => void navigate({ search: (p) => ({ ...p, ...r }), replace: true })} />} />
      <PageContent>
        <div className="flex flex-wrap items-center gap-3">
          <p className="flex-1 text-[13px] text-ink-dim">{combined ? t('purchases.wh.listIntroAll') : t('purchases.wh.listIntro')}</p>
          <Combobox
            className="w-[320px]"
            value={s.object ?? null}
            onChange={(v) => void navigate({ search: (p) => ({ ...p, object: v ?? undefined }), replace: true })}
            options={(codes.data ?? []).map((c) => ({ value: c.code, label: c.name, hint: c.code }))}
            placeholder={t('purchases.wh.allObjects')}
          />
        </div>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {q.isPending ? (
            <PageSpinner />
          ) : q.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('purchases.wh.empty')} description={t('purchases.wh.emptyBody')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH className="w-28">{t('purchases.col.date')}</TH>
                  <TH className="w-36">{t('purchases.wh.document')}</TH>
                  <TH>{t('purchases.wh.party')}</TH>
                  <TH className="w-32">{t('purchases.wh.object')}</TH>
                  <TH align="right" className="w-20">
                    {t('purchases.wh.rate')}
                  </TH>
                  <TH align="right" className="w-32">
                    {t('purchases.wh.base')}
                  </TH>
                  <TH align="right" className="w-32">
                    {t('purchases.wh.amount')}
                  </TH>
                  <TH className="w-44">{t('purchases.wh.slipNumber')}</TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((w) => (
                  <TR key={`${w.source_type}-${w.id}`}>
                    <TD muted className="text-[13px]">
                      {formatDate(w.date, locale)}
                    </TD>
                    <TD mono>
                      {w.source_type === 'expense' ? (
                        <Link to="/b/$businessId/expenses/$expenseId" params={{ businessId, expenseId: w.source_id }} className="hover:underline">
                          {w.document_number}
                        </Link>
                      ) : (
                        <Link to="/b/$businessId/purchases/bills/$billId" params={{ businessId, billId: w.source_id }} className="hover:underline">
                          {w.document_number}
                        </Link>
                      )}
                      <span className="block font-sans text-[11px] text-ink-faint">{t(w.source_type === 'expense' ? 'purchases.wh.src.expense' : 'purchases.wh.src.bill')}</span>
                    </TD>
                    <TD>
                      <span className="block max-w-[240px] truncate">{w.contact_name || '–'}</span>
                      {w.contact_tin && <span className="block font-mono text-[12px] text-ink-faint">{formatTaxNumber(w.contact_tin)}</span>}
                    </TD>
                    <TD className="text-[13px]">
                      <span className="font-mono">{w.object_code || '–'}</span>
                      {w.object_name && <span className="block max-w-[160px] truncate text-[12px] text-ink-faint">{w.object_name}</span>}
                    </TD>
                    <TD align="right" mono muted>
                      {w.rate ? formatRate(w.rate, locale) : '–'}
                    </TD>
                    <TD align="right" mono>
                      <Amount value={w.base} symbol={false} />
                    </TD>
                    <TD align="right" mono>
                      <Amount value={w.amount} symbol={false} />
                    </TD>
                    <TD>
                      {canEditRow(w) ? (
                        <button type="button" className="text-left text-[13px] hover:underline" onClick={() => setEditing(w)}>
                          {w.slip_number ? (
                            <>
                              <span className="font-mono">{w.slip_number}</span>
                              <span className="block text-[12px] text-ink-faint">{w.slip_date ? formatDate(w.slip_date, locale) : ''}</span>
                            </>
                          ) : (
                            <span className="text-ink-faint">{t('purchases.wh.addSlip')}</span>
                          )}
                        </button>
                      ) : (
                        <span className="font-mono text-[13px]">{w.slip_number || '–'}</span>
                      )}
                    </TD>
                  </TR>
                ))}
                <TR className="bg-canvas/50">
                  <TD colSpan={5} className="text-[13px] font-medium">
                    {t('purchases.wh.total')}
                  </TD>
                  <TD align="right" mono>
                    <Amount value={sumMoney(rows.map((r) => r.base))} symbol={false} />
                  </TD>
                  <TD align="right" mono className="font-medium">
                    <Amount value={sumMoney(rows.map((r) => r.amount))} symbol={false} />
                  </TD>
                  <TD />
                </TR>
              </TBody>
            </Table>
          )}
        </div>
      </PageContent>
      {editing && <SlipDialog key={editing.id} businessId={businessId} row={editing} listKey={listKey} onClose={() => setEditing(null)} />}
    </>
  )
}

/** Edit the withholding slip (bukti potong) number and date. */
function SlipDialog({ businessId, row, listKey, onClose }: { businessId: string; row: PphWithheldRow; listKey: QueryKey; onClose: () => void }) {
  const t = useT()
  const [number, setNumber] = useState(row.slip_number)
  const [date, setDate] = useState(row.slip_date?.slice(0, 10) ?? '')
  const save = useSave({
    mutationFn: () =>
      row.source_type === 'expense'
        ? api.put(biz(businessId, `/expense-withholdings/${row.id}/slip`), { slip_number: number, slip_date: date || null })
        : api.put(biz(businessId, `/purchase-withholdings/${row.id}`), { slip_number: number, slip_date: date || null }),
    optimistic: {
      queryKey: () => listKey,
      update: (old) => (Array.isArray(old) ? (old as PphWithheldRow[]).map((w) => (w.id === row.id ? { ...w, slip_number: number, slip_date: date || null } : w)) : old),
    },
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'expenses']],
    success: 'purchases.wh.saved',
    onSuccess: onClose,
  })
  const fe = save.fieldErrors
  return (
    <Dialog
      open
      onClose={onClose}
      size="sm"
      title={t('purchases.wh.slipTitle', { number: row.document_number })}
      description={`${row.object_code} · ${row.contact_name}`}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate()} />
        </>
      }
    >
      <TextField label={t('purchases.wh.slipNumber')} value={number} onChange={(e) => setNumber(e.target.value)} error={fe.slip_number} className="font-mono" />
      <DateInput label={t('purchases.wh.slipDate')} value={date} onChange={setDate} error={fe.slip_date} />
      {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
    </Dialog>
  )
}
