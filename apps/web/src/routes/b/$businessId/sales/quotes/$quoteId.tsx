import { useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Breadcrumb, Button, buttonClasses, Card, EmptyState, formatIDR, PageContent, PageSpinner, TopBar } from '@notulen/ui'
import { ConvertDialog } from '../../../../../components/SalesDialogs'
import { SalesDocView, useDocDates } from '../../../../../components/SalesDocView'
import { ConfirmDialog, DocStatusBadge, InfoRow, PdfButton, TimelineItem } from '../../../../../components/SalesShared'
import { figuresFromDoc, TotalsBlock } from '../../../../../components/SalesTotals'
import { api, biz } from '../../../../../lib/api'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'
import { convertSources, salesKeys, useQuote, type ConvertRequest, type Invoice, type Order, type Quote } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/quotes/$quoteId')({ component: QuotePage })

type Open = null | 'order' | 'invoice' | 'void'

function QuotePage() {
  const { businessId, quoteId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const q = useQuote(businessId, quoteId)
  const grants = useBusiness(businessId).data?.grants
  const [open, setOpen] = useState<Open>(null)
  const dates = useDocDates()
  const canEdit = can(grants, 'sales', 'edit')
  const canCreate = can(grants, 'sales', 'create')
  const inv = [salesKeys.all(businessId), ['biz', businessId, 'ledger']]

  const setState = useSave({
    mutationFn: (state: 'open' | 'accepted' | 'declined', ctx) => api.post<Quote>(biz(businessId, `/sales/quotes/${quoteId}/state`), { state }, ctx),
    invalidate: () => inv,
    success: 'sales.quote.updated',
  })
  const voidQ = useSave({
    mutationFn: (_: void, ctx) => api.post<Quote>(biz(businessId, `/sales/quotes/${quoteId}/void`), {}, ctx),
    invalidate: () => inv,
    success: 'sales.quote.voided',
    onSuccess: () => setOpen(null),
  })
  const toOrder = useSave({
    mutationFn: (req: ConvertRequest, ctx) => api.post<Order>(biz(businessId, `/sales/quotes/${quoteId}/order`), req, ctx),
    invalidate: () => inv,
    success: 'sales.order.created',
    quietCodes: ['exceeds_remaining', 'nothing_remaining'],
    onSuccess: (o) => void navigate({ to: '/b/$businessId/sales/orders/$orderId', params: { businessId, orderId: o.id } }),
  })
  // Quote → invoice in one step (the API links it through an order in the same transaction).
  const toInvoice = useSave({
    mutationFn: (req: ConvertRequest, ctx) => api.post<Invoice>(biz(businessId, `/sales/quotes/${quoteId}/invoice`), req, ctx),
    invalidate: () => inv,
    success: 'sales.invoice.created',
    quietCodes: ['exceeds_remaining', 'nothing_remaining'],
    onSuccess: (i) => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId', params: { businessId, invoiceId: i.id } }),
  })

  if (q.isPending) return <PageSpinner />
  if (q.error || !q.data) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  const quote = q.data
  const live = quote.state === 'open' || quote.state === 'accepted'
  const convertible = live && quote.status !== 'ordered'
  const sources = convertSources(quote.lines, quote.progress)

  return (
    <>
      <TopBar
        title={
          <div className="flex items-center gap-3">
            <Breadcrumb
              items={[
                <Link key="l" to="/b/$businessId/sales/quotes" params={{ businessId }} className="hover:text-ink">
                  {t('sales.quotes')}
                </Link>,
                <span key="n" className="font-mono">
                  {quote.number}
                </span>,
              ]}
            />
            <DocStatusBadge status={quote.status} />
          </div>
        }
        actions={
          <>
            {canCreate && (
              <Link to="/b/$businessId/sales/quotes/new" params={{ businessId }} search={{ copy: quoteId }} className={buttonClasses({ variant: 'ghost', size: 'sm' })}>
                {t('form.duplicate')}
              </Link>
            )}
            <PdfButton businessId={businessId} path={`/sales/quotes/${quote.id}/pdf`} name={quote.number} />
            {canEdit && live && (
              <Link to="/b/$businessId/sales/quotes/$quoteId/edit" params={{ businessId, quoteId }} className={buttonClasses({ variant: 'secondary', size: 'sm' })}>
                {t('common.edit')}
              </Link>
            )}
            {canCreate && convertible && <Button size="sm" variant="secondary" label={t('sales.quote.toOrder')} onClick={() => setOpen('order')} />}
          </>
        }
      />
      <PageContent>
        <div className="grid grid-cols-[minmax(0,1fr)_360px] gap-8 max-[1180px]:grid-cols-1">
          <div className="min-w-0">
            <SalesDocView businessId={businessId} doc={quote} kind="quote" dates={dates(quote.date, 'expiry', quote.expiry_date)} />
          </div>
          <div className="flex flex-col gap-4">
            {canCreate && convertible && (
              <section className="flex flex-col gap-3 rounded-[12px] border border-border bg-surface p-5">
                <p className="text-[15px] font-semibold text-ink">{t('sales.quote.toInvoiceTitle', { number: quote.number })}</p>
                <p className="text-[13px] leading-5 text-ink-dim">{t('sales.quote.toInvoiceBody')}</p>
                <p className="font-mono text-[22px] font-medium text-ink">{formatIDR(quote.total)}</p>
                <Button label={t('sales.quote.toInvoice')} onClick={() => setOpen('invoice')} />
              </section>
            )}
            <section className="flex flex-col gap-1 rounded-[12px] border border-border bg-surface p-5">
              <InfoRow label={t('sales.field.customer')}>{quote.contact_name}</InfoRow>
              <InfoRow label={t('sales.field.quoteDate')}>{formatDate(quote.date, locale)}</InfoRow>
              <InfoRow label={t('sales.field.expiryDate')}>{quote.expiry_date ? formatDate(quote.expiry_date, locale) : ''}</InfoRow>
              {quote.reference && <InfoRow label={t('sales.field.reference')}>{quote.reference}</InfoRow>}
              {canEdit && quote.state === 'open' && (
                <div className="flex gap-2 pt-2">
                  <Button size="sm" variant="secondary" label={t('sales.quote.accept')} loading={setState.isPending} onClick={() => setState.mutate('accepted')} />
                  <Button size="sm" variant="ghost" label={t('sales.quote.decline')} onClick={() => setState.mutate('declined')} />
                </div>
              )}
              {canEdit && (quote.state === 'accepted' || quote.state === 'declined') && quote.status !== 'ordered' && (
                <div className="pt-2">
                  <Button size="sm" variant="ghost" label={t('sales.quote.reopen')} onClick={() => setState.mutate('open')} />
                </div>
              )}
              {canEdit && quote.state !== 'void' && (
                <div className="pt-1">
                  <Button size="sm" variant="ghost" label={t('sales.void')} onClick={() => setOpen('void')} />
                </div>
              )}
            </section>
            <section className="flex flex-col gap-3 rounded-[12px] bg-canvas p-5">
              <TotalsBlock totals={figuresFromDoc(quote)} code={quote.transaction_code} />
            </section>
            <Card title={t('sales.history')} padded>
              <TimelineItem done title={t('sales.history.quoted')} detail={formatDate(quote.date, locale)} />
              {quote.state === 'accepted' && <TimelineItem done title={t('sales.status.accepted')} />}
              {quote.state === 'declined' && <TimelineItem done title={t('sales.status.declined')} />}
              {(quote.status === 'ordered' || quote.status === 'partially_ordered') && <TimelineItem done title={t(`sales.status.${quote.status}`)} />}
              {quote.state === 'void' && <TimelineItem done title={t('sales.status.void')} />}
            </Card>
          </div>
        </div>
      </PageContent>

      {open === 'order' && (
        <ConvertDialog
          open
          onClose={() => setOpen(null)}
          title={t('sales.quote.toOrder')}
          description={t('sales.convert.partialHint')}
          sources={sources}
          confirm={t('sales.quote.toOrder')}
          pending={toOrder.isPending}
          error={toOrder.error}
          onConfirm={(req) => toOrder.mutate(req)}
        />
      )}
      {open === 'invoice' && (
        <ConvertDialog
          open
          onClose={() => setOpen(null)}
          title={t('sales.quote.toInvoice')}
          description={t('sales.quote.viaOrder')}
          sources={sources}
          confirm={t('sales.quote.toInvoice')}
          allowDraft
          pending={toInvoice.isPending}
          error={toInvoice.error}
          onConfirm={(req) => toInvoice.mutate(req)}
        />
      )}
      <ConfirmDialog
        open={open === 'void'}
        onClose={() => setOpen(null)}
        title={t('sales.quote.voidTitle', { number: quote.number })}
        body={voidQ.error ? errorMessage(voidQ.error, t) : undefined}
        confirm={t('sales.void')}
        pending={voidQ.isPending}
        onConfirm={() => voidQ.mutate()}
      />
    </>
  )
}
