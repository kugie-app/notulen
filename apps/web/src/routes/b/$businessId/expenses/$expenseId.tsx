import { useState, type ReactNode } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import {
  Amount,
  Badge,
  Button,
  buttonClasses,
  Card,
  Combobox,
  DateInput,
  Dialog,
  EmptyState,
  formatIDR,
  MoneyInput,
  PageContent,
  PageSpinner,
  Table,
  TBody,
  TD,
  TextField,
  TH,
  THead,
  TopBar,
  TotalRow,
  toCents,
  TR,
} from '@notulen/ui'
import { ExpensesCrumb } from '../../../../components/expenses/ExpenseEditor'
import { ReceiptUploads } from '../../../../components/expenses/ExpenseFields'
import { ExpenseStatusBadge } from '../../../../components/expenses/ExpenseTabs'
import { api, biz } from '../../../../lib/api'
import { useContactOptions } from '../../../../lib/contacts'
import { today } from '../../../../lib/dates'
import { expenseKeys, outstanding, useExpense, useExpenseAttachments, type Expense, type ExpensePayment, type ExpenseWithholding } from '../../../../lib/expenses'
import { can } from '../../../../lib/grants'
import { accountName, useAccountOptions } from '../../../../lib/ledger'
import { useSave } from '../../../../lib/mutation'
import { useBusiness } from '../../../../lib/queries'
import { useReimbursementOptions } from '../../../../lib/reimbursements'
import { formatRate, useTaxOptions } from '../../../../lib/tax'
import type { AccountRow } from '../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/expenses/$expenseId')({ component: ExpensePage })

const cashBank = (a: AccountRow) => a.category === 'cash_bank' || a.category === 'credit_card'

