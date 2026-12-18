import { useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Breadcrumb, Button, Card, EmptyState, formatIDR, PageContent, PageSpinner, Table, TBody, TD, TH, THead, toCents, TopBar, TotalRow, TR } from '@notulen/ui'
import { ConfirmDialog, DocStatusBadge, InfoRow, useBankOptions } from '../../../../../components/SalesShared'
import { api, biz } from '../../../../../lib/api'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'
import { salesKeys, usePayment, type Payment } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/payments/$paymentId')({ component: PaymentPage })

const nz = (v: string | null | undefined) => (toCents(v ?? '0') ?? 0n) !== 0n

function PaymentPage() {
  const { businessId, paymentId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const q = usePayment(businessId, paymentId)
  const grants = useBusiness(businessId).data?.grants
  const banks = useBankOptions(businessId)
  const [confirm, setConfirm] = useState(false)
  const voidP = useSave({
    mutationFn: (_: void, ctx) => api.post<Payment>(biz(businessId, `/sales/payments/${paymentId}/void`), {}, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'sales.payment.voided',
    onSuccess: () => setConfirm(false),
  })
  if (q.isPending) return <PageSpinner />
  if (q.error || !q.data) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  const p = q.data
  return (
    <>
      <TopBar
        title={
          <div className="flex items-center gap-3">
            <Breadcrumb
              items={[
                <Link key="l" to="/b/$businessId/sales/payments" params={{ businessId }} className="hover:text-ink">
                  {t('sales.payments')}
                </Link>,
                <span key="n" className="font-mono">
                  {p.number}
                </span>,
              ]}
            />
            <DocStatusBadge status={p.state} />
          </div>
        }
        actions={p.state === 'posted' && can(grants, 'sales', 'edit') ? <Button size="sm" variant="secondary" label={t('sales.void')} onClick={() => setConfirm(true)} /> : null}
      />
      <PageContent>
        <div className="grid grid-cols-[minmax(0,1fr)_340px] gap-8 max-[1180px]:grid-cols-1">
          <Card title={t('sales.payment.invoicesPaid')}>
            <Table>
              <THead>
                <TR>
                  <TH>{t('sales.col.number')}</TH>
                  <TH>{t('sales.payment.withholding')}</TH>
                  <TH align="right">{t('sales.payment.withheld')}</TH>
                  <TH align="right">{t('sales.payment.applied')}</TH>
                </TR>
              </THead>
              <TBody>
                {(p.lines ?? []).map((l) => (
                  <TR key={l.id ?? l.invoice_id}>
                    <TD mono>
                      <Link to="/b/$businessId/sales/invoices/$invoiceId" params={{ businessId, invoiceId: l.invoice_id }} className="hover:underline">
                        {l.invoice_number}
                      </Link>
                    </TD>
                    <TD muted>
                      {(l.withholdings ?? []).map((w) => [w.kind.replace('_', ' '), w.slip_number && `${t('sales.payment.slip')} ${w.slip_number}`, w.slip_date && formatDate(w.slip_date, locale)].filter(Boolean).join(' · ')).join('; ') || '–'}
                    </TD>
                    <TD align="right" mono muted>
                      {nz(l.withholding) ? formatIDR(l.withholding ?? '0', { symbol: false }) : '–'}
                    </TD>
                    <TD align="right" mono>
                      {formatIDR(l.amount, { symbol: false })}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </Card>
          <div className="flex flex-col gap-4">
            <section className="flex flex-col gap-1 rounded-[12px] border border-border bg-surface p-5">
              <InfoRow label={t('sales.field.customer')}>{p.contact_name}</InfoRow>
              <InfoRow label={t('sales.field.date')}>{formatDate(p.date, locale)}</InfoRow>
              <InfoRow label={t('sales.field.bankAccount')}>{p.account_id ? (banks.byId.get(p.account_id)?.name ?? '') : ''}</InfoRow>
              <InfoRow label={t('sales.field.method')}>{t(`sales.method.${p.payment_method}`)}</InfoRow>
              {p.reference && <InfoRow label={t('sales.field.reference')}>{p.reference}</InfoRow>}
              {p.notes && <InfoRow label={t('sales.field.notes')}>{p.notes}</InfoRow>}
              {p.deposit_id && (
                <InfoRow label={t('sales.deposit')}>
                  <Link to="/b/$businessId/sales/deposits/$depositId" params={{ businessId, depositId: p.deposit_id }} className="hover:underline">
                    {t('sales.open')} →
                  </Link>
                </InfoRow>
              )}
            </section>
            <section className="flex flex-col gap-2.5 rounded-[12px] bg-canvas p-5">
              <TotalRow label={t('sales.payment.applied')} value={formatIDR(p.applied)} />
              {nz(p.withholding) && <TotalRow label={t('sales.payment.withheld')} value={formatIDR(`-${p.withholding}`)} />}
              {nz(p.bank_charges) && <TotalRow label={t('sales.payment.bankCharges')} value={formatIDR(`-${p.bank_charges}`)} />}
              {nz(p.overpayment) && <TotalRow label={t('sales.payment.overpayment')} value={formatIDR(p.overpayment)} />}
              <TotalRow label={t('sales.payment.intoBank')} value={formatIDR(p.amount ?? '0')} emphasis />
            </section>
          </div>
        </div>
      </PageContent>
      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        title={t('sales.payment.voidTitle', { number: p.number })}
        body={voidP.error ? errorMessage(voidP.error, t) : t('sales.payment.voidBody')}
        confirm={t('sales.void')}
        pending={voidP.isPending}
        onConfirm={() => voidP.mutate()}
      />
    </>
  )
}
