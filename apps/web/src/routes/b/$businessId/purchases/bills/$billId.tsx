import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, EmptyState, LineItemRow, PageContent, PageSpinner, TopBar, TotalRow, toCents } from '@notulen/ui'
import { BillSettlements, RecordPaymentPanel } from '../../../../../components/purchases/BillDetail'
import { ConfirmAction, CrumbLink, PurchasesCrumb, StatusBadge } from '../../../../../components/purchases/common'
import { AttachmentsCard } from '../../../../../components/SalesShared'
import { useContactOptions } from '../../../../../lib/contacts'
import { today } from '../../../../../lib/dates'
import { can } from '../../../../../lib/grants'
import { isOverdue, isUnpaid, usePurchaseDoc, type Bill } from '../../../../../lib/purchases'
import { formatQty } from '../../../../../lib/qty'
import { useBusiness } from '../../../../../lib/queries'
import { formatRate } from '../../../../../lib/tax'

export const Route = createFileRoute('/b/$businessId/purchases/bills/$billId')({ component: BillPage })

function initials(name: string): string {
  return name.replace(/^(PT|CV|UD)\.?\s+/i, '').slice(0, 2).toUpperCase()
}

function BillPage() {
  const { businessId, billId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const q = usePurchaseDoc<Bill>(businessId, 'purchase-bills', billId)
  const suppliers = useContactOptions(businessId, 'supplier')
  const b = q.data
  const crumb = (
    <PurchasesCrumb
      items={[
        <CrumbLink key="b" to="/b/$businessId/purchases/bills" businessId={businessId} label={t('nav.purchases.bills')} />,
        <span key="n" className="flex items-center gap-2">
          {b?.number ?? '…'}
          {b && <StatusBadge status={b.status} overdue={isOverdue(b, today())} />}
        </span>,
      ]}
    />
  )
  if (!b) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent>{q.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  const supplier = suppliers.byId.get(b.supplier_id)
  const open = isUnpaid(b.status)
  const live = b.status !== 'void'
  const canPay = open && can(grants, 'purchases', 'create')
  const nz = (v: string | null | undefined) => Boolean(v && toCents(v))
  const ppnTax = (b.taxes ?? []).find((x) => x.kind === 'PPN')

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
                title={t('purchases.bill.void.title', { number: b.number })}
                body={t('purchases.bill.void.body')}
                path={`/purchase-bills/${b.id}/void`}
                success="purchases.voided"
              />
            )}
            {can(grants, 'purchases', 'create') && (
              <Button variant="ghost" size="sm" label={t('form.duplicate')} onClick={() => void navigate({ to: '/b/$businessId/purchases/bills/new', params: { businessId }, search: { copy: b.id } })} />
            )}
            {live && can(grants, 'purchases', 'create') && (
              <Button variant="secondary" size="sm" label={t('purchases.bill.return')} onClick={() => void navigate({ to: '/b/$businessId/purchases/returns/new', params: { businessId }, search: { bill_id: b.id } })} />
            )}
            {live && can(grants, 'purchases', 'edit') && (
              <Button variant="secondary" size="sm" label={t('common.edit')} onClick={() => void navigate({ to: '/b/$businessId/purchases/bills/$billId/edit', params: { businessId, billId: b.id } })} />
            )}
            {canPay && (
              <Button
                size="sm"
                label={t('purchases.pay.title')}
                onClick={() => void navigate({ to: '/b/$businessId/purchases/payments/new', params: { businessId }, search: { supplier_id: b.supplier_id, bill_id: b.id } })}
              />
            )}
          </>
        }
      />
      <PageContent>
        <div className="flex gap-8 max-[1180px]:flex-col">
          <div className="flex min-w-0 grow flex-col gap-[20px]">
            <div className="flex items-center gap-3">
              <div className="flex size-9 shrink-0 items-center justify-center rounded-md border border-border bg-canvas text-[12px] font-semibold text-ink-dim">{initials(b.supplier_name)}</div>
              <div className="flex min-w-0 flex-col gap-0.5">
                <p className="truncate text-[15px] font-medium text-ink">{b.supplier_name}</p>
                <p className="text-[12px] text-ink-faint">
                  {t('purchases.bill.sub', { date: formatDate(b.date, locale), due: b.due_date ? formatDate(b.due_date, locale) : '–' })}
                  {b.supplier_invoice_number && ` · ${t('purchases.bill.invoiceNo', { number: b.supplier_invoice_number })}`}
                </p>
              </div>
              {supplier?.is_foreign && <span className="rounded-[4px] bg-warning-tint px-2 py-[3px] text-[12px] font-medium text-warning">{t('purchases.bill.foreignTag')}</span>}
            </div>
            {supplier?.is_foreign && (
              <div className="flex flex-col gap-1 rounded-[10px] border border-border bg-canvas p-4">
                <p className="text-[13px] font-medium text-ink">{t('purchases.bill.foreign.title')}</p>
                <p className="text-[13px] text-ink-dim">{t('purchases.bill.foreign.body')}</p>
              </div>
            )}
            <div className="flex flex-col rounded-[10px] border border-border">
              {b.lines.map((l, i) => (
                <LineItemRow
                  key={l.id ?? i}
                  item={l.line_type === 'asset' ? l.asset_name || l.description : l.description}
                  description={[t(`purchases.line.type.${l.line_type}`), toCents(l.discount?.amount ?? '0') || Number(l.discount?.percent ?? 0) ? t('purchases.line.discountShort', { pct: l.discount.percent }) : '', nz(l.qty_returned) ? t('purchases.line.returned', { qty: formatQty(l.qty_returned, locale) }) : '']
                    .filter(Boolean)
                    .join(' · ')}
                  qty={formatQty(l.qty, locale)}
                  price={<Amount value={l.unit_price} symbol={false} />}
                  total={<Amount value={l.total ?? '0'} symbol={false} />}
                  last={i === b.lines.length - 1}
                />
              ))}
            </div>
            <div className="flex gap-6 max-[1180px]:flex-col">
              <div className="flex min-w-0 flex-1 flex-col gap-4">
                {(b.tax_invoice_number || nz(b.ppn)) && (
                  <div className="flex flex-col gap-1 rounded-[10px] border border-border p-4 text-[13px]">
                    <p className="font-medium text-ink">{t('purchases.vat.title')}</p>
                    <p className="text-ink-dim">
                      {b.tax_invoice_number ? <span className="font-mono">{b.tax_invoice_number}</span> : t('purchases.vat.noNumber')}
                      {b.tax_invoice_date && ` · ${formatDate(b.tax_invoice_date, locale)}`}
                    </p>
                    <p className="text-[12px] text-ink-faint">{b.ppn_creditable === false ? t('purchases.vat.creditable.no') : t('purchases.vat.creditable.short')}</p>
                  </div>
                )}
                {(b.withholdings ?? []).length > 0 && (
                  <div className="flex flex-col gap-2 rounded-[10px] border border-border p-4 text-[13px]">
                    <p className="font-medium text-ink">{t('purchases.wh.title')}</p>
                    {(b.withholdings ?? []).map((w) => (
                      <div key={w.id ?? w.tax_id} className="flex flex-wrap items-baseline gap-x-3">
                        <span className="font-mono text-ink-dim">{w.object_code || '–'}</span>
                        <span className="text-ink">{w.object_name}</span>
                        {w.rate && <span className="text-ink-faint">{formatRate(w.rate, locale)}</span>}
                        <span className="flex-1" />
                        <Amount value={w.amount ?? '0'} symbol={false} />
                        <span className="w-full text-[12px] text-ink-faint">
                          {w.slip_number ? t('purchases.wh.slip', { number: w.slip_number, date: w.slip_date ? formatDate(w.slip_date, locale) : '–' }) : t('purchases.wh.noSlip')}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
                {b.memo && <p className="text-[13px] whitespace-pre-wrap text-ink-dim">{b.memo}</p>}
                <BillSettlements businessId={businessId} bill={b} />
                <AttachmentsCard businessId={businessId} entity="purchase_bill" entityId={b.id} canEdit={live && can(grants, 'purchases', 'edit')} />
              </div>
              <div className="flex w-[340px] shrink-0 flex-col gap-[10px] max-[1180px]:w-full">
                <TotalRow label={t('purchases.tot.subtotal')} value={<Amount value={b.subtotal} symbol={false} />} />
                {nz(b.discount_total) && <TotalRow label={t('purchases.tot.discount')} value={<Amount value={`-${b.discount_total}`} symbol={false} />} />}
                {nz(b.other_dpp) && b.other_dpp !== b.dpp && <TotalRow label={t('purchases.tot.otherDpp')} hint="11/12" value={<Amount value={b.other_dpp} symbol={false} />} />}
                <TotalRow label={t('purchases.tot.ppn')} hint={ppnTax ? t('purchases.tot.ppnHint', { rate: formatRate(ppnTax.rate, locale) }) : undefined} value={<Amount value={b.ppn} symbol={false} />} />
                {nz(b.ppnbm) && <TotalRow label={t('purchases.tot.ppnbm')} value={<Amount value={b.ppnbm} symbol={false} />} />}
                <TotalRow emphasis label={t('purchases.tot.total')} value={<Amount value={b.total} />} />
                {nz(b.withholding) && <TotalRow label={t('purchases.tot.withholding')} value={<Amount value={`-${b.withholding}`} symbol={false} />} />}
                {nz(b.paid) && <TotalRow label={t('purchases.tot.paid')} value={<Amount value={`-${b.paid}`} symbol={false} />} />}
                {nz(b.credited) && <TotalRow label={t('purchases.tot.credited')} value={<Amount value={`-${b.credited}`} symbol={false} />} />}
                <TotalRow label={<span className="font-medium text-ink">{t('purchases.tot.balance')}</span>} value={<Amount value={b.balance} className="font-medium" />} />
              </div>
            </div>
          </div>
          {canPay && <RecordPaymentPanel key={b.balance} businessId={businessId} bill={b} />}
        </div>
      </PageContent>
    </>
  )
}
