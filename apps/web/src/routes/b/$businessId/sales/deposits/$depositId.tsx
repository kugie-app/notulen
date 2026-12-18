import { useMemo, useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Breadcrumb, Button, Card, DateInput, Dialog, EmptyState, formatIDR, MoneyInput, PageContent, PageSpinner, Select, Table, TBody, TD, TH, THead, toCents, TopBar, TotalRow, TR } from '@notulen/ui'
import { ConfirmDialog, DocStatusBadge, InfoRow, useBankOptions } from '../../../../../components/SalesShared'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'
import { salesKeys, useDeposit, useInvoices, type Deposit } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/deposits/$depositId')({ component: DepositPage })

const OPEN = new Set(['unpaid', 'partial', 'overdue', 'awaiting_bank'])

function DepositPage() {
  const { businessId, depositId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const q = useDeposit(businessId, depositId)
  const grants = useBusiness(businessId).data?.grants
  const banks = useBankOptions(businessId)
  const [open, setOpen] = useState<null | 'apply' | 'void'>(null)
  const [unapply, setUnapply] = useState<string | null>(null)
  const inv = [salesKeys.all(businessId), ['biz', businessId, 'ledger']]
  const voidD = useSave({
    mutationFn: (_: void, ctx) => api.post<Deposit>(biz(businessId, `/sales/deposits/${depositId}/void`), {}, ctx),
    invalidate: () => inv,
    success: 'sales.deposit.voided',
    onSuccess: () => setOpen(null),
  })
  const voidApp = useSave({
    mutationFn: (id: string, ctx) => api.post(biz(businessId, `/sales/deposit-applications/${id}/void`), {}, ctx),
    invalidate: () => inv,
    success: 'sales.deposit.unapplied',
    onSuccess: () => setUnapply(null),
  })
  if (q.isPending) return <PageSpinner />
  if (q.error || !q.data) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  const d = q.data
  const canEdit = can(grants, 'sales', 'edit')
  const hasBalance = d.state === 'posted' && (toCents(d.balance) ?? 0n) > 0n
  return (
    <>
      <TopBar
        title={
          <div className="flex items-center gap-3">
            <Breadcrumb
              items={[
                <Link key="l" to="/b/$businessId/sales/deposits" params={{ businessId }} className="hover:text-ink">
                  {t('sales.deposits')}
                </Link>,
                <span key="n" className="font-mono">
                  {d.number}
                </span>,
              ]}
            />
            <DocStatusBadge status={d.state} />
          </div>
        }
        actions={
          <>
            {hasBalance && can(grants, 'sales', 'create') && <Button size="sm" label={t('sales.deposit.applyToInvoice')} onClick={() => setOpen('apply')} />}
            {d.state === 'posted' && canEdit && !d.payment_id && !d.return_id && <Button size="sm" variant="secondary" label={t('sales.void')} onClick={() => setOpen('void')} />}
          </>
        }
      />
      <PageContent>
        <div className="grid grid-cols-[minmax(0,1fr)_340px] gap-8 max-[1180px]:grid-cols-1">
          <Card title={t('sales.deposit.applications')}>
            {(d.applications ?? []).length === 0 ? (
              <EmptyState title={t('sales.deposit.notApplied')} />
            ) : (
              <Table>
                <THead>
                  <TR>
                    <TH>{t('sales.col.number')}</TH>
                    <TH>{t('sales.col.date')}</TH>
                    <TH align="right">{t('sales.col.amount')}</TH>
                    <TH> </TH>
                  </TR>
                </THead>
                <TBody>
                  {(d.applications ?? []).map((a) => (
                    <TR key={a.id}>
                      <TD mono>
                        <Link to="/b/$businessId/sales/invoices/$invoiceId" params={{ businessId, invoiceId: a.invoice_id }} className="hover:underline">
                          {a.invoice_number}
                        </Link>
                      </TD>
                      <TD muted>{formatDate(a.date, locale)}</TD>
                      <TD align="right" mono className={a.state === 'void' ? 'text-ink-faint line-through' : ''}>
                        {formatIDR(a.amount, { symbol: false })}
                      </TD>
                      <TD align="right">
                        {a.state === 'void' ? (
                          <DocStatusBadge status="void" />
                        ) : (
                          canEdit && <Button size="sm" variant="ghost" label={t('sales.deposit.unapply')} onClick={() => setUnapply(a.id)} />
                        )}
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            )}
          </Card>
          <div className="flex flex-col gap-4">
            <section className="flex flex-col gap-1 rounded-[12px] border border-border bg-surface p-5">
              <InfoRow label={t('sales.field.customer')}>{d.contact_name}</InfoRow>
              <InfoRow label={t('sales.field.date')}>{formatDate(d.date, locale)}</InfoRow>
              <InfoRow label={t('sales.field.bankAccount')}>{d.account_id ? (banks.byId.get(d.account_id)?.name ?? '') : ''}</InfoRow>
              {d.payment_id && (
                <InfoRow label={t('sales.deposit.fromPayment')}>
                  <Link to="/b/$businessId/sales/payments/$paymentId" params={{ businessId, paymentId: d.payment_id }} className="hover:underline">
                    {t('sales.open')} →
                  </Link>
                </InfoRow>
              )}
              {d.return_id && (
                <InfoRow label={t('sales.deposit.fromReturn')}>
                  <Link to="/b/$businessId/sales/returns/$returnId" params={{ businessId, returnId: d.return_id }} className="hover:underline">
                    {t('sales.open')} →
                  </Link>
                </InfoRow>
              )}
              {d.notes && <InfoRow label={t('sales.field.notes')}>{d.notes}</InfoRow>}
            </section>
            <section className="flex flex-col gap-2.5 rounded-[12px] bg-canvas p-5">
              <TotalRow label={t('sales.field.amount')} value={formatIDR(d.amount)} />
              <TotalRow label={t('sales.deposit.used')} value={formatIDR(`-${d.applied}`)} />
              <TotalRow label={t('sales.deposit.balance')} value={formatIDR(d.balance)} emphasis />
            </section>
          </div>
        </div>
      </PageContent>
      {open === 'apply' && <ApplyToInvoice businessId={businessId} deposit={d} onClose={() => setOpen(null)} />}
      <ConfirmDialog
        open={open === 'void'}
        onClose={() => setOpen(null)}
        title={t('sales.deposit.voidTitle', { number: d.number })}
        body={voidD.error ? errorMessage(voidD.error, t) : undefined}
        confirm={t('sales.void')}
        pending={voidD.isPending}
        onConfirm={() => voidD.mutate()}
      />
      <ConfirmDialog
        open={Boolean(unapply)}
        onClose={() => setUnapply(null)}
        title={t('sales.deposit.unapplyTitle')}
        body={voidApp.error ? errorMessage(voidApp.error, t) : undefined}
        confirm={t('sales.deposit.unapply')}
        pending={voidApp.isPending}
        onConfirm={() => unapply && voidApp.mutate(unapply)}
      />
    </>
  )
}

function ApplyToInvoice({ businessId, deposit, onClose }: { businessId: string; deposit: Deposit; onClose: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const invoices = useInvoices(businessId, { contact_id: deposit.contact_id })
  const open = useMemo(() => (invoices.data ?? []).filter((i) => OPEN.has(i.status)), [invoices.data])
  const [invoiceId, setInvoiceId] = useState<string | null>(null)
  const [date, setDate] = useState(today())
  const [amount, setAmount] = useState('')
  const apply = useSave({
    mutationFn: (_: void, ctx) => api.post(biz(businessId, `/sales/deposits/${deposit.id}/apply`), { invoice_id: invoiceId, date, amount: amount || '0' }, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'sales.deposit.applied',
    onSuccess: onClose,
  })
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('sales.deposit.applyToInvoice')}
      description={t('sales.deposit.available', { amount: formatIDR(deposit.balance) })}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('sales.deposit.apply')} disabled={!invoiceId} loading={apply.isPending} onClick={() => apply.mutate()} />
        </>
      }
    >
      {open.length === 0 && !invoices.isPending ? (
        <p className="text-[13px] text-ink-dim">{t('sales.payment.noOpen')}</p>
      ) : (
        <Select
          label={t('sales.invoice')}
          value={invoiceId}
          error={apply.fieldErrors.invoice_id}
          options={open.map((i) => ({ value: i.id, label: `${i.number} · ${formatDate(i.due_date, locale)}`, hint: formatIDR(i.balance) }))}
          onChange={(v) => {
            setInvoiceId(v)
            const i = open.find((x) => x.id === v)
            if (i) setAmount((toCents(i.balance) ?? 0n) < (toCents(deposit.balance) ?? 0n) ? i.balance : deposit.balance)
          }}
        />
      )}
      <div className="grid grid-cols-2 gap-4">
        <DateInput label={t('sales.field.date')} value={date} onChange={setDate} error={apply.fieldErrors.date} />
        <MoneyInput label={t('sales.field.amount')} value={amount} onChange={setAmount} error={apply.fieldErrors.amount} />
      </div>
    </Dialog>
  )
}
