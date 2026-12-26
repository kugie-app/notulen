import { useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Breadcrumb, Button, buttonClasses, Card, Combobox, Dialog, EmptyState, formatIDR, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR, toCents } from '@notulen/ui'
import { DecideBar } from '../../../../components/reimbursements/Decide'
import { DuplicateNote, ReceiptStrip, ReceiptViewer, someone, StatusBadge, Timeline } from '../../../../components/reimbursements/Shared'
import { BudgetImpact } from '../../../../components/budgets/Impact'
import { api, biz } from '../../../../lib/api'
import { requestsChanged } from '../../../../lib/approvals'
import { onlyReimbursements } from '../../../../lib/grants'
import { useKeys } from '../../../../lib/keys'
import { useAccountOptions } from '../../../../lib/ledger'
import { useSave } from '../../../../lib/mutation'
import { useBusiness, useMe } from '../../../../lib/queries'
import { postable, rmbKeys, useReimbursement, type Reimbursement } from '../../../../lib/reimbursements'

export const Route = createFileRoute('/b/$businessId/reimbursements/$reimbursementId')({
  validateSearch: (s: Record<string, unknown>): { sent?: boolean } => ({ sent: s.sent === true || undefined }),
  component: Detail,
})

function Detail() {
  const { businessId, reimbursementId } = Route.useParams()
  const { sent } = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const own = onlyReimbursements(useBusiness(businessId).data?.grants)
  const me = useMe().data?.user.id
  const q = useReimbursement(businessId, reimbursementId)
  const [viewing, setViewing] = useState<number | null>(null)
  const [voiding, setVoiding] = useState(false)
  const r = q.data

  const change = useSave({
    mutationFn: (path: 'withdraw' | 'undo', ctx) => api.post<Reimbursement>(biz(businessId, `/reimbursements/${reimbursementId}/${path}`), undefined, { idempotencyKey: ctx.idempotencyKey }),
    invalidate: () => requestsChanged(businessId),
    success: (_d, path) => t(path === 'withdraw' ? 'rmb.detail.withdrawn' : 'rmb.detail.undone'),
    onSuccess: (_d, path) => {
      if (path === 'withdraw') void navigate({ to: '/b/$businessId/reimbursements/edit', params: { businessId }, search: { id: reimbursementId } })
    },
  })
  const voidPayment = useSave({
    mutationFn: (id: string, ctx) => api.post(biz(businessId, `/reimbursement-payments/${id}/void`), undefined, { idempotencyKey: ctx.idempotencyKey }),
    invalidate: () => requestsChanged(businessId),
    success: 'rmb.detail.voided',
    onSuccess: () => setVoiding(false),
  })
  const pay = () => void navigate({ to: '/b/$businessId/reimbursements', params: { businessId }, search: { tab: 'approved', pay: reimbursementId } })
  useKeys({ b: r?.can.pay ? pay : undefined, ' ': r?.receipts ? () => setViewing(r.lines.findIndex((l) => l.attachment_id)) : undefined })

  if (q.error) return <EmptyState title={t('error.not_found')} action={<BackLink businessId={businessId} label={t(own ? 'nav.myReimbursements' : 'nav.reimbursements')} />} />
  if (!r) return <PageSpinner />
  const meta = [
    r.user_name,
    r.department_name,
    r.paid_on ? t('rmb.detail.meta.paid', { date: formatDate(r.paid_on, locale) }) : r.approved_on ? t('rmb.detail.meta.approved', { date: formatDate(r.approved_on, locale) }) : r.submitted_at && t('rmb.detail.meta.sent', { date: formatDate(r.submitted_at, locale, 'dateTime') }),
  ].filter(Boolean)
  const mine = r.user_id === me
  const showAccounts = r.lines.some((l) => l.account_code)

  return (
    <div className="flex min-h-full flex-1 flex-col">
      <TopBar
        className="max-md:px-5"
        title={
          <>
            <Breadcrumb
              items={[
                <Link key="list" to="/b/$businessId/reimbursements" params={{ businessId }} className="hover:text-ink">
                  <span className="max-md:sr-only">{t(own ? 'nav.myReimbursements' : 'nav.reimbursements')}</span>
                  <span aria-hidden className="md:hidden">
                    ←
                  </span>
                </Link>,
                <span key="number" className="font-mono text-[13px]">
                  {r.number || t('rmb.status.draft')}
                </span>,
              ]}
            />
            <StatusBadge row={r} />
          </>
        }
        actions={
          <div className="flex items-center gap-2">
            {r.can.undo && <Button size="sm" variant="ghost" loading={change.isPending} label={t(r.status === 'approved' ? 'rmb.detail.undoApproval' : 'rmb.detail.undo')} onClick={() => change.mutate('undo')} />}
            {r.can.void_payment && r.payment && <Button size="sm" variant="ghost" label={t('rmb.detail.voidPayment')} onClick={() => setVoiding(true)} />}
            {r.can.withdraw && !sent && <Button size="sm" variant="secondary" className="max-md:hidden" loading={change.isPending} label={t('rmb.detail.withdraw')} onClick={() => change.mutate('withdraw')} />}
            {r.can.edit && (
              <Link to="/b/$businessId/reimbursements/edit" params={{ businessId }} search={{ id: r.id }} className={buttonClasses({ size: 'sm' })}>
                {t(r.status === 'returned' ? 'rmb.detail.fix' : 'common.edit')}
              </Link>
            )}
            {mine && r.status === 'rejected' && (
              <Link to="/b/$businessId/reimbursements/edit" params={{ businessId }} search={{ copy: r.id }} className={buttonClasses({ size: 'sm', variant: 'secondary' })}>
                {t('rmb.detail.copy')}
              </Link>
            )}
            {r.can.pay && <Button size="sm" shortcut="B" label={t('rmb.detail.pay', { amount: formatIDR(r.total) })} onClick={pay} />}
          </div>
        }
      />
      <div className="grid flex-1 grid-cols-1 content-start items-start gap-8 px-5 py-6 md:px-8 md:py-7 xl:grid-cols-[minmax(0,1fr)_340px]">
        <div className="flex min-w-0 flex-col gap-8">
          {sent && r.status !== 'draft' && (
            <div className="flex flex-col gap-1 rounded-[12px] bg-canvas p-5">
              <p className="text-[18px] font-semibold text-ink">{r.status === 'waiting' ? t('rmb.detail.sentTitle', { name: someone(r.approvers, t) }) : t('rmb.status.approved')}</p>
              <p className="text-[13px] text-ink-dim">{t('rmb.detail.sentBody')}</p>
              <div className="mt-3 flex flex-wrap gap-2">
                <Link to="/b/$businessId/reimbursements" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
                  {t('rmb.detail.done')}
                </Link>
                {r.can.withdraw && <Button size="sm" variant="ghost" loading={change.isPending} label={t('rmb.detail.withdraw')} onClick={() => change.mutate('withdraw')} />}
              </div>
            </div>
          )}
          <div className="flex items-start justify-between gap-4">
            <div className="flex min-w-0 flex-col gap-1">
              <h1 className="text-[22px] leading-7 font-semibold tracking-[-0.02em] text-ink">{r.title || t('rmb.noTitle')}</h1>
              <p className="text-[13px] text-ink-dim">{meta.join(' · ')}</p>
            </div>
            <Amount value={r.total} className="text-[20px] leading-7 font-semibold md:text-[22px]" />
          </div>

          <section className="flex flex-col gap-3">
            <div className="flex items-center justify-between gap-3">
              <h2 className="text-[14px] font-semibold text-ink">{t('rmb.detail.lines')}</h2>
              {r.can.accounts && <p className="text-[13px] text-ink-dim">{t('rmb.detail.lines.help')}</p>}
            </div>
            <LinesTable businessId={businessId} r={r} showAccounts={showAccounts} />
          </section>

          {r.journal.length > 0 && (
            <section className="flex flex-col gap-3">
              <div className="flex items-center justify-between gap-3">
                <h2 className="text-[14px] font-semibold text-ink">{t('rmb.detail.journal')}</h2>
                <Link to="/b/$businessId/accounting/journals/$journalId" params={{ businessId, journalId: r.journal[0]!.entry_id }} className="font-mono text-[13px] text-ink-dim hover:text-ink hover:underline">
                  {r.journal[0]!.number}
                </Link>
              </div>
              <div className="overflow-hidden rounded-[10px] border border-border [&_th]:border-t-0">
                <Table>
                  <THead>
                    <tr>
                      <TH>{t('rmb.detail.account')}</TH>
                      <TH align="right">{t('rmb.detail.debit')}</TH>
                      <TH align="right">{t('rmb.detail.credit')}</TH>
                    </tr>
                  </THead>
                  <TBody>
                    {r.journal.map((j, i) => {
                      const credit = (toCents(j.credit) ?? 0n) !== 0n
                      return (
                        <TR key={i}>
                          <TD className={credit ? 'pl-10! text-[13px]' : 'text-[13px]'}>{j.account}</TD>
                          <TD align="right" mono>{!credit && <Amount value={j.debit} symbol={false} />}</TD>
                          <TD align="right" mono>{credit && <Amount value={j.credit} symbol={false} />}</TD>
                        </TR>
                      )
                    })}
                  </TBody>
                </Table>
              </div>
              {r.status === 'approved' && <p className="text-[13px] text-ink-dim">{t('rmb.detail.journal.after')}</p>}
            </section>
          )}
        </div>
        <aside className="flex min-w-0 flex-col gap-4">
          <ReceiptStrip businessId={businessId} lines={r.lines} onOpen={setViewing} small />
          <Card padded title={t('rmb.detail.payTo')}>
            <div className="flex flex-col gap-1">
              <p className="text-[14px] font-medium text-ink">{r.payout.account_name || r.user_name}</p>
              <p className="font-mono text-[13px] text-ink">{r.payout.account ? `${r.payout.bank} ${r.payout.account}` : <span className="font-sans text-warning">{t('rmb.step.noAccount')}</span>}</p>
            </div>
          </Card>
          <BudgetImpact r={r} boxed />
          <Card padded title={t('rmb.detail.history')}>
            <Timeline businessId={businessId} r={r} />
          </Card>
        </aside>
      </div>
      <DecideBar businessId={businessId} doc={{ kind: 'reimbursement', r }} className="sticky bottom-0" />
      <ReceiptViewer businessId={businessId} lines={r.lines} index={viewing} onIndex={setViewing} onClose={() => setViewing(null)} />
      <Dialog
        open={voiding}
        onClose={() => setVoiding(false)}
        size="sm"
        title={t('rmb.detail.voidPayment')}
        description={r.payment && t('rmb.detail.voidPayment.body', { number: r.payment.number, amount: formatIDR(r.payment.amount) })}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setVoiding(false)} />
            <Button variant="danger" label={t('rmb.detail.voidPayment')} loading={voidPayment.isPending} onClick={() => r.payment && voidPayment.mutate(r.payment.id)} />
          </>
        }
      />
    </div>
  )
}

