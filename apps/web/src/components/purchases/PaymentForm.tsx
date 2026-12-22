import { useNavigate } from '@tanstack/react-router'
import { Fragment, useEffect, useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Card, Checkbox, DateInput, EmptyState, MoneyInput, PageContent, PageSpinner, Select, Table, TBody, TD, TH, THead, TR, TextField, Textarea, TopBar, TotalRow, toCents } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { splitIds } from '../../lib/bulk'
import { today } from '../../lib/dates'
import { useSave } from '../../lib/mutation'
import { useUnsaved } from '../../lib/unsaved'
import { allocationSummary, autoAllocate, isGiro, isOverdue, PAYMENT_METHODS, purKeys, sumMoney, usePurchaseList, type Payment, type PaymentMethod } from '../../lib/purchases'
import { Notice } from '../AuthLayout'
import { CrumbLink, PurchasesCrumb, SupplierPicker, usePayFromOptions } from './common'
import { errorMessage } from '../../lib/errors'
import { NO_PPH, PphFields, pphOf, pphPayload, usePphTaxes, type PphDraft } from './PphFields'
import { SaveButton } from '../SaveButton'

interface AllocDraft {
  on: boolean
  amount: string
  discount: string
  pph?: PphDraft
}

/**
 * Pay a supplier: one payment over several open bills. What is not allocated
 * becomes a supplier down payment. Giro and cheques carry their number and
 * due date and are cleared later. PPh withheld now settles the bill too, on
 * top of the cash.
 */
