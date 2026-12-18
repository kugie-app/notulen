import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useMemo, useState, type ReactNode } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Button, Checkbox, cx, EmptyState, MoneyInput, PageContent, PageSpinner, SegmentedControl, TopBar } from '@notulen/ui'
import { BankCrumb, SourceLabel } from '../../../../../components/bank/BankCommon'
import { ConfirmDialog } from '../../../../../components/bank/BankDialogs'
import { Notice } from '../../../../../components/AuthLayout'
import { ReportTable } from '../../../../../components/ReportViewer'
import { api, biz } from '../../../../../lib/api'
import { absAmount, bankKeys, isMoneyIn, isZero, reconcileTotals, useBankAccounts, useReconciliation, type ReconcileView } from '../../../../../lib/bank'
import { downloadReport } from '../../../../../lib/download'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'
import type { Report } from '../../../../../lib/report'

export const Route = createFileRoute('/b/$businessId/bank/reconciliations/$reconciliationId')({ component: Session })

type Filter = 'all' | 'in' | 'out'

function Session() {
  const { businessId, reconciliationId } = Route.useParams()
  const t = useT()
  const q = useReconciliation(businessId, reconciliationId)
  const accounts = useBankAccounts(businessId)
  if (q.isPending) return <PageSpinner />
  if (q.error || !q.data) {
    return (
      <>
        <TopBar title={<BankCrumb businessId={businessId} items={[t('bank.rec.title')]} />} />
        <PageContent>
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        </PageContent>
      </>
    )
  }
  const account = accounts.data?.find((a) => a.id === q.data.account_id)
  return <SessionView key={q.data.id} businessId={businessId} rec={q.data} accountName={account?.name ?? '…'} />
}

