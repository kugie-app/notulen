import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Button, EmptyState, PageContent, PageSpinner, SegmentedControl, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { BankCrumb } from '../../../../components/bank/BankCommon'
import { StartReconciliationDialog, TransferDialog } from '../../../../components/bank/BankDialogs'
import { ImportDialog } from '../../../../components/bank/ImportDialog'
import { BookLines, StatementInbox } from '../../../../components/bank/StatementInbox'
import { accountTail, isZero, useBankAccounts, useReconciliations } from '../../../../lib/bank'
import { can } from '../../../../lib/grants'
import { useBusiness } from '../../../../lib/queries'

type View = 'inbox' | 'book' | 'reconcile'

const views: View[] = ['inbox', 'book', 'reconcile']

export const Route = createFileRoute('/b/$businessId/bank/$accountId')({
  validateSearch: (s: Record<string, unknown>): { view?: View; line?: string } => ({
    view: views.includes(s.view as View) ? (s.view as View) : undefined,
    line: typeof s.line === 'string' ? s.line : undefined,
  }),
  component: AccountPage,
})

function AccountPage() {
  const { businessId, accountId } = Route.useParams()
  const { view = 'inbox', line } = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const accounts = useBankAccounts(businessId)
  const [importing, setImporting] = useState(false)
  const [transfer, setTransfer] = useState(false)
  const [reconciling, setReconciling] = useState(false)
  const account = accounts.data?.find((a) => a.id === accountId)

  if (accounts.isPending) return <PageSpinner />
  if (!account) {
    return (
      <>
        <TopBar title={<BankCrumb businessId={businessId} items={[t('bank.account.notFound')]} />} />
        <PageContent>
          <EmptyState title={accounts.error ? t('error.title') : t('bank.account.notFound')} description={accounts.error ? t('error.loadFailed') : t('bank.account.notFoundBody')} />
        </PageContent>
      </>
    )
  }
  const label = `${account.name}${account.bank_account_number ? ` ${accountTail(account.bank_account_number)}` : ''}`
  const others = accounts.data ?? []

  return (
    <>
      <TopBar
        title={<BankCrumb businessId={businessId} items={[label]} />}
        actions={
          <>
            {can(grants, 'bank', 'create') && <Button size="sm" variant="secondary" label={t('bank.transfer.new')} onClick={() => setTransfer(true)} />}
            {can(grants, 'bank', 'create') && <Button size="sm" label={t('bank.import.title')} onClick={() => setImporting(true)} />}
          </>
        }
      />
      <PageContent>
        <div className="flex flex-wrap items-end justify-between gap-6">
          <div className="flex flex-col gap-1">
            <h1 className="text-[22px] font-medium text-ink">{account.name}</h1>
            <p className="text-[13px] text-ink-dim">
              <span className="font-mono">{account.code}</span>
              {account.bank_name ? ` · ${account.bank_name}` : ''}
              {account.bank_account_number ? ` · ${account.bank_account_number}` : ''}
            </p>
          </div>
          <div className="flex flex-wrap gap-x-10 gap-y-3">
            <Stat label={t('bank.col.bookBalance')}>
              <Amount value={account.book_balance} colorNegative className="text-[18px] font-medium" />
            </Stat>
            <Stat label={account.statement_date ? t('bank.account.statementAt', { date: formatDate(account.statement_date, locale) }) : t('bank.col.statementBalance')}>
              {account.statement_balance !== null ? <Amount value={account.statement_balance} className="text-[18px] font-medium" /> : <span className="text-[18px] text-ink-faint">–</span>}
            </Stat>
            <Stat label={t('bank.col.toMatch')}>
              <span className={`font-mono text-[18px] font-medium ${account.unmatched > 0 ? 'text-warning' : 'text-ink'}`}>{account.unmatched}</span>
            </Stat>
          </div>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <SegmentedControl<View>
            value={view}
            onChange={(v) => void navigate({ search: { view: v === 'inbox' ? undefined : v } })}
            options={[
              { value: 'inbox', label: t('bank.view.inbox') },
              { value: 'book', label: t('bank.view.book') },
              { value: 'reconcile', label: t('bank.view.reconcile') },
            ]}
          />
          {others.length > 1 && (
            <select
              aria-label={t('bank.account.switch')}
              className="h-8 rounded-[8px] border border-border bg-surface px-2 text-[13px] text-ink"
              value={accountId}
              onChange={(e) => void navigate({ to: '/b/$businessId/bank/$accountId', params: { businessId, accountId: e.target.value }, search: { view } })}
            >
              {others.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name} {a.unmatched > 0 ? `· ${a.unmatched}` : ''}
                </option>
              ))}
            </select>
          )}
        </div>
        {view === 'inbox' &&
          (account.statement_date === null && account.unmatched === 0 ? (
            <div className="rounded-[10px] border border-border">
              <EmptyState
                title={t('bank.inbox.empty')}
                description={t('bank.inbox.emptyBody')}
                action={can(grants, 'bank', 'create') ? <Button size="sm" label={t('bank.import.title')} onClick={() => setImporting(true)} /> : undefined}
              />
            </div>
          ) : (
            <StatementInbox
              businessId={businessId}
              accountId={accountId}
              accountName={account.bank_name || account.name}
              lineId={line}
              onSelect={(id) => void navigate({ search: { line: id }, replace: true })}
            />
          ))}
        {view === 'book' && <BookLines businessId={businessId} accountId={accountId} />}
        {view === 'reconcile' && <ReconciliationList businessId={businessId} accountId={accountId} onStart={can(grants, 'bank', 'edit') ? () => setReconciling(true) : undefined} />}
      </PageContent>
      <ImportDialog businessId={businessId} accountId={accountId} accountName={label} open={importing} onClose={() => setImporting(false)} />
      <TransferDialog businessId={businessId} open={transfer} onClose={() => setTransfer(false)} fromAccountId={accountId} />
      {reconciling && (
        <StartReconciliationDialog businessId={businessId} accountId={accountId} open={reconciling} onClose={() => setReconciling(false)} defaultBalance={account.statement_balance} />
      )}
    </>
  )
}