export function PaymentForm({ businessId, supplierId, billIds }: { businessId: string; supplierId?: string; /** Bills to start with: "id,id" */ billIds?: string }) {
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const pph = usePphTaxes(businessId)
  const payFrom = usePayFromOptions(businessId)
  const [supplier, setSupplier] = useState<string | null>(supplierId ?? null)
  const [date, setDate] = useState(today())
  const [accountId, setAccountId] = useState('')
  const [method, setMethod] = useState<PaymentMethod>('bank_transfer')
  const [giroNumber, setGiroNumber] = useState('')
  const [giroDue, setGiroDue] = useState('')
  const [amount, setAmount] = useState('')
  const [charges, setCharges] = useState('')
  const [reference, setReference] = useState('')
  const [memo, setMemo] = useState('')
  const [alloc, setAlloc] = useState<Record<string, AllocDraft>>({})
  const unsaved = useUnsaved([supplier, date, accountId, method, giroNumber, giroDue, amount, charges, reference, memo, alloc])
  const bills = usePurchaseList(businessId, 'purchase-bills', { supplier_id: supplier ?? undefined, unpaid: true }, Boolean(supplier))
  const rows = useMemo(() => [...(bills.data ?? [])].sort((a, b) => (a.due_date ?? '').localeCompare(b.due_date ?? '')), [bills.data])
  const account = accountId || payFrom.options[0]?.value || ''

  // Preselect the bills we came from, paying their balance.
  useEffect(() => {
    const ids = splitIds(billIds)
    const from = (bills.data ?? []).filter((r) => ids.includes(r.id))
    if (from.length === 0) return
    setAlloc((a) => ({ ...Object.fromEntries(from.map((b) => [b.id, { on: true, amount: b.balance ?? b.total, discount: '' }])), ...a }))
    setAmount((v) => v || sumMoney(from.map((b) => b.balance ?? b.total)))
  }, [billIds, bills.data])

  const chosen = rows.filter((r) => alloc[r.id]?.on).map((r) => ({ bill_id: r.id, amount: alloc[r.id]?.amount || '0', discount: alloc[r.id]?.discount || '0', withholdings: pphPayload(alloc[r.id]?.pph) }))
  const withheld = sumMoney(rows.filter((r) => alloc[r.id]?.on).map((r) => pphOf(alloc[r.id]?.pph, pph.byId)))
  const sum = allocationSummary(amount || '0', chosen)
  const unalloc = toCents(sum.unallocated) ?? 0n

  const spread = () => {
    const r = autoAllocate(
      amount || '0',
      rows.map((x) => ({ bill_id: x.id, number: x.number, due_date: x.due_date, balance: sumMoney([x.balance ?? x.total, `-${pphOf(alloc[x.id]?.pph, pph.byId)}`]) })),
    )
    setAlloc(Object.fromEntries(r.allocations.map((a) => [a.bill_id, { on: true, amount: a.amount, discount: '', pph: alloc[a.bill_id]?.pph }])))
  }
  const toggle = (id: string, on: boolean, balance: string) => setAlloc((a) => ({ ...a, [id]: { on, amount: on ? a[id]?.amount || balance : '', discount: on ? (a[id]?.discount ?? '') : '' } }))
  const setRow = (id: string, p: Partial<AllocDraft>) => setAlloc((a) => ({ ...a, [id]: { on: true, amount: '', discount: '', ...a[id], ...p } }))

  // The cash for the bill drops by the PPh, and so does the payment while it
  // is exactly what is allocated.
  const setPph = (id: string, next: PphDraft, balance: string) => {
    const amt = sumMoney([balance, `-${pphOf(next, pph.byId)}`])
    if (toCents(amount) === toCents(sum.allocated)) setAmount(sumMoney([sum.allocated, `-${alloc[id]?.amount || '0'}`, amt]))
    setRow(id, { pph: next, amount: amt, discount: '' })
  }

  const save = useSave<void, Payment>({
    mutationFn: (_: void, ctx) =>
      api.post<Payment>(
        biz(businessId, '/purchase-payments'),
        {
          date,
          supplier_id: supplier,
          account_id: account,
          method,
          giro_number: isGiro(method) ? giroNumber : '',
          giro_due_date: isGiro(method) && giroDue ? giroDue : null,
          amount: amount || '0',
          bank_charges: charges || '0',
          reference,
          memo,
          allocations: chosen,
        },
        ctx,
      ),
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'purchases.pay.recorded',
    onSuccess: (p) => {
      unsaved.markSaved()
      void navigate({ to: '/b/$businessId/purchases/payments/$paymentId', params: { businessId, paymentId: p.id } })
    },
  })
  const fe = save.fieldErrors

  return (
    <>
      {unsaved.dialog}
      <TopBar
        title={<PurchasesCrumb items={[<CrumbLink key="p" to="/b/$businessId/purchases/payments" businessId={businessId} label={t('nav.purchases.payments')} />, t('purchases.payment.new')]} />}
        actions={
          <>
            <Button variant="ghost" size="sm" label={t('common.cancel')} onClick={() => window.history.back()} />
            <SaveButton size="sm" label={t('purchases.payment.save')} loading={save.isPending} disabled={!supplier || !account || unalloc < 0n} onClick={() => save.mutate()} />
          </>
        }
      />
      <PageContent>
        <div className="flex gap-8 max-[1180px]:flex-col">
          <div className="flex min-w-0 grow flex-col gap-6">
            <div className="flex flex-wrap gap-4">
              <SupplierPicker canCreate={false} businessId={businessId} className="min-w-[240px] flex-[2]" value={supplier} onChange={(v) => (setSupplier(v), setAlloc({}))} error={fe.supplier_id} />
              <DateInput className="w-[160px]" label={t('purchases.f.date')} value={date} onChange={setDate} error={fe.date} />
              <Select className="min-w-[200px] flex-1" label={t('purchases.pay.from')} value={account} onChange={setAccountId} options={payFrom.options} error={fe.account_id} />
            </div>
            <div className="flex flex-wrap gap-4">
              <Select className="w-[200px]" label={t('purchases.pay.method')} value={method} onChange={(v) => setMethod(v as PaymentMethod)} options={PAYMENT_METHODS.map((m) => ({ value: m, label: t(`purchases.method.${m}`) }))} />
              {isGiro(method) && (
                <>
                  <TextField fieldClassName="w-[200px]" label={t('purchases.pay.giroNumber')} value={giroNumber} onChange={(e) => setGiroNumber(e.target.value)} error={fe.giro_number} />
                  <DateInput className="w-[160px]" label={t('purchases.pay.giroDue')} value={giroDue} onChange={setGiroDue} error={fe.giro_due_date} />
                </>
              )}
              <TextField fieldClassName="min-w-[180px] flex-1" label={t('purchases.f.reference')} value={reference} onChange={(e) => setReference(e.target.value)} />
            </div>
            <Card
              title={t('purchases.alloc.title')}
              meta={rows.length > 0 ? <Button variant="ghost" size="sm" label={t('purchases.alloc.auto')} onClick={spread} disabled={!toCents(amount)} /> : undefined}
            >
              {!supplier ? (
                <EmptyState title={t('purchases.alloc.pickSupplier')} />
              ) : bills.isPending ? (
                <PageSpinner />
              ) : bills.error ? (
                <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
              ) : rows.length === 0 ? (
                <EmptyState title={t('purchases.alloc.none')} description={t('purchases.alloc.noneBody')} />
              ) : (
                <Table className="min-w-[680px] table-fixed">
                  <THead>
                    <tr>
                      <TH className="w-10" />
                      <TH>{t('purchases.col.number')}</TH>
                      <TH className="w-28">{t('purchases.col.due')}</TH>
                      <TH align="right" className="w-32">
                        {t('purchases.col.balance')}
                      </TH>
                      <TH align="right" className="w-36">
                        {t('purchases.alloc.pay')}
                      </TH>
                      <TH align="right" className="w-32">
                        {t('purchases.alloc.discount')}
                      </TH>
                    </tr>
                  </THead>
                  <TBody>
                    {rows.map((r) => {
                      const a = alloc[r.id]
                      const idx = chosen.findIndex((c) => c.bill_id === r.id)
                      const err = idx >= 0 ? (fe[`allocations.${idx}.amount`] ?? fe[`allocations.${idx}.bill_id`] ?? fe[`allocations.${idx}.discount`]) : undefined
                      const bal = r.balance ?? r.total
                      return (
                        <Fragment key={r.id}>
                          <TR>
                            <TD>
                              <Checkbox checked={Boolean(a?.on)} onChange={(v) => toggle(r.id, v, bal)} />
                            </TD>
                            <TD>
                              <span className="font-mono text-[13px] text-ink">{r.number}</span>
                              {r.reference && <span className="ml-2 text-[12px] text-ink-faint">{r.reference}</span>}
                              {err && <span className="block text-[12px] text-negative">{err}</span>}
                            </TD>
                            <TD className={isOverdue(r, today()) ? 'text-[13px] text-negative' : 'text-[13px] text-ink-dim'}>{r.due_date ? formatDate(r.due_date, locale) : '–'}</TD>
                            <TD align="right" mono>
                              <Amount value={bal} symbol={false} />
                            </TD>
                            <TD align="right">
                              <MoneyInput bare aria-label={t('purchases.alloc.pay')} value={a?.amount ?? ''} onChange={(v) => setRow(r.id, { amount: v, on: v !== '' || Boolean(a?.discount) })} />
                            </TD>
                            <TD align="right">
                              <MoneyInput bare aria-label={t('purchases.alloc.discount')} value={a?.discount ?? ''} onChange={(v) => setRow(r.id, { discount: v })} />
                            </TD>
                          </TR>
                          {a?.on && pph.list.length > 0 && (
                            <TR>
                              <TD />
                              <TD colSpan={5} className="py-3">
                                <PphFields
                                  taxes={pph.list}
                                  value={a.pph ?? NO_PPH}
                                  defaultBase={toCents(r.dpp ?? '') ? (r.dpp ?? '') : ''}
                                  onChange={(v) => setPph(r.id, v, bal)}
                                  taxError={fe[`allocations.${idx}.withholdings.0.tax_id`]}
                                  baseError={fe[`allocations.${idx}.withholdings.0.base`]}
                                />
                              </TD>
                            </TR>
                          )}
                        </Fragment>
                      )
                    })}
                  </TBody>
                </Table>
              )}
            </Card>
            <Textarea label={t('purchases.f.memo')} value={memo} onChange={(e) => setMemo(e.target.value)} rows={2} />
          </div>
          <div className="flex w-[340px] shrink-0 flex-col gap-4 max-[1180px]:w-full">
            <div className="flex flex-col gap-4 rounded-lg border border-border p-5">
              <MoneyInput label={t('purchases.pay.amount')} value={amount} onChange={setAmount} error={fe.amount} />
              <MoneyInput label={t('purchases.pay.charges')} value={charges} onChange={setCharges} error={fe.bank_charges} helper={t('purchases.pay.chargesHelp')} />
            </div>
            <div className="flex flex-col gap-[10px] rounded-lg bg-canvas p-5">
              <TotalRow label={t('purchases.alloc.allocated')} value={<Amount value={sum.allocated} symbol={false} />} />
              {toCents(sum.discount) ? <TotalRow label={t('purchases.alloc.discountTotal')} value={<Amount value={sum.discount} symbol={false} />} /> : null}
              {toCents(withheld) ? <TotalRow label={t('purchases.alloc.pphTotal')} value={<Amount value={withheld} symbol={false} />} /> : null}
              <TotalRow label={t('purchases.alloc.unallocated')} value={<Amount value={sum.unallocated} symbol={false} colorNegative />} />
              <TotalRow emphasis label={t('purchases.pay.outOfBank')} value={<Amount value={sumMoney([amount, charges])} />} />
              {unalloc > 0n && <p className="text-[12px] text-ink-dim">{t('purchases.alloc.becomesDeposit')}</p>}
              {unalloc < 0n && <p className="text-[12px] text-negative">{t('purchases.alloc.tooMuch')}</p>}
            </div>
            {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
          </div>
        </div>
      </PageContent>
    </>
  )
}
