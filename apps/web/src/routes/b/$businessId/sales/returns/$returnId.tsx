import { useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Breadcrumb, Button, Card, EmptyState, formatIDR, PageContent, PageSpinner, Table, TBody, TD, TH, THead, toCents, TopBar, TotalRow, TR } from '@notulen/ui'
import { ConfirmDialog, DocStatusBadge, InfoRow, PdfButton, useBankOptions } from '../../../../../components/SalesShared'
import { api, biz } from '../../../../../lib/api'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { formatQty } from '../../../../../lib/qty'
import { useBusiness } from '../../../../../lib/queries'
import { salesKeys, useReturn, type SalesReturn } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/returns/$returnId')({ component: ReturnPage })

const nz = (v: string) => (toCents(v) ?? 0n) !== 0n

function ReturnPage() {
  const { businessId, returnId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const q = useReturn(businessId, returnId)
  const grants = useBusiness(businessId).data?.grants
  const banks = useBankOptions(businessId)
  const [confirm, setConfirm] = useState(false)
  const voidR = useSave({
    mutationFn: (_: void, ctx) => api.post<SalesReturn>(biz(businessId, `/sales/returns/${returnId}/void`), {}, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'inventory']],
    success: 'sales.return.voided',
    onSuccess: () => setConfirm(false),
  })
  if (q.isPending) return <PageSpinner />
  if (q.error || !q.data) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  const r = q.data
  return (
    <>
      <TopBar
        title={
          <div className="flex items-center gap-3">
            <Breadcrumb
              items={[
                <Link key="l" to="/b/$businessId/sales/returns" params={{ businessId }} className="hover:text-ink">
                  {t('sales.returns')}
                </Link>,
                <span key="n" className="font-mono">
                  {r.number}
                </span>,
              ]}
            />
            <DocStatusBadge status={r.state} />
          </div>
        }
        actions={
          <>
            <PdfButton businessId={businessId} path={`/sales/returns/${r.id}/pdf`} name={r.number} />
            {r.state === 'posted' && can(grants, 'sales', 'edit') && <Button size="sm" variant="secondary" label={t('sales.void')} onClick={() => setConfirm(true)} />}
          </>
        }
      />
      <PageContent>
        <div className="grid grid-cols-[minmax(0,1fr)_340px] gap-8 max-[1180px]:grid-cols-1">
          <Card title={t('sales.return.items')}>
            <Table>
              <THead>
                <TR>
                  <TH>{t('sales.line.item')}</TH>
                  <TH align="right">{t('sales.line.qty')}</TH>
                  <TH align="right">{t('sales.totals.dpp')}</TH>
                  <TH align="right">{t('sales.totals.ppn')}</TH>
                  <TH align="right">{t('sales.totals.total')}</TH>
                </TR>
              </THead>
              <TBody>
                {(r.lines ?? []).map((l) => (
                  <TR key={l.id}>
                    <TD>{l.description}</TD>
                    <TD align="right" mono>
                      {formatQty(l.qty, locale)}
                    </TD>
                    <TD align="right" mono muted>
                      {formatIDR(l.dpp, { symbol: false })}
                    </TD>
                    <TD align="right" mono muted>
                      {formatIDR(l.ppn, { symbol: false })}
                    </TD>
                    <TD align="right" mono>
                      {formatIDR(l.total, { symbol: false })}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </Card>
          <div className="flex flex-col gap-4">
            <section className="flex flex-col gap-1 rounded-[12px] border border-border bg-surface p-5">
              <InfoRow label={t('sales.field.customer')}>{r.contact_name}</InfoRow>
              <InfoRow label={t('sales.invoice')}>
                <Link to="/b/$businessId/sales/invoices/$invoiceId" params={{ businessId, invoiceId: r.invoice_id }} className="font-mono hover:underline">
                  {r.invoice_number}
                </Link>
              </InfoRow>
              <InfoRow label={t('sales.field.date')}>{formatDate(r.date, locale)}</InfoRow>
              {r.reason && <InfoRow label={t('sales.return.reason')}>{r.reason}</InfoRow>}
              {r.refund_account_id && <InfoRow label={t('sales.return.refundAccount')}>{banks.byId.get(r.refund_account_id)?.name ?? ''}</InfoRow>}
            </section>
            <section className="flex flex-col gap-2.5 rounded-[12px] bg-canvas p-5">
              <TotalRow label={t('sales.totals.dpp')} value={formatIDR(r.dpp)} />
              <TotalRow label={t('sales.totals.ppn')} value={formatIDR(r.ppn)} />
              {nz(r.ppnbm) && <TotalRow label={t('sales.totals.ppnbm')} value={formatIDR(r.ppnbm)} />}
              <TotalRow label={t('sales.totals.total')} value={formatIDR(r.total)} emphasis />
              {nz(r.ar_amount) && <TotalRow label={t('sales.return.arAmount')} value={formatIDR(r.ar_amount)} />}
              {nz(r.refund_amount) && <TotalRow label={t('sales.return.refundAmount')} value={formatIDR(r.refund_amount)} />}
              {nz(r.credit_amount) && <TotalRow label={t('sales.return.creditAmount')} value={formatIDR(r.credit_amount)} />}
            </section>
          </div>
        </div>
      </PageContent>
      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        title={t('sales.return.voidTitle', { number: r.number })}
        body={voidR.error ? errorMessage(voidR.error, t) : undefined}
        confirm={t('sales.void')}
        pending={voidR.isPending}
        onConfirm={() => voidR.mutate()}
      />
    </>
  )
}