function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col items-end gap-0.5">
      <p className="text-[12px] text-ink-faint">{label}</p>
      {children}
    </div>
  )
}

function ReconciliationList({ businessId, accountId, onStart }: { businessId: string; accountId: string; onStart?: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const q = useReconciliations(businessId, accountId)
  const rows = q.data ?? []
  const open = rows.find((r) => r.status === 'open')
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-[13px] text-ink-dim">{t('bank.rec.help')}</p>
        {onStart && !open && <Button size="sm" label={t('bank.rec.start')} onClick={onStart} />}
        {open && (
          <Button
            size="sm"
            label={t('bank.rec.continue')}
            onClick={() => void navigate({ to: '/b/$businessId/bank/reconciliations/$reconciliationId', params: { businessId, reconciliationId: open.id } })}
          />
        )}
      </div>
      <div className="overflow-hidden rounded-[10px] border border-border">
        {q.isPending ? (
          <PageSpinner />
        ) : q.error ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : rows.length === 0 ? (
          <EmptyState title={t('bank.rec.empty')} description={t('bank.rec.emptyBody')} />
        ) : (
          <div className="overflow-x-auto">
            <Table className="min-w-[720px]">
              <THead>
                <tr>
                  <TH>{t('bank.rec.endDate')}</TH>
                  <TH align="right">{t('bank.rec.endBalance')}</TH>
                  <TH align="right">{t('bank.rec.cleared')}</TH>
                  <TH align="right">{t('bank.rec.difference')}</TH>
                  <TH>{t('bank.status')}</TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((r) => (
                  <TR key={r.id} onClick={() => void navigate({ to: '/b/$businessId/bank/reconciliations/$reconciliationId', params: { businessId, reconciliationId: r.id } })}>
                    <TD>{formatDate(r.statement_end_date, locale)}</TD>
                    <TD align="right" mono>
                      <Amount value={r.statement_end_balance} />
                    </TD>
                    <TD align="right" mono>
                      <Amount value={r.cleared_balance} />
                    </TD>
                    <TD align="right" mono>
                      <Amount value={r.difference} className={isZero(r.difference) ? 'text-ink-faint' : 'text-negative'} />
                    </TD>
                    <TD>
                      {r.status === 'completed' ? (
                        <Badge tone="positive">{t('bank.rec.completedOn', { date: formatDate(r.completed_at, locale) })}</Badge>
                      ) : (
                        <Badge tone="warning">{t('bank.rec.open')}</Badge>
                      )}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </div>
        )}
      </div>
    </div>
  )
}
