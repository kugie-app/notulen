import { useMemo, useState } from 'react'
import { useQueries } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, hasKey, useLocale, useT } from '@notulen/i18n'
import { Badge, Breadcrumb, Button, buttonClasses, Card, DateInput, EmptyState, formatIDR, PageContent, PageSpinner, toCents, TextField, TopBar, useToast } from '@notulen/ui'
import { AcceptClaimDialog, ApplyDepositDialog, SendInvoiceDialog } from '../../../../../components/SalesDialogs'
import { SalesDocView, useDocDates } from '../../../../../components/SalesDocView'
import { AttachmentsCard, ConfirmDialog, InfoRow, InvoiceStatusBadge, PdfButton, ProofLink, statusLabel, TimelineItem } from '../../../../../components/SalesShared'
import { figuresFromDoc, TotalsBlock } from '../../../../../components/SalesTotals'
import { api, biz } from '../../../../../lib/api'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'
import {
  publicInvoiceUrl,
  salesKeys,
  useClaims,
  useDeposits,
  useInvoice,
  usePayments,
  useReturns,
  type Invoice,
  type Payment,
  type PaymentClaim,
} from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/invoices/$invoiceId')({ component: InvoicePage })

type Open = null | 'send' | 'remind' | 'void' | 'delete' | 'deposit'

