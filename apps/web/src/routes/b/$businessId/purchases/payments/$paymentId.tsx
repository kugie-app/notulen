import { createFileRoute, Link } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Card, DateInput, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR, toCents } from '@notulen/ui'
import { ConfirmAction, CrumbLink, Facts, PdfButton, PurchasesCrumb, StatusBadge } from '../../../../../components/purchases/common'
import { today } from '../../../../../lib/dates'
import { can } from '../../../../../lib/grants'
import { useAccountOptions } from '../../../../../lib/ledger'
import { isGiro, usePurchaseDoc, type Payment } from '../../../../../lib/purchases'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/payments/$paymentId')({ component: PaymentPage })

function PaymentPage() {
  const { businessId, paymentId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const accounts = useAccountOptions(businessId)
  const q = usePurchaseDoc<Payment>(businessId, 'purchase-payments', paymentId)
  const [clearDate, setClearDate] = useState(today())
  const p = q.data
  const crumb = (
    <PurchasesCrumb
      items={[
        <CrumbLink key="p" to="/b/$businessId/purchases/payments" businessId={businessId} label={t('nav.purchases.payments')} />,
        <span key="n" className="flex items-center gap-2">
          {p?.number ?? '…'}
          {p && <StatusBadge status={p.status} />}
        </span>,
      ]}
    />
  )
  if (!p) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent>{q.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  const live = p.status !== 'void'
  const acc = accounts.byId.get(p.account_id)
  const giro = isGiro(p.method)
  return (
    <>
      <TopBar
        title={crumb}
        actions={
          <>
            {live && can(grants, 'purchases', 'delete') && (
              <ConfirmAction
                businessId={businessId}
                variant="ghost"
                confirmVariant="danger"
                label={t('purchases.void')}
                title={t('purchases.payment.void.title', { number: p.number })}
                body={t('purchases.payment.void.body')}
                path={`/purchase-payments/${p.id}/void`}
                success="purchases.voided"
              />
            )}
            <PdfButton businessId={businessId} path={`/purchase-payments/${p.id}/pdf`} fileName={p.number} label={t('purchases.payment.voucher')} />
          </>
        }
      />
      <PageContent>
        <Facts
          items={[
            [t('purchases.f.supplier'), p.supplier_name],
            [t('purchases.f.date'), formatDate(p.date, locale)],
            [t('purchases.pay.from'), acc ? `${acc.code} ${acc.name}` : '–'],
            [t('purchases.pay.method'), t(`purchases.method.${p.method}`)],
            [t('purchases.f.reference'), p.reference || '–'],
            [t('purchases.pay.amount'), <Amount key="a" value={p.amount} />],
          ]}
        />
        {giro && (
          <Card title={t('purchases.giro.title')} padded>
            <div className="flex flex-wrap items-end gap-6">
              <Facts
                items={[
                  [t('purchases.pay.giroNumber'), <span key="g" className="font-mono">{p.giro_number || '–'}</span>],
                  [t('purchases.pay.giroDue'), p.giro_due_date ? formatDate(p.giro_due_date, locale) : '–'],
                  [t('purchases.giro.cleared'), p.giro_cleared_date ? formatDate(p.giro_cleared_date, locale) : t('purchases.giro.notCleared')],
                ]}
              />
              <div className="flex-1" />
              {live && can(grants, 'purchases', 'edit') &&
                (p.giro_cleared_date ? (
                  <ConfirmAction businessId={businessId} label={t('purchases.giro.unclear')} title={t('purchases.giro.unclear.title')} body={t('purchases.giro.unclear.body')} path={`/purchase-payments/${p.id}/unclear-giro`} success="purchases.giro.uncleared" />
                ) : (
                  <ConfirmAction
                    businessId={businessId}
                    variant="primary"
                    label={t('purchases.giro.clear')}
                    title={t('purchases.giro.clear.title')}
                    body={t('purchases.giro.clear.body')}
                    path={`/purchase-payments/${p.id}/clear-giro`}
                    payload={() => ({ date: clearDate })}
                    success="purchases.giro.clearedToast"
                  >
                    <DateInput label={t('purchases.giro.clearDate')} value={clearDate} min={p.date.slice(0, 10)} onChange={setClearDate} />
                  </ConfirmAction>
                ))}
            </div>
          </Card>
        )}
        <div className="flex gap-6 max-[1180px]:flex-col">
          <Card title={t('purchases.alloc.title')} className="min-w-0 flex-1">
            {(p.allocations ?? []).length === 0 ? (
              <EmptyState title={t('purchases.alloc.empty')} />
            ) : (
              <Table>
                <THead>
                  <tr>
                    <TH>{t('purchases.col.number')}</TH>
                    <TH align="right" className="w-40">
                      {t('purchases.alloc.pay')}
                    </TH>
                    <TH align="right" className="w-36">
                      {t('purchases.alloc.discount')}
                    </TH>
                    {toCents(p.withheld) ? (
                      <TH align="right" className="w-44">
                        {t('purchases.alloc.pph')}
                      </TH>
                    ) : null}
                  </tr>
                </THead>
                <TBody>
                  {(p.allocations ?? []).map((a) => (
                    <TR key={a.bill_id}>
                      <TD mono>
                        <Link to="/b/$businessId/purchases/bills/$billId" params={{ businessId, billId: a.bill_id }} className="hover:underline">
                          {a.bill_number ?? a.bill_id}
                        </Link>
                      </TD>
                      <TD align="right" mono>
                        <Amount value={a.amount} symbol={false} />
                      </TD>
                      <TD align="right" mono>
                        {toCents(a.discount) ? <Amount value={a.discount} symbol={false} /> : '–'}
                      </TD>
                      {toCents(p.withheld) ? (
                        <TD align="right" mono>
                          {toCents(a.withheld ?? '0') ? <Amount value={a.withheld ?? '0'} symbol={false} /> : '–'}
                          {(a.withholdings ?? []).map((w) => (
                            <span key={w.id ?? w.tax_id} className="block text-[12px] text-ink-faint" title={w.object_name}>
                              {w.object_code}
                            </span>
                          ))}
                        </TD>
                      ) : null}
                    </TR>
                  ))}
                </TBody>
              </Table>
            )}
          </Card>
          <div className="flex w-[340px] shrink-0 flex-col gap-[10px] rounded-lg bg-canvas p-5 max-[1180px]:w-full">
            <Row label={t('purchases.alloc.allocated')} value={p.allocated} />
            {toCents(p.discount) ? <Row label={t('purchases.alloc.discountTotal')} value={p.discount} /> : null}
            {toCents(p.withheld) ? <Row label={t('purchases.alloc.pphTotal')} value={p.withheld} /> : null}
            {toCents(p.bank_charges) ? <Row label={t('purchases.pay.charges')} value={p.bank_charges} /> : null}
            {toCents(p.overpayment) ? (
              <div className="flex items-baseline justify-between gap-4 text-[13px]">
                <span className="text-ink-dim">
                  {t('purchases.pay.overpayment')}
                  {p.deposit_id && (
                    <>
                      {' · '}
                      <Link to="/b/$businessId/purchases/deposits/$depositId" params={{ businessId, depositId: p.deposit_id }} className="text-ink underline">
                        {t('purchases.pay.seeDeposit')}
                      </Link>
                    </>
                  )}
                </span>
                <Amount value={p.overpayment} symbol={false} className="text-[13px]" />
              </div>
            ) : null}
            <div className="flex items-baseline justify-between gap-4 border-t border-border pt-3">
              <span className="text-[14px] font-semibold text-ink">{t('purchases.pay.amount')}</span>
              <Amount value={p.amount} className="text-[18px] font-semibold" />
            </div>
          </div>
        </div>
        {p.memo && <p className="text-[13px] whitespace-pre-wrap text-ink-dim">{p.memo}</p>}
      </PageContent>
    </>
  )
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-baseline justify-between gap-4 text-[13px]">
      <span className="text-ink-dim">{label}</span>
      <Amount value={value} symbol={false} className="text-[13px]" />
    </div>
  )
}
