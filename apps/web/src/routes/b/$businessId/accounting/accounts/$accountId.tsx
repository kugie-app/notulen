import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Breadcrumb, DateRangePicker, EmptyState, fromCents, PageContent, PageHeading, PageSpinner, Table, TBody, TD, TH, THead, toCents, TopBar, TR } from '@notulen/ui'
import { rangeSearch, withMonthDefault } from '../../../../../lib/dates'
import { accountName, sourceKey } from '../../../../../lib/ledger'
import { useAccountLedger, useAccounts } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/accounting/accounts/$accountId')({
  validateSearch: rangeSearch,
  component: AccountLedgerPage,
})

function AccountLedgerPage() {
  const { businessId, accountId } = Route.useParams()
  const { from, to } = withMonthDefault(Route.useSearch())
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const account = useAccounts(businessId).data?.find((a) => a.id === accountId)
  const ledger = useAccountLedger(businessId, accountId, from, to)
  // The API's running balance is debit minus credit; show it in the account's normal direction.
  const flip = account ? !account.normal_debit : false
  const dir = (v: string) => (flip ? fromCents(-(toCents(v) ?? 0n)) : v)
  const lines = ledger.data?.lines ?? []
  const closing = lines.length ? lines[lines.length - 1]!.balance : (ledger.data?.opening ?? '0')
  let debit = 0n
  let credit = 0n
  for (const l of lines) {
    debit += toCents(l.debit) ?? 0n
    credit += toCents(l.credit) ?? 0n
  }

  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="a" to="/b/$businessId/accounting/accounts" params={{ businessId }} className="hover:text-ink">
                {t('nav.accounts')}
              </Link>,
              account ? `${account.code} ${accountName(account, locale)}` : '…',
            ]}
          />
        }
        actions={<DateRangePicker value={{ from, to }} onChange={(r) => void navigate({ search: r })} />}
      />
      <PageContent>
        <PageHeading
          title={account ? accountName(account, locale) : '…'}
          subtitle={account ? `${account.code} · ${t(`category.${account.category}`)}` : undefined}
          actions={
            <div className="flex flex-col items-end">
              <p className="text-[12px] text-ink-faint">{t('ledger.closing', { date: formatDate(to, locale) })}</p>
              <Amount value={dir(closing)} className="text-[20px] font-semibold" colorNegative />
            </div>
          }
        />
        <div className="overflow-hidden rounded-[10px] border border-border">
          {ledger.isPending ? (
            <PageSpinner />
          ) : ledger.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH className="w-28">{t('ledger.date')}</TH>
                  <TH className="w-40">{t('ledger.number')}</TH>
                  <TH>{t('ledger.description')}</TH>
                  <TH align="right" className="w-40">
                    {t('ledger.debit')}
                  </TH>
                  <TH align="right" className="w-40">
                    {t('ledger.credit')}
                  </TH>
                  <TH align="right" className="w-44">
                    {t('ledger.balance')}
                  </TH>
                </tr>
              </THead>
              <TBody>
                <TR className="bg-canvas/50">
                  <TD muted className="text-[13px]">
                    {formatDate(from, locale, 'short')}
                  </TD>
                  <TD />
                  <TD muted>{t('ledger.opening')}</TD>
                  <TD />
                  <TD />
                  <TD align="right" mono>
                    <Amount value={dir(ledger.data?.opening ?? '0')} colorNegative />
                  </TD>
                </TR>
                {lines.length === 0 && (
                  <TR>
                    <TD colSpan={6} muted className="text-center text-[13px]">
                      {t('ledger.empty')}
                    </TD>
                  </TR>
                )}
                {lines.map((l, i) => (
                  <TR key={`${l.entry_id}-${i}`} onClick={() => void navigate({ to: '/b/$businessId/accounting/journals/$journalId', params: { businessId, journalId: l.entry_id } })}>
                    <TD muted className="text-[13px]">
                      {formatDate(l.date, locale, 'short')}
                    </TD>
                    <TD mono muted>
                      {l.source_number || l.number}
                    </TD>
                    <TD className="text-[13px]">
                      <span className="block max-w-[420px] truncate">{l.description || l.memo || t(`source.${sourceKey(l.source_type)}`)}</span>
                    </TD>
                    <TD align="right" mono>
                      {toCents(l.debit) ? <Amount value={l.debit} symbol={false} /> : ''}
                    </TD>
                    <TD align="right" mono>
                      {toCents(l.credit) ? <Amount value={l.credit} symbol={false} /> : ''}
                    </TD>
                    <TD align="right" mono>
                      <Amount value={dir(l.balance)} symbol={false} colorNegative />
                    </TD>
                  </TR>
                ))}
                <TR className="bg-canvas/50 font-medium">
                  <TD />
                  <TD />
                  <TD className="text-[13px] font-medium">{t('ledger.totals')}</TD>
                  <TD align="right" mono>
                    <Amount value={fromCents(debit)} symbol={false} />
                  </TD>
                  <TD align="right" mono>
                    <Amount value={fromCents(credit)} symbol={false} />
                  </TD>
                  <TD align="right" mono>
                    <Amount value={dir(closing)} symbol={false} colorNegative />
                  </TD>
                </TR>
              </TBody>
            </Table>
          )}
        </div>
      </PageContent>
    </>
  )
}