function ExpensePage() {
  const { businessId, expenseId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const q = useExpense(businessId, expenseId)
  const grants = useBusiness(businessId).data?.grants
  const accounts = useAccountOptions(businessId)
  const contacts = useContactOptions(businessId)
  const taxes = useTaxOptions(businessId)
  const attachments = useExpenseAttachments(businessId, expenseId)
  const departments = useReimbursementOptions(businessId, can(grants, 'reimbursements')).data?.departments
  const [open, setOpen] = useState<null | 'pay' | 'void'>(null)
  const [slip, setSlip] = useState<ExpenseWithholding | null>(null)
  const [voidPay, setVoidPay] = useState<ExpensePayment | null>(null)
  const e = q.data
  const acct = (id: string | null) => {
    const a = id ? accounts.byId.get(id) : undefined
    return a ? `${a.code} ${accountName(a, locale)}` : '—'
  }
  const invalidate = () => [expenseKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'actions']]
  const voidExpense = useSave({
    mutationFn: () => api.post(biz(businessId, `/expenses/${expenseId}/void`)),
    invalidate,
    success: 'expenses.voided',
    onSuccess: () => setOpen(null),
  })
  const voidPayment = useSave({
    mutationFn: (id: string) => api.post(biz(businessId, `/expense-payments/${id}/void`)),
    invalidate,
    success: 'expenses.payments.voided',
    onSuccess: () => setVoidPay(null),
  })

  if (q.isPending) return <PageSpinner />
  if (q.error || !e)
    return (
      <>
        <TopBar title={<ExpensesCrumb businessId={businessId} items={['…']} />} />
        <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
      </>
    )

  const isVoid = e.status === 'void'
  const owed = outstanding(e)
  const hasOwed = (toCents(owed) ?? 0n) > 0n
  const livePayments = (e.payments ?? []).filter((p) => !p.voided_at)
  const canEdit = can(grants, 'expenses', 'edit') && !isVoid
  const contact = e.contact_id ? contacts.byId.get(e.contact_id) : undefined
  const facts: Array<[string, ReactNode]> = [
    [t('expenses.f.payee'), contact?.name ?? (e.contact_id ? '…' : t('expenses.noPayee'))],
    [t('expenses.f.date'), formatDate(e.date, locale, 'long')],
    e.pay_later ? [t('expenses.f.dueDate'), e.due_date ? formatDate(e.due_date, locale, 'long') : '—'] : [t('expenses.detail.paidFrom'), acct(e.pay_from_account_id)],
  ]
  if (!e.pay_later && e.payment_method) facts.push([t('expenses.f.method'), t(`expenses.method.${e.payment_method}`)])
  const department = departments?.find((d) => d.id === e.department_id)
  if (department) facts.push([t('budgets.department'), department.name])

  return (
    <>
      <TopBar
        title={<ExpensesCrumb businessId={businessId} items={[<span key="n" className="font-mono">{e.number}</span>]} />}
        actions={
          <div className="flex flex-wrap justify-end gap-2">
            {canEdit && can(grants, 'expenses', 'delete') && livePayments.length === 0 && (
              <Button variant="ghost" size="sm" className="!text-negative" label={t('expenses.void')} onClick={() => setOpen('void')} />
            )}
            {can(grants, 'expenses', 'create') && (
              <Link to="/b/$businessId/expenses/new" params={{ businessId }} search={{ copy: expenseId }} className={buttonClasses({ size: 'sm', variant: 'ghost' })}>
                {t('form.duplicate')}
              </Link>
            )}
            {canEdit && livePayments.length === 0 && (
              <Link to="/b/$businessId/expenses/$expenseId/edit" params={{ businessId, expenseId }} className={buttonClasses({ size: 'sm', variant: e.pay_later && hasOwed ? 'secondary' : 'primary' })}>
                {t('common.edit')}
              </Link>
            )}
            {canEdit && e.pay_later && hasOwed && <Button size="sm" label={t('expenses.pay.title')} onClick={() => setOpen('pay')} />}
          </div>
        }
      />
      <PageContent>
        <div className="flex flex-col gap-8 xl:flex-row">
          <div className="flex min-w-0 flex-1 flex-col gap-6">
            <div className="flex flex-wrap items-center gap-3">
              <h1 className="font-mono text-[22px] leading-7 font-semibold tracking-[-0.02em] text-ink">{e.number}</h1>
              <ExpenseStatusBadge status={e.status} dueDate={e.due_date} />
              {e.recurring_id && <Badge tone="neutral">{t('expenses.detail.recurring')}</Badge>}
            </div>
            <dl className="flex flex-wrap gap-x-10 gap-y-3">
              {facts.map(([k, v]) => (
                <div key={k} className="flex flex-col gap-0.5">
                  <dt className="text-[12px] text-ink-faint">{k}</dt>
                  <dd className="text-[14px] text-ink">{v}</dd>
                </div>
              ))}
            </dl>
            {e.memo && <p className="text-[14px] text-ink-dim">{e.memo}</p>}
            <div className="overflow-x-auto rounded-[10px] border border-border">
              <Table className="min-w-[640px]">
                <THead>
                  <tr>
                    <TH>{t('expenses.line.account')}</TH>
                    <TH>{t('expenses.line.description')}</TH>
                    <TH>{t('expenses.line.vat')}</TH>
                    <TH align="right" className="w-40">
                      {t('expenses.line.amount')}
                    </TH>
                  </tr>
                </THead>
                <TBody>
                  {(e.lines ?? []).map((l) => (
                    <TR key={l.id}>
                      <TD className="text-[13px]">{acct(l.account_id)}</TD>
                      <TD muted className="text-[13px]">
                        {l.description}
                      </TD>
                      <TD muted className="text-[13px]">
                        {(l.tax_ids ?? [])
                          .map((id) => taxes.byId.get(id))
                          .filter((x) => x && !x.is_withholding)
                          .map((x) => x?.name)
                          .join(', ') || '—'}
                      </TD>
                      <TD align="right" mono>
                        <Amount value={l.amount} symbol={false} />
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
            {(e.withholdings ?? []).length > 0 && (
              <Card title={t('expenses.wh.title')} className="overflow-x-auto">
                <Table className="min-w-[640px]">
                  <THead>
                    <tr>
                      <TH>{t('expenses.wh.object')}</TH>
                      <TH align="right">{t('expenses.wh.base')}</TH>
                      <TH align="right">{t('expenses.wh.rate')}</TH>
                      <TH align="right">{t('expenses.wh.amount')}</TH>
                      <TH>{t('expenses.wh.slipNumber')}</TH>
                      <TH />
                    </tr>
                  </THead>
                  <TBody>
                    {(e.withholdings ?? []).map((w) => (
                      <TR key={w.id}>
                        <TD className="text-[13px]">
                          <span className="font-mono text-[12px] text-ink-faint">{w.object_code}</span> {w.object_name || w.kind}
                        </TD>
                        <TD align="right" mono>
                          <Amount value={w.base} symbol={false} />
                        </TD>
                        <TD align="right" mono muted>
                          {formatRate(w.rate, locale)}
                        </TD>
                        <TD align="right" mono>
                          <Amount value={w.amount} symbol={false} />
                        </TD>
                        <TD muted className="text-[13px]">
                          {w.slip_number ? `${w.slip_number}${w.slip_date ? ` · ${formatDate(w.slip_date, locale, 'short')}` : ''}` : '—'}
                        </TD>
                        <TD align="right">{canEdit && <Button variant="ghost" size="sm" label={t('expenses.wh.edit')} onClick={() => setSlip(w)} />}</TD>
                      </TR>
                    ))}
                  </TBody>
                </Table>
              </Card>
            )}
            {e.pay_later && (
              <Card title={t('expenses.payments')} meta={hasOwed && !isVoid ? t('expenses.pay.outstanding', { amount: formatIDR(owed) }) : ''}>
                {(e.payments ?? []).length === 0 ? (
                  <p className="px-5 pb-4 text-[13px] text-ink-faint">{t('expenses.payments.empty')}</p>
                ) : (
                  <Table>
                    <TBody>
                      {(e.payments ?? []).map((p) => (
                        <TR key={p.id} className={p.voided_at ? 'opacity-50' : undefined}>
                          <TD mono muted className="w-32">
                            {p.number}
                          </TD>
                          <TD muted className="w-28 text-[13px]">
                            {formatDate(p.date, locale, 'short')}
                          </TD>
                          <TD className="text-[13px]">
                            {acct(p.account_id)}
                            {p.memo && <span className="block text-[12px] text-ink-faint">{p.memo}</span>}
                          </TD>
                          <TD align="right" mono className={p.voided_at ? 'line-through' : undefined}>
                            <Amount value={p.amount} symbol={false} />
                          </TD>
                          <TD align="right" className="w-44">
                            {p.voided_at ? (
                              <Badge tone="faint">{t('expenses.payments.voidedTag')}</Badge>
                            ) : (
                              can(grants, 'expenses', 'delete') && <Button variant="ghost" size="sm" label={t('expenses.payments.void')} onClick={() => setVoidPay(p)} />
                            )}
                          </TD>
                        </TR>
                      ))}
                    </TBody>
                  </Table>
                )}
              </Card>
            )}
          </div>
          <div className="flex w-full shrink-0 flex-col gap-4 xl:w-[340px]">
            <ExpenseSummary e={e} />
            <ReceiptUploads
              businessId={businessId}
              entityId={expenseId}
              existing={attachments.data ?? []}
              added={[]}
              readOnly={!canEdit}
              onAdd={() => void attachments.refetch()}
              onRemove={(a) => void api.delete(biz(businessId, `/attachments/${a.id}`)).then(() => attachments.refetch(), () => undefined)}
            />
          </div>
        </div>
      </PageContent>
      {open === 'pay' && <PayDialog businessId={businessId} expense={e} onClose={() => setOpen(null)} />}
      <Dialog
        open={open === 'void'}
        onClose={() => setOpen(null)}
        size="sm"
        title={t('expenses.void.title')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setOpen(null)} />
            <Button variant="danger" label={t('expenses.void')} loading={voidExpense.isPending} onClick={() => voidExpense.mutate()} />
          </>
        }
      >
        <p className="text-[14px] text-ink-dim">{t('expenses.void.body')}</p>
      </Dialog>
      <Dialog
        open={voidPay !== null}
        onClose={() => setVoidPay(null)}
        size="sm"
        title={t('expenses.payments.void')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setVoidPay(null)} />
            <Button variant="danger" label={t('expenses.payments.void')} loading={voidPayment.isPending} onClick={() => voidPay && voidPayment.mutate(voidPay.id)} />
          </>
        }
      >
        <p className="text-[14px] text-ink-dim">{t('expenses.payments.void.body')}</p>
      </Dialog>
      {slip && <SlipDialog businessId={businessId} withholding={slip} onClose={() => setSlip(null)} />}
    </>
  )
}

function ExpenseSummary({ e }: { e: Expense }) {
  const t = useT()
  const nz = (v: string) => (toCents(v) ?? 0n) !== 0n
  return (
    <div className="flex flex-col gap-2.5 rounded-[12px] bg-canvas p-5">
      <TotalRow label={t('expenses.totals.subtotal')} value={formatIDR(e.subtotal)} />
      {nz(e.ppn) && (
        <>
          <TotalRow label={t('expenses.totals.dpp')} value={formatIDR(e.dpp)} />
          <TotalRow label={t('expenses.totals.ppn')} value={formatIDR(e.ppn)} />
        </>
      )}
      <TotalRow label={t('expenses.totals.total')} value={formatIDR(e.total)} emphasis />
      {nz(e.withholding) && (
        <>
          <TotalRow label={t('expenses.totals.withholding')} value={`−${formatIDR(e.withholding)}`} />
          <TotalRow label={t('expenses.totals.due')} value={formatIDR(e.amount_due)} />
        </>
      )}
      {e.pay_later && e.status !== 'void' && <TotalRow label={t('expenses.col.balance')} value={formatIDR(outstanding(e))} />}
    </div>
  )
}

function PayDialog({ businessId, expense, onClose }: { businessId: string; expense: Expense; onClose: () => void }) {
  const t = useT()
  const cash = useAccountOptions(businessId, cashBank)
  const [form, setForm] = useState({ date: today(), account_id: null as string | null, amount: outstanding(expense), memo: '' })
  const save = useSave({
    mutationFn: () => api.post(biz(businessId, `/expenses/${expense.id}/payments`), { ...form, amount: form.amount || '0' }),
    invalidate: () => [expenseKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'actions']],
    success: 'expenses.pay.saved',
    onSuccess: onClose,
  })
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('expenses.pay.title')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('expenses.pay.submit')} loading={save.isPending} disabled={!form.account_id} onClick={() => save.mutate()} />
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Combobox label={t('expenses.pay.account')} value={form.account_id} onChange={(v) => setForm((f) => ({ ...f, account_id: v }))} options={cash.options} placeholder={t('expenses.f.payFrom.placeholder')} error={save.fieldErrors.account_id} />
        <div className="flex gap-3">
          <DateInput className="min-w-0 flex-1" label={t('expenses.pay.date')} value={form.date} min={expense.date.slice(0, 10)} onChange={(v) => setForm((f) => ({ ...f, date: v }))} error={save.fieldErrors.date} />
          <MoneyInput className="min-w-0 flex-1" label={t('expenses.pay.amount')} value={form.amount} onChange={(v) => setForm((f) => ({ ...f, amount: v }))} error={save.fieldErrors.amount} />
        </div>
        <TextField label={t('expenses.pay.memo')} value={form.memo} onChange={(ev) => setForm((f) => ({ ...f, memo: ev.target.value }))} />
      </div>
    </Dialog>
  )
}

function SlipDialog({ businessId, withholding, onClose }: { businessId: string; withholding: ExpenseWithholding; onClose: () => void }) {
  const t = useT()
  const [form, setForm] = useState({ slip_number: withholding.slip_number, slip_date: (withholding.slip_date ?? '').slice(0, 10) })
  const save = useSave({
    mutationFn: () => api.put(biz(businessId, `/expense-withholdings/${withholding.id}/slip`), form),
    invalidate: () => [expenseKeys.all(businessId)],
    success: 'expenses.wh.saved',
    onSuccess: onClose,
  })
  return (
    <Dialog
      open
      onClose={onClose}
      size="sm"
      title={t('expenses.wh.edit')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate()} />
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <TextField label={t('expenses.wh.slipNumber')} value={form.slip_number} onChange={(ev) => setForm((f) => ({ ...f, slip_number: ev.target.value }))} error={save.fieldErrors.slip_number} />
        <DateInput label={t('expenses.wh.slipDate')} value={form.slip_date} onChange={(v) => setForm((f) => ({ ...f, slip_date: v }))} error={save.fieldErrors.slip_date} />
      </div>
    </Dialog>
  )
}
