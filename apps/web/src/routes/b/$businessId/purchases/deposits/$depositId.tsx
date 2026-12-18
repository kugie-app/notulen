import { createFileRoute, Link } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Card, DateInput, Dialog, EmptyState, formatIDR, MoneyInput, PageContent, PageSpinner, Select, Table, TBody, TD, TH, THead, TopBar, TR, toCents } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { ConfirmAction, CrumbLink, Facts, PurchasesCrumb, StatusBadge } from '../../../../../components/purchases/common'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useAccountOptions } from '../../../../../lib/ledger'
import { useSave } from '../../../../../lib/mutation'
import { purKeys, usePurchaseDoc, usePurchaseList, type Deposit } from '../../../../../lib/purchases'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/deposits/$depositId')({ component: DepositPage })

function DepositPage() {
  const { businessId, depositId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const accounts = useAccountOptions(businessId)
  const q = usePurchaseDoc<Deposit>(businessId, 'purchase-deposits', depositId)
  const d = q.data
  const crumb = (
    <PurchasesCrumb
      items={[
        <CrumbLink key="d" to="/b/$businessId/purchases/deposits" businessId={businessId} label={t('nav.purchases.deposits')} />,
        <span key="n" className="flex items-center gap-2">
          {d?.number ?? '…'}
          {d && <StatusBadge status={d.status} />}
        </span>,
      ]}
    />
  )
  const remove = useSave({
    mutationFn: (appId: string) => api.delete(biz(businessId, `/purchase-deposit-applications/${appId}`)),
    optimistic: {
      queryKey: () => purKeys.doc(businessId, 'purchase-deposits', depositId),
      update: (old, appId) => (old ? { ...(old as Deposit), applications: ((old as Deposit).applications ?? []).filter((a) => a.id !== appId) } : old),
    },
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'purchases.deposit.unapplied',
  })
  if (!d) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent>{q.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  const live = d.status !== 'void'
  const acc = d.account_id ? accounts.byId.get(d.account_id) : undefined
  const canEdit = can(grants, 'purchases', 'edit')
  return (
    <>
      <TopBar
        title={crumb}
        actions={
          <>
            {live && can(grants, 'purchases', 'delete') && !d.payment_id && !d.return_id && (
              <ConfirmAction
                businessId={businessId}
                variant="ghost"
                confirmVariant="danger"
                label={t('purchases.void')}
                title={t('purchases.deposit.void.title', { number: d.number })}
                body={t('purchases.deposit.void.body')}
                path={`/purchase-deposits/${d.id}/void`}
                success="purchases.voided"
              />
            )}
            {live && canEdit && toCents(d.remaining) ? <ApplyButton businessId={businessId} deposit={d} /> : null}
          </>
        }
      />
      <PageContent>
        <Facts
          items={[
            [t('purchases.f.supplier'), d.supplier_name],
            [t('purchases.f.date'), formatDate(d.date, locale)],
            [t('purchases.pay.from'), acc ? `${acc.code} ${acc.name}` : '–'],
            [t('purchases.f.reference'), d.reference || '–'],
            [t('purchases.deposit.amount'), <Amount key="a" value={d.amount} />],
            [t('purchases.deposit.applied'), <Amount key="b" value={d.applied} />],
            [t('purchases.col.remaining'), <Amount key="c" value={d.remaining} className="font-medium" />],
          ]}
        />
        {(d.payment_id || d.return_id) && (
          <p className="text-[13px] text-ink-dim">
            {d.payment_id ? (
              <Link to="/b/$businessId/purchases/payments/$paymentId" params={{ businessId, paymentId: d.payment_id }} className="underline">
                {t('purchases.deposit.fromPayment')}
              </Link>
            ) : d.return_id ? (
              <Link to="/b/$businessId/purchases/returns/$returnId" params={{ businessId, returnId: d.return_id }} className="underline">
                {t('purchases.deposit.fromReturn')}
              </Link>
            ) : null}
          </p>
        )}
        <Card title={t('purchases.deposit.applications')}>
          {(d.applications ?? []).length === 0 ? (
            <EmptyState title={t('purchases.deposit.noApplications')} description={t('purchases.deposit.noApplicationsBody')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH className="w-32">{t('purchases.col.date')}</TH>
                  <TH>{t('purchases.col.bill')}</TH>
                  <TH align="right" className="w-40">
                    {t('purchases.col.amount')}
                  </TH>
                  <TH className="w-28" />
                </tr>
              </THead>
              <TBody>
                {(d.applications ?? []).map((a) => (
                  <TR key={a.id}>
                    <TD muted className="text-[13px]">
                      {formatDate(a.date, locale)}
                    </TD>
                    <TD mono>
                      <Link to="/b/$businessId/purchases/bills/$billId" params={{ businessId, billId: a.bill_id }} className="hover:underline">
                        {a.bill_number}
                      </Link>
                    </TD>
                    <TD align="right" mono>
                      <Amount value={a.amount} symbol={false} />
                    </TD>
                    <TD align="right">{live && canEdit && <Button variant="ghost" size="sm" label={t('purchases.deposit.unapply')} loading={remove.isPending} onClick={() => remove.mutate(a.id)} />}</TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </Card>
        {d.memo && <p className="text-[13px] whitespace-pre-wrap text-ink-dim">{d.memo}</p>}
      </PageContent>
    </>
  )
}

/** Apply what is left of a down payment to one of the supplier's open bills. */
function ApplyButton({ businessId, deposit }: { businessId: string; deposit: Deposit }) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const bills = usePurchaseList(businessId, 'purchase-bills', { supplier_id: deposit.supplier_id, unpaid: true }, open)
  const [billId, setBillId] = useState('')
  const [date, setDate] = useState(today())
  const [amount, setAmount] = useState('')
  const pick = (id: string) => {
    setBillId(id)
    const b = bills.data?.find((x) => x.id === id)
    const bal = toCents(b?.balance ?? '0') ?? 0n
    const rem = toCents(deposit.remaining) ?? 0n
    setAmount(bal < rem ? (b?.balance ?? '') : deposit.remaining)
  }
  const apply = useSave({
    mutationFn: (_: void, ctx) => api.post<Deposit>(biz(businessId, `/purchase-deposits/${deposit.id}/apply`), { bill_id: billId, date, amount }, ctx),
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'purchases.deposit.appliedToast',
    onSuccess: () => setOpen(false),
  })
  const fe = apply.fieldErrors
  return (
    <>
      <Button size="sm" label={t('purchases.deposit.apply')} onClick={() => (apply.reset(), setOpen(true))} />
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        title={t('purchases.deposit.apply.title')}
        description={t('purchases.deposit.apply.desc', { amount: formatIDR(deposit.remaining) })}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setOpen(false)} />
            <Button label={t('purchases.deposit.apply')} loading={apply.isPending} disabled={!billId || !toCents(amount)} onClick={() => apply.mutate()} />
          </>
        }
      >
        {bills.isPending ? (
          <PageSpinner />
        ) : (bills.data ?? []).length === 0 ? (
          <p className="text-[13px] text-ink-dim">{t('purchases.alloc.none')}</p>
        ) : (
          <Select
            label={t('purchases.col.bill')}
            value={billId}
            onChange={pick}
            placeholder={t('purchases.deposit.pickBill')}
            options={(bills.data ?? []).map((b) => ({ value: b.id, label: `${b.number}${b.reference ? ` · ${b.reference}` : ''}`, hint: b.balance ? formatIDR(b.balance, { symbol: false }) : undefined }))}
            error={fe.bill_id}
          />
        )}
        <div className="flex gap-3">
          <DateInput className="w-[180px]" label={t('purchases.f.date')} value={date} min={deposit.date.slice(0, 10)} onChange={setDate} error={fe.date} />
          <MoneyInput className="flex-1" label={t('purchases.col.amount')} value={amount} onChange={setAmount} error={fe.amount} />
        </div>
        {apply.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(apply.error, t)}</Notice> : null}
      </Dialog>
    </>
  )
}