function BackLink({ businessId, label }: { businessId: string; label: string }) {
  return (
    <Link to="/b/$businessId/reimbursements" params={{ businessId }} className={buttonClasses({ size: 'sm', variant: 'secondary' })}>
      {label}
    </Link>
  )
}

/** The receipts of a request. Finance can move a line to another account until it is paid. */
function LinesTable({ businessId, r, showAccounts }: { businessId: string; r: Reimbursement; showAccounts: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const save = useSave({
    mutationFn: (v: { line_id: string; account_id: string }) => api.put<Reimbursement>(biz(businessId, `/reimbursements/${r.id}/accounts`), { lines: [v] }),
    invalidate: () => [rmbKeys.all(businessId), ['biz', businessId, 'ledger']],
    inlineFieldErrors: false,
    success: 'rmb.detail.accountSaved',
  })
  return (
    <div className="overflow-hidden rounded-[10px] border border-border">
      {r.lines.map((l) => (
        <div key={l.id} className="flex flex-col gap-1 border-b border-border px-4 py-2.5 last:border-b-0">
          <div className="flex min-h-7 flex-wrap items-center gap-x-4 gap-y-1">
            <p className="min-w-[140px] flex-1 text-[14px] text-ink">{l.description || '–'}</p>
            <p className="w-16 text-[13px] text-ink-dim max-md:order-last max-md:w-auto">{l.date ? formatDate(l.date, locale, 'short') : '–'}</p>
            <div className="w-[220px] text-[13px] text-ink max-md:order-last max-md:w-auto max-md:flex-1">
              {r.can.accounts ? (
                <AccountPicker businessId={businessId} value={l.account_id ?? null} disabled={save.isPending} onChange={(account_id) => save.mutate({ line_id: l.id, account_id })} />
              ) : showAccounts && l.account_code ? (
                `${l.account_code} ${l.account_name}`
              ) : (
                <span className="text-ink-dim">{l.category_name}</span>
              )}
            </div>
            <Amount value={l.amount} symbol={false} className="text-right text-[13px] font-medium md:w-24" />
          </div>
          {l.no_receipt_reason && <p className="text-[12px] text-ink-dim">{t('rmb.detail.noReceipt', { reason: l.no_receipt_reason })}</p>}
          <DuplicateNote businessId={businessId} duplicate={l.duplicate} />
        </div>
      ))}
    </div>
  )
}

function AccountPicker({ businessId, value, onChange, disabled }: { businessId: string; value: string | null; onChange: (v: string) => void; disabled: boolean }) {
  const accounts = useAccountOptions(businessId, postable)
  return <Combobox compact value={value} options={accounts.options} disabled={disabled} onChange={(v) => v && v !== value && onChange(v)} />
}