function InvoicePage() {
  const { businessId, invoiceId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate()
  const q = useInvoice(businessId, invoiceId)
  const grants = useBusiness(businessId).data?.grants
  const [open, setOpen] = useState<Open>(null)
  const inv = q.data
  const canEdit = can(grants, 'sales', 'edit')
  const canCreate = can(grants, 'sales', 'create')
  const dates = useDocDates()
  const toast = useToast()

  const post = useSave({
    mutationFn: (_: void, ctx) => api.post<Invoice>(biz(businessId, `/sales/invoices/${invoiceId}/post`), {}, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'sales.invoice.posted',
  })
  const voidInv = useSave({
    mutationFn: (_: void, ctx) => api.post<Invoice>(biz(businessId, `/sales/invoices/${invoiceId}/void`), {}, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'sales.invoice.voided',
    onSuccess: () => setOpen(null),
  })
  const del = useSave({
    mutationFn: () => api.delete(biz(businessId, `/sales/invoices/${invoiceId}`)),
    invalidate: () => [salesKeys.all(businessId)],
    success: 'sales.invoice.deleted',
    onSuccess: () => void navigate({ to: '/b/$businessId/sales/invoices', params: { businessId } }),
  })
  const share = useSave({
    mutationFn: (_: void, ctx) => api.post<{ public_url: string; token: string }>(biz(businessId, `/sales/invoices/${invoiceId}/share`), {}, ctx),
    onSuccess: (r) => {
      const url = publicInvoiceUrl(window.location.origin, r.token)
      void navigator.clipboard
        .writeText(url)
        .then(() => toast.show({ tone: 'success', title: t('sales.share.copied'), description: url }))
        .catch(() => toast.show({ title: t('sales.share.link'), description: url }))
    },
  })

  if (q.isPending) return <PageSpinner />
  if (q.error || !inv) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />

  const posted = inv.state === 'posted'
  const draft = inv.state === 'draft'
  const open_ = posted && (toCents(inv.balance) ?? 0n) > 0n

  return (
    <>
      <TopBar
        title={
          <div className="flex items-center gap-3">
            <Breadcrumb
              items={[
                <Link key="l" to="/b/$businessId/sales/invoices" params={{ businessId }} className="hover:text-ink">
                  {t('sales.invoices')}
                </Link>,
                <span key="n" className="font-mono">
                  {inv.number}
                </span>,
              ]}
            />
            <InvoiceStatusBadge status={inv.status} />
          </div>
        }
        actions={
          <>
            <PdfButton businessId={businessId} path={`/sales/invoices/${inv.id}/pdf`} name={inv.number} />
            {canEdit && inv.state !== 'void' && (
              <Link to="/b/$businessId/sales/invoices/$invoiceId/edit" params={{ businessId, invoiceId }} className={buttonClasses({ variant: 'secondary', size: 'sm' })}>
                {t('common.edit')}
              </Link>
            )}
            {draft && canEdit && <Button size="sm" label={t('sales.invoice.post')} loading={post.isPending} onClick={() => post.mutate()} />}
            {posted && <Button size="sm" variant="secondary" label={t('sales.share.copy')} loading={share.isPending} onClick={() => share.mutate()} />}
            {posted && canEdit && inv.status !== 'paid' && <Button size="sm" label={t('sales.send.button')} onClick={() => setOpen('send')} />}
          </>
        }
      />
      <PageContent>
        <div className="grid grid-cols-[minmax(0,1fr)_360px] gap-8 max-[1180px]:grid-cols-1">
          <div className="min-w-0">
            <SalesDocView businessId={businessId} doc={inv} kind="invoice" dates={dates(inv.date, 'due', inv.due_date)} />
          </div>
          <div className="flex flex-col gap-4">
            <section className="flex flex-col gap-3 rounded-[12px] border border-border bg-surface p-5">
              <p className="text-[13px] text-ink-dim">{posted ? t('sales.totals.balance') : t('sales.totals.total')}</p>
              <p className="font-mono text-[28px] font-medium tracking-[-0.02em] text-ink">{formatIDR(posted ? inv.balance : inv.total)}</p>
              <div className="flex flex-col">
                <InfoRow label={t('sales.field.customer')}>{inv.contact_name}</InfoRow>
                <InfoRow label={t('sales.field.dueDate')}>{formatDateL(inv.due_date)}</InfoRow>
                {inv.faktur_number && (
                  <InfoRow label={t('sales.field.fakturNumber')} mono>
                    {inv.faktur_number}
                  </InfoRow>
                )}
                {inv.reference && <InfoRow label={t('sales.field.reference')}>{inv.reference}</InfoRow>}
              </div>
              <div className="flex flex-wrap gap-2 pt-1">
                {open_ && canCreate && (
                  <Link
                    to="/b/$businessId/sales/payments/new"
                    params={{ businessId }}
                    search={{ contact_id: inv.contact_id, invoice_id: inv.id }}
                    className={buttonClasses({ size: 'sm' })}
                  >
                    {t('sales.payment.record')}
                  </Link>
                )}
                {open_ && canEdit && <Button size="sm" variant="secondary" label={t('sales.remind.button')} onClick={() => setOpen('remind')} />}
                {open_ && canCreate && <Button size="sm" variant="secondary" label={t('sales.deposit.apply')} onClick={() => setOpen('deposit')} />}
                {posted && canCreate && (
                  <Link to="/b/$businessId/sales/returns/new" params={{ businessId }} search={{ invoice_id: inv.id }} className={buttonClasses({ variant: 'secondary', size: 'sm' })}>
                    {t('sales.return.create')}
                  </Link>
                )}
                {posted && canEdit && <Button size="sm" variant="ghost" label={t('sales.void')} onClick={() => setOpen('void')} />}
                {draft && can(grants, 'sales', 'delete') && <Button size="sm" variant="ghost" label={t('common.delete')} onClick={() => setOpen('delete')} />}
              </div>
            </section>

            <InvoiceClaims businessId={businessId} invoice={inv} canEdit={canEdit} />

            {posted && <FakturCard businessId={businessId} invoice={inv} canEdit={canEdit} />}

            <section className="flex flex-col gap-3 rounded-[12px] bg-canvas p-5">
              <TotalsBlock totals={figuresFromDoc(inv)} code={inv.transaction_code} paid={inv.paid_amount} balance={inv.balance} />
            </section>

            <InvoiceHistory businessId={businessId} invoice={inv} />

            <AttachmentsCard businessId={businessId} entity="sales_invoice" entityId={inv.id} canEdit={canEdit && inv.state !== 'void'} />
          </div>
        </div>
      </PageContent>

      {open === 'send' && <SendInvoiceDialog businessId={businessId} invoice={inv} mode="invoice" open onClose={() => setOpen(null)} />}
      {open === 'remind' && <SendInvoiceDialog businessId={businessId} invoice={inv} mode="reminder" open onClose={() => setOpen(null)} />}
      {open === 'deposit' && <ApplyDepositDialog businessId={businessId} invoice={inv} open onClose={() => setOpen(null)} />}
      <ConfirmDialog
        open={open === 'void'}
        onClose={() => setOpen(null)}
        title={t('sales.invoice.voidTitle', { number: inv.number })}
        body={voidInv.error ? errorMessage(voidInv.error, t) : t('sales.invoice.voidBody')}
        confirm={t('sales.void')}
        pending={voidInv.isPending}
        onConfirm={() => voidInv.mutate()}
      />
      <ConfirmDialog
        open={open === 'delete'}
        onClose={() => setOpen(null)}
        title={t('sales.invoice.deleteTitle', { number: inv.number })}
        confirm={t('common.delete')}
        pending={del.isPending}
        onConfirm={() => del.mutate()}
      />
    </>
  )

  function formatDateL(d: string) {
    return <DateText date={d} />
  }
}

function DateText({ date }: { date: string | null | undefined }) {
  const { locale } = useLocale()
  return <>{date ? formatDate(date, locale) : '–'}</>
}

/** Pending "Saya sudah bayar" claims on this invoice (Paper F4 "Konfirmasi dari klien"). */
function InvoiceClaims({ businessId, invoice, canEdit }: { businessId: string; invoice: Invoice; canEdit: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const claims = useClaims(businessId, 'pending', invoice.status === 'awaiting_bank')
  const mine = (claims.data ?? []).filter((c) => c.invoice_id === invoice.id)
  const [accept, setAccept] = useState<PaymentClaim | null>(null)
  const [reject, setReject] = useState<PaymentClaim | null>(null)
  const rej = useSave({
    mutationFn: (v: { id: string; reason: string }, ctx) => api.post(biz(businessId, `/sales/payment-claims/${v.id}/reject`), { reason: v.reason }, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'actions']],
    success: 'sales.claim.rejected',
    onSuccess: () => setReject(null),
  })
  if (mine.length === 0) return null
  return (
    <>
      {mine.map((c) => (
        <section key={c.id} className="flex flex-col gap-2 rounded-[12px] border border-dashed border-positive bg-surface p-5">
          <div className="flex items-center justify-between">
            <p className="text-[14px] font-semibold text-ink">{t('sales.claim.fromClient')}</p>
            <Badge status="claimed" label={t('sales.status.awaiting_bank')} />
          </div>
          <p className="text-[13px] text-ink-dim">
            {t('sales.claim.says', { payer: c.payer_name, amount: formatIDR(c.amount), date: formatDate(c.paid_date, locale) })}
          </p>
          {c.note && <p className="text-[13px] text-ink">“{c.note}”</p>}
          {c.has_proof && <ProofLink businessId={businessId} claimId={c.id} />}
          {canEdit && (
            <div className="flex gap-2 pt-1">
              <Button size="sm" label={t('sales.claim.accept')} onClick={() => setAccept(c)} />
              <Button size="sm" variant="ghost" label={t('sales.claim.reject')} onClick={() => setReject(c)} />
            </div>
          )}
        </section>
      ))}
      {accept && <AcceptClaimDialog businessId={businessId} claim={accept} open onClose={() => setAccept(null)} />}
      <ConfirmDialog
        open={Boolean(reject)}
        onClose={() => setReject(null)}
        title={t('sales.claim.rejectTitle')}
        body={t('sales.claim.rejectBody')}
        reason={t('sales.claim.reason')}
        confirm={t('sales.claim.reject')}
        pending={rej.isPending}
        onConfirm={(reason) => reject && rej.mutate({ id: reject.id, reason })}
      />
    </>
  )
}

/**
 * The tax invoice number (NSFP) of a posted invoice. Saved on its own
 * (PUT /faktur) so it works in a reported VAT period without a re-post.
 */
function FakturCard({ businessId, invoice, canEdit }: { businessId: string; invoice: Invoice; canEdit: boolean }) {
  const t = useT()
  const [nsfp, setNsfp] = useState(invoice.faktur_number)
  const [date, setDate] = useState(invoice.faktur_date?.slice(0, 10) ?? '')
  const dirty = nsfp !== invoice.faktur_number || date !== (invoice.faktur_date?.slice(0, 10) ?? '')
  const save = useSave({
    mutationFn: (_: void) => api.put<Invoice>(biz(businessId, `/sales/invoices/${invoice.id}/faktur`), { nsfp: nsfp.trim(), date: date || null, status: '' }),
    invalidate: () => [salesKeys.all(businessId)],
    success: 'sales.faktur.saved',
  })
  return (
    <section className="flex flex-col gap-3 rounded-[12px] border border-border bg-surface p-5">
      <div className="flex items-center justify-between">
        <p className="text-[14px] font-semibold text-ink">{t('sales.taxInvoice')}</p>
        {invoice.faktur_status && invoice.faktur_status !== 'none' && <Badge tone="faint" label={fakturLabel(t, invoice.faktur_status)} />}
      </div>
      <TextField label={t('sales.field.fakturNumber')} value={nsfp} disabled={!canEdit} onChange={(e) => setNsfp(e.target.value)} error={save.fieldErrors.nsfp} placeholder={t('sales.field.fakturNumberPlaceholder')} />
      <DateInput label={t('sales.field.fakturDate')} value={date} disabled={!canEdit} onChange={setDate} error={save.fieldErrors.date} />
      {canEdit && dirty && <Button size="sm" variant="secondary" label={t('common.save')} loading={save.isPending} onClick={() => save.mutate()} />}
    </section>
  )
}

function fakturLabel(t: ReturnType<typeof useT>, status: string): string {
  const key = `sales.faktur.${status}`
  return hasKey(key) ? t(key) : status
}

interface Event {
  date: string
  title: string
  detail?: string
  to?: { kind: 'payment' | 'return' | 'deposit'; id: string }
  done: boolean
}

/**
 * The invoice's history: issued, sent, opened, payments, deposits used and
 * returns. There is no per-invoice payment endpoint, so payments are found
 * among the customer's recent payments (see the API gaps in the report).
 */
function InvoiceHistory({ businessId, invoice }: { businessId: string; invoice: Invoice }) {
  const t = useT()
  const { locale } = useLocale()
  const posted = invoice.state !== 'draft'
  const payments = usePayments(businessId, { contact_id: invoice.contact_id, from: invoice.date, limit: 20 })
  const details = useQueries({
    queries: (posted ? (payments.data ?? []) : []).slice(0, 20).map((p) => ({
      queryKey: salesKeys.one(businessId, 'payments', p.id),
      queryFn: ({ signal }: { signal: AbortSignal }) => api.get<Payment>(biz(businessId, `/sales/payments/${p.id}`), undefined, signal),
      staleTime: 30_000,
    })),
  })
  const deposits = useDeposits(businessId, { contact_id: invoice.contact_id }, posted)
  const returns = useReturns(businessId, { contact_id: invoice.contact_id })
  const events = useMemo(() => {
    const out: Event[] = [{ date: invoice.date, title: t(posted ? 'sales.history.issued' : 'sales.history.drafted'), done: true }]
    if (invoice.last_sent_at) out.push({ date: invoice.last_sent_at, title: t('sales.history.sent'), done: true })
    if (invoice.first_viewed_at) out.push({ date: invoice.first_viewed_at, title: t('sales.history.viewed'), done: true })
    for (const d of details) {
      const p = d.data
      if (!p) continue
      for (const l of p.lines ?? []) {
        if (l.invoice_id !== invoice.id) continue
        out.push({
          date: p.date,
          title: t('sales.history.payment', { amount: formatIDR(l.amount), number: p.number }),
          detail: p.state === 'void' ? statusLabel(t, 'void') : (toCents(l.withholding ?? '0') ?? 0n) > 0n ? t('sales.history.withheld', { amount: formatIDR(l.withholding ?? '0') }) : undefined,
          to: { kind: 'payment', id: p.id },
          done: p.state !== 'void',
        })
      }
    }
    for (const d of deposits.data ?? []) {
      for (const a of d.applications ?? []) {
        if (a.invoice_id !== invoice.id) continue
        out.push({ date: a.date, title: t('sales.history.deposit', { amount: formatIDR(a.amount), number: d.number }), to: { kind: 'deposit', id: d.id }, done: a.state !== 'void' })
      }
    }
    for (const r of returns.data ?? []) {
      if (r.invoice_id !== invoice.id) continue
      out.push({ date: r.date, title: t('sales.history.return', { amount: formatIDR(r.total), number: r.number }), to: { kind: 'return', id: r.id }, done: r.state !== 'void' })
    }
    if (invoice.status === 'paid') out.push({ date: '9999', title: t('sales.history.paid'), done: true })
    else if (posted && invoice.state !== 'void') out.push({ date: '9999', title: t('sales.history.waiting'), done: false })
    if (invoice.state === 'void') out.push({ date: '9999', title: statusLabel(t, 'void'), done: true })
    return out.sort((a, b) => a.date.localeCompare(b.date))
  }, [invoice, details, deposits.data, returns.data, posted, t])

  return (
    <Card title={t('sales.history')} padded>
      {events.map((e, i) => (
        <TimelineItem
          key={i}
          done={e.done}
          title={e.title}
          detail={[e.date !== '9999' ? formatDate(e.date.slice(0, 10), locale) : '', e.detail].filter(Boolean).join(' · ') || undefined}
          to={
            e.to && (
              <Link
                to={e.to.kind === 'payment' ? '/b/$businessId/sales/payments/$paymentId' : e.to.kind === 'return' ? '/b/$businessId/sales/returns/$returnId' : '/b/$businessId/sales/deposits/$depositId'}
                params={{ businessId, paymentId: e.to.id, returnId: e.to.id, depositId: e.to.id }}
                className="text-[12px] text-ink-dim hover:text-ink"
              >
                →
              </Link>
            )
          }
        />
      ))}
    </Card>
  )
}
