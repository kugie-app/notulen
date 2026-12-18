import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Button, buttonClasses, EmptyState, fromCents, PageContent, PageHeading, PageSpinner, Table, TBody, TD, TH, THead, toCents, TopBar, TR } from '@notulen/ui'
import { BankTabs } from '../../../../components/bank/BankCommon'
import { TransferDialog } from '../../../../components/bank/BankDialogs'
import { accountTail, useBankAccounts } from '../../../../lib/bank'
import { can } from '../../../../lib/grants'
import { useBusiness } from '../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/bank/')({ component: Overview })

function Overview() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const q = useBankAccounts(businessId)
  const [transfer, setTransfer] = useState(false)
  const rows = q.data ?? []
  const total = fromCents(rows.reduce((s, a) => s + (toCents(a.book_balance) ?? 0n), 0n))
  const unmatched = rows.reduce((s, a) => s + a.unmatched, 0)
  const canCreate = can(grants, 'bank', 'create')

  return (
    <>
      <TopBar
        title={t('nav.bank')}
        actions={
          canCreate && (
            <>
              <Link to="/b/$businessId/bank/transactions/new" params={{ businessId }} search={{ kind: 'receive' }} className={buttonClasses({ size: 'sm', variant: 'secondary' })}>
                {t('bank.tx.receive')}
              </Link>
              <Link to="/b/$businessId/bank/transactions/new" params={{ businessId }} search={{ kind: 'spend' }} className={buttonClasses({ size: 'sm', variant: 'secondary' })}>
                {t('bank.tx.spend')}
              </Link>
              <Button size="sm" label={t('bank.transfer.new')} onClick={() => setTransfer(true)} />
            </>
          )
        }
      />
      <PageContent>
        <PageHeading title={t('bank.title')} subtitle={t('bank.subtitle')} />
        <BankTabs businessId={businessId} />
        {rows.length > 0 && (
          <div className="flex flex-wrap gap-x-12 gap-y-4">
            <div className="flex flex-col gap-1">
              <p className="text-[13px] text-ink-dim">{t('bank.overview.total')}</p>
              <Amount value={total} className="text-[22px] font-medium text-ink" />
            </div>
            <div className="flex flex-col gap-1">
              <p className="text-[13px] text-ink-dim">{t('bank.overview.unmatched')}</p>
              <p className={`font-mono text-[22px] font-medium ${unmatched > 0 ? 'text-warning' : 'text-ink'}`}>{unmatched}</p>
            </div>
          </div>
        )}
        <div className="overflow-hidden rounded-[10px] border border-border">
          {q.isPending ? (
            <PageSpinner />
          ) : q.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState
              title={t('bank.overview.empty')}
              description={t('bank.overview.emptyBody')}
              action={
                can(grants, 'ledger', 'create') ? (
                  <Link to="/b/$businessId/accounting/accounts" params={{ businessId }} className={buttonClasses({ size: 'sm', variant: 'secondary' })}>
                    {t('bank.overview.addAccount')}
                  </Link>
                ) : undefined
              }
            />
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[860px]">
                <THead>
                  <tr>
                    <TH>{t('bank.col.account')}</TH>
                    <TH align="right">{t('bank.col.bookBalance')}</TH>
                    <TH align="right">{t('bank.col.statementBalance')}</TH>
                    <TH>{t('bank.col.toMatch')}</TH>
                    <TH>{t('bank.col.reconciledThrough')}</TH>
                  </tr>
                </THead>
                <TBody>
                  {rows.map((a) => (
                    <TR key={a.id} onClick={() => void navigate({ to: '/b/$businessId/bank/$accountId', params: { businessId, accountId: a.id } })}>
                      <TD>
                        <div className="flex flex-col gap-0.5 py-2">
                          <span className="text-[14px] text-ink">{a.name}</span>
                          <span className="text-[12px] text-ink-faint">
                            <span className="font-mono">{a.code}</span>
                            {a.bank_name ? ` · ${a.bank_name}` : ''} {accountTail(a.bank_account_number)}
                          </span>
                        </div>
                      </TD>
                      <TD align="right" mono>
                        <Amount value={a.book_balance} colorNegative />
                      </TD>
                      <TD align="right">
                        {a.statement_balance !== null ? (
                          <div className="flex flex-col items-end gap-0.5">
                            <Amount value={a.statement_balance} className="text-[13px]" />
                            <span className="text-[12px] text-ink-faint">{formatDate(a.statement_date, locale, 'short')}</span>
                          </div>
                        ) : (
                          <span className="text-[13px] text-ink-faint">{t('bank.overview.noStatement')}</span>
                        )}
                      </TD>
                      <TD>{a.unmatched > 0 ? <Badge tone="warning">{t('bank.overview.toMatch', { n: a.unmatched })}</Badge> : <span className="text-[13px] text-ink-faint">–</span>}</TD>
                      <TD muted className="text-[13px]">
                        {a.reconciled_through ? formatDate(a.reconciled_through, locale) : t('bank.overview.never')}
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
          )}
        </div>
        <p className="text-[12px] text-ink-faint">
          {t('bank.overview.reportHint')}{' '}
          <Link to="/b/$businessId/reports/$reportKey" params={{ businessId, reportKey: 'bank-statement' }} className="font-medium text-ink hover:underline">
            {t('reports.bankStatement')}
          </Link>
        </p>
      </PageContent>
      <TransferDialog businessId={businessId} open={transfer} onClose={() => setTransfer(false)} />
    </>
  )
}