function SessionView({ businessId, rec, accountName }: { businessId: string; rec: ReconcileView; accountName: string }) {
  const t = useT()
  const { locale } = useLocale()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const canEdit = can(grants, 'bank', 'edit') && rec.status === 'open'
  const [filter, setFilter] = useState<Filter>('all')
  const [balance, setBalance] = useState(rec.statement_end_balance)
  const [undo, setUndo] = useState(false)
  const [showReport, setShowReport] = useState(rec.status === 'completed')
  const [dlError, setDlError] = useState<string | null>(null)
  const lines = useMemo(() => rec.lines ?? [], [rec.lines])
  const totals = reconcileTotals(rec.previous_cleared_balance, rec.statement_end_balance, lines)
  const shown = lines.filter((l) => filter === 'all' || (filter === 'in') === isMoneyIn(l.amount))
  const setView = (v: ReconcileView) => qc.setQueryData(bankKeys.rec(businessId, rec.id), v)

  const patch = useSave({
    mutationFn: (body: { add?: string[]; remove?: string[]; statement_end_balance?: string }) => api.patch<ReconcileView>(biz(businessId, `/bank-reconciliations/${rec.id}`), body),
    optimistic: {
      queryKey: () => bankKeys.rec(businessId, rec.id),
      update: (old, body) => {
        const prev = old as ReconcileView | undefined
        if (!prev || (!body.add && !body.remove)) return old
        const add = new Set(body.add)
        const rm = new Set(body.remove)
        return { ...prev, lines: (prev.lines ?? []).map((l) => (add.has(l.journal_line_id) ? { ...l, cleared: true } : rm.has(l.journal_line_id) ? { ...l, cleared: false } : l)) }
      },
    },
    onSuccess: setView,
    quietCodes: ['already_reconciled', 'reconciliation_completed'],
  })
  const complete = useSave({
    mutationFn: (_: void, ctx) => api.post<ReconcileView>(biz(businessId, `/bank-reconciliations/${rec.id}/complete`), undefined, ctx),
    invalidate: () => [bankKeys.all(businessId), ['biz', businessId, 'actions']],
    success: 'bank.rec.completed',
    quietCodes: ['reconciliation_difference'],
    onSuccess: (v) => {
      setView(v)
      setShowReport(true)
    },
  })
  const remove = useSave({
    mutationFn: () => api.delete(biz(businessId, `/bank-reconciliations/${rec.id}`)),
    invalidate: () => [bankKeys.all(businessId)],
    success: 'bank.rec.undone',
    quietCodes: ['not_latest_reconciliation', 'reconciliation_open'],
    onSuccess: () => void navigate({ to: '/b/$businessId/bank/$accountId', params: { businessId, accountId: rec.account_id }, search: { view: 'reconcile' } }),
  })

  const toggle = (id: string, on: boolean) => patch.mutate(on ? { add: [id] } : { remove: [id] })
  const allIds = shown.filter((l) => !l.cleared).map((l) => l.journal_line_id)
  const matchedIds = lines.filter((l) => l.matched && !l.cleared).map((l) => l.journal_line_id)
  const balanced = isZero(totals.difference)
  const err = [patch.error, complete.error].find(Boolean)

  const download = async (fmt: 'pdf' | 'xlsx') => {
    setDlError(null)
    try {
      await downloadReport(biz(businessId, `/bank-reconciliations/${rec.id}/report`), { lang: locale }, fmt, `rekonsiliasi-${rec.statement_end_date}.${fmt}`)
    } catch (e) {
      setDlError(errorMessage(e, t))
    }
  }

  return (
    <>
      <TopBar
        title={
          <BankCrumb
            businessId={businessId}
            items={[
              <Link key="a" to="/b/$businessId/bank/$accountId" params={{ businessId, accountId: rec.account_id }} search={{ view: 'reconcile' }} className="hover:text-ink">
                {accountName}
              </Link>,
              t('bank.rec.until', { date: formatDate(rec.statement_end_date, locale) }),
            ]}
          />
        }
        actions={
          <>
            {rec.status === 'completed' && (
              <>
                <Button size="sm" variant="secondary" label="PDF" onClick={() => void download('pdf')} />
                <Button size="sm" variant="secondary" label="Excel" onClick={() => void download('xlsx')} />
              </>
            )}
            {can(grants, 'bank', 'delete') && <Button size="sm" variant="ghost" label={t(rec.status === 'open' ? 'bank.rec.discard' : 'bank.rec.undo')} onClick={() => setUndo(true)} />}
            {canEdit && <Button size="sm" label={t('bank.rec.complete')} disabled={!balanced || patch.isPending} loading={complete.isPending} onClick={() => complete.mutate()} />}
          </>
        }
      />
      <PageContent>
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-[22px] font-medium text-ink">{t('bank.rec.title')}</h1>
          {rec.status === 'completed' ? (
            <Badge tone="positive">{t('bank.rec.completedOn', { date: formatDate(rec.completed_at, locale) })}</Badge>
          ) : (
            <Badge tone="warning">{t('bank.rec.open')}</Badge>
          )}
        </div>
        <div className="grid grid-cols-2 gap-px overflow-hidden rounded-[10px] border border-border bg-border lg:grid-cols-4">
          <Tile label={t('bank.rec.endBalance')}>
            {canEdit ? (
              <div
                onBlur={() => {
                  if (balance !== rec.statement_end_balance) patch.mutate({ statement_end_balance: balance || '0' })
                }}
              >
                <MoneyInput allowNegative value={balance} onChange={setBalance} aria-label={t('bank.rec.endBalance')} />
              </div>
            ) : (
              <Amount value={rec.statement_end_balance} className="text-[18px] font-medium" />
            )}
          </Tile>
          <Tile label={t('bank.rec.previous')}>
            <Amount value={rec.previous_cleared_balance} className="text-[18px] font-medium" />
          </Tile>
          <Tile label={t('bank.rec.clearedN', { n: totals.ticked })}>
            <Amount value={totals.cleared} className="text-[18px] font-medium" />
          </Tile>
          <Tile label={t('bank.rec.difference')}>
            <Amount value={totals.difference} className={cx('text-[18px] font-medium', balanced ? 'text-positive' : 'text-negative')} />
          </Tile>
        </div>
        <p className="text-[12px] text-ink-faint">{t('bank.rec.bookBalance')} <Amount value={rec.book_balance} className="text-[12px]" /></p>
        {err ? <Notice tone="error">{errorMessage(err, t)}</Notice> : null}
        {rec.status === 'open' && !balanced && <p className="text-[13px] text-ink-dim">{t('bank.rec.notBalanced')}</p>}

        {showReport && rec.status === 'completed' ? (
          <RecReport businessId={businessId} recId={rec.id} onHide={() => setShowReport(false)} />
        ) : (
          <div className="flex flex-col gap-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <SegmentedControl<Filter>
                size="sm"
                value={filter}
                onChange={setFilter}
                options={[
                  { value: 'all', label: t('bank.filter.all') },
                  { value: 'in', label: t('bank.filter.in') },
                  { value: 'out', label: t('bank.filter.out') },
                ]}
              />
              <div className="flex flex-wrap gap-2">
                {rec.status === 'completed' && <Button size="sm" variant="secondary" label={t('bank.rec.showReport')} onClick={() => setShowReport(true)} />}
                {canEdit && matchedIds.length > 0 && <Button size="sm" variant="secondary" label={t('bank.rec.tickMatched', { n: matchedIds.length })} onClick={() => patch.mutate({ add: matchedIds })} />}
                {canEdit && allIds.length > 0 && <Button size="sm" variant="ghost" label={t('bank.rec.tickAll')} onClick={() => patch.mutate({ add: allIds })} />}
              </div>
            </div>
            <div className="overflow-hidden rounded-[10px] border border-border">
              {shown.length === 0 ? (
                <EmptyState title={t('bank.rec.noLines')} description={t('bank.rec.noLinesBody')} />
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full min-w-[760px] font-sans">
                    <thead>
                      <tr className="border-b border-border bg-canvas text-left text-[12px] text-ink-faint">
                        <th className="h-9 w-10 pl-5" />
                        <th className="px-3 font-normal">{t('bank.date')}</th>
                        <th className="px-3 font-normal">{t('bank.col.number')}</th>
                        <th className="px-3 font-normal">{t('bank.description')}</th>
                        <th className="px-3 text-right font-normal">{t('bank.col.in')}</th>
                        <th className="px-3 pr-5 text-right font-normal">{t('bank.col.out')}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {shown.map((l) => (
                        <tr
                          key={l.journal_line_id}
                          className={cx('border-b border-border text-[13px] last:border-b-0', canEdit && 'cursor-pointer hover:bg-canvas', l.cleared && 'bg-positive-tint/40')}
                          onClick={canEdit ? () => toggle(l.journal_line_id, !l.cleared) : undefined}
                        >
                          <td className="h-10 pl-5" onClick={(e) => e.stopPropagation()}>
                            <Checkbox checked={l.cleared} onChange={(v) => canEdit && toggle(l.journal_line_id, v)} disabled={!canEdit} />
                          </td>
                          <td className="px-3 text-ink-dim">{formatDate(l.date, locale)}</td>
                          <td className="px-3">
                            <span className="font-mono text-ink">{l.source_number || l.number}</span>
                            {l.matched && (
                              <Badge tone="faint" className="ml-2">
                                {t('bank.rec.matchedBadge')}
                              </Badge>
                            )}
                          </td>
                          <td className="max-w-[340px] truncate px-3 text-ink">
                            <span className="text-ink-dim">
                              <SourceLabel source={l.source_type} />
                            </span>
                            {[l.contact_name, l.memo || l.description].filter(Boolean).map((s) => ` · ${s}`)}
                          </td>
                          <td className="px-3 text-right">{isMoneyIn(l.amount) ? <Amount value={l.amount} symbol={false} className="text-positive" /> : ''}</td>
                          <td className="px-3 pr-5 text-right">{isMoneyIn(l.amount) ? '' : <Amount value={absAmount(l.amount)} symbol={false} />}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </div>
        )}
      </PageContent>
      <ConfirmDialog
        open={undo}
        onClose={() => setUndo(false)}
        title={t(rec.status === 'open' ? 'bank.rec.discard' : 'bank.rec.undo')}
        body={t(rec.status === 'open' ? 'bank.rec.discard.body' : 'bank.rec.undo.body')}
        confirm={t(rec.status === 'open' ? 'bank.rec.discard' : 'bank.rec.undo')}
        loading={remove.isPending}
        error={remove.error ? errorMessage(remove.error, t) : null}
        onConfirm={() => remove.mutate()}
      />
      {dlError && (
        <div className="fixed right-6 bottom-6 z-50 max-w-sm">
          <Notice tone="error">{dlError}</Notice>
        </div>
      )}
    </>
  )
}

function Tile({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1 bg-surface px-5 py-4">
      <p className="text-[12px] text-ink-faint">{label}</p>
      {children}
    </div>
  )
}

function RecReport({ businessId, recId, onHide }: { businessId: string; recId: string; onHide: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const q = useQuery({
    queryKey: [...bankKeys.rec(businessId, recId), 'report', locale],
    queryFn: ({ signal }) => api.get<Report>(biz(businessId, `/bank-reconciliations/${recId}/report`), { lang: locale }, signal),
  })
  return (
    <div className="flex flex-col gap-3">
      <div className="flex justify-end">
        <Button size="sm" variant="secondary" label={t('bank.rec.showLines')} onClick={onHide} />
      </div>
      {q.isPending ? <PageSpinner /> : q.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <ReportTable report={q.data} businessId={businessId} params={{}} locale={locale} />}
    </div>
  )
}
