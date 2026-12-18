import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Card, DateInput, Dialog, EmptyState, PageContent, PageSpinner, Select, Table, TBody, TD, TH, THead, TopBar, TotalRow, TR } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { ConfirmAction, CrumbLink, Facts, PurchasesCrumb, StatusBadge } from '../../../../../components/purchases/common'
import { api, biz } from '../../../../../lib/api'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { EXCHANGE_STATUSES, purKeys, usePurchaseDoc, type Exchange, type ExchangeStatus } from '../../../../../lib/purchases'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/exchanges/$exchangeId')({ component: ExchangePage })

function ExchangePage() {
  const { businessId, exchangeId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const q = usePurchaseDoc<Exchange>(businessId, 'invoice-exchanges', exchangeId)
  const x = q.data
  const crumb = (
    <PurchasesCrumb
      items={[
        <CrumbLink key="x" to="/b/$businessId/purchases/exchanges" businessId={businessId} label={t('nav.purchases.exchanges')} />,
        <span key="n" className="flex items-center gap-2">
          {x?.number ?? '…'}
          {x && <StatusBadge status={x.status} />}
        </span>,
      ]}
    />
  )
  if (!x) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent>{q.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  return (
    <>
      <TopBar
        title={crumb}
        actions={
          <>
            {can(grants, 'purchases', 'delete') && (
              <ConfirmAction
                businessId={businessId}
                variant="ghost"
                confirmVariant="danger"
                method="delete"
                label={t('common.delete')}
                title={t('purchases.exchange.delete.title', { number: x.number })}
                body={t('purchases.exchange.delete.body')}
                path={`/invoice-exchanges/${x.id}`}
                success="purchases.exchange.deleted"
                onDone={() => void navigate({ to: '/b/$businessId/purchases/exchanges', params: { businessId } })}
              />
            )}
            {can(grants, 'purchases', 'edit') && <StatusButton businessId={businessId} exchange={x} />}
          </>
        }
      />
      <PageContent>
        <Facts
          items={[
            [t('purchases.f.supplier'), x.supplier_name],
            [t('purchases.f.date'), formatDate(x.date, locale)],
            [t('purchases.exchange.planned'), x.planned_payment_date ? formatDate(x.planned_payment_date, locale) : '–'],
          ]}
        />
        {x.all_paid && x.status !== 'paid' && <Notice>{t('purchases.exchange.allPaid')}</Notice>}
        <Card title={t('purchases.exchange.bills')}>
          <Table>
            <THead>
              <tr>
                <TH>{t('purchases.col.number')}</TH>
                <TH>{t('purchases.f.supplierInvoice')}</TH>
                <TH className="w-28">{t('purchases.col.due')}</TH>
                <TH className="w-32">{t('purchases.col.status')}</TH>
                <TH align="right" className="w-36">
                  {t('purchases.col.amount')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.col.balance')}
                </TH>
              </tr>
            </THead>
            <TBody>
              {(x.bills ?? []).map((b) => (
                <TR key={b.bill_id}>
                  <TD mono>
                    <Link to="/b/$businessId/purchases/bills/$billId" params={{ businessId, billId: b.bill_id }} className="hover:underline">
                      {b.number}
                    </Link>
                  </TD>
                  <TD muted className="text-[13px]">
                    {b.supplier_invoice_number || '–'}
                  </TD>
                  <TD muted className="text-[13px]">
                    {b.due_date ? formatDate(b.due_date, locale) : '–'}
                  </TD>
                  <TD>
                    <StatusBadge status={b.status} />
                  </TD>
                  <TD align="right" mono>
                    <Amount value={b.amount} symbol={false} />
                  </TD>
                  <TD align="right" mono>
                    <Amount value={b.balance} symbol={false} />
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
        <div className="flex gap-6 max-[1180px]:flex-col">
          <p className="min-w-0 flex-1 text-[13px] whitespace-pre-wrap text-ink-dim">{x.memo}</p>
          <div className="w-[340px] shrink-0 max-[1180px]:w-full">
            <TotalRow emphasis label={t('purchases.exchange.total')} value={<Amount value={x.total} />} />
          </div>
        </div>
      </PageContent>
    </>
  )
}

function StatusButton({ businessId, exchange }: { businessId: string; exchange: Exchange }) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const [status, setStatus] = useState<ExchangeStatus>(exchange.status)
  const [planned, setPlanned] = useState(exchange.planned_payment_date?.slice(0, 10) ?? '')
  const save = useSave({
    mutationFn: (_: void, ctx) => api.post<Exchange>(biz(businessId, `/invoice-exchanges/${exchange.id}/status`), { status, planned_payment_date: planned || null }, ctx),
    optimistic: {
      queryKey: () => purKeys.doc(businessId, 'invoice-exchanges', exchange.id),
      update: (old) => (old ? { ...(old as Exchange), status, planned_payment_date: planned || null } : old),
    },
    invalidate: () => [purKeys.all(businessId)],
    success: 'purchases.exchange.statusChanged',
    onSuccess: () => setOpen(false),
  })
  const fe = save.fieldErrors
  return (
    <>
      <Button size="sm" label={t('purchases.exchange.changeStatus')} onClick={() => (save.reset(), setStatus(exchange.status), setOpen(true))} />
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        size="sm"
        title={t('purchases.exchange.changeStatus')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setOpen(false)} />
            <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate()} />
          </>
        }
      >
        <Select label={t('purchases.col.status')} value={status} onChange={(v) => setStatus(v as ExchangeStatus)} options={EXCHANGE_STATUSES.map((s) => ({ value: s, label: t(`purchases.status.${s}`) }))} error={fe.status} />
        <DateInput label={t('purchases.exchange.planned')} value={planned} onChange={setPlanned} error={fe.planned_payment_date} />
        {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
      </Dialog>
    </>
  )
}
