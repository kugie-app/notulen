import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, buttonClasses, DateRangePicker, EmptyState, PageContent, PageSpinner, SegmentedControl, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { BankCrumb, BankTabs, useAccountLabel, VoidBadge } from '../../../../../components/bank/BankCommon'
import { useBankTransactions, type TxKind } from '../../../../../lib/bank'
import { useContactOptions } from '../../../../../lib/contacts'
import { rangeSearch, withMonthDefault } from '../../../../../lib/dates'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'

type KindFilter = 'all' | TxKind

export const Route = createFileRoute('/b/$businessId/bank/transactions/')({
  validateSearch: (s: Record<string, unknown>): { from?: string; to?: string; kind?: TxKind } => ({
    ...rangeSearch(s),
    kind: s.kind === 'receive' || s.kind === 'spend' ? s.kind : undefined,
  }),
  component: Transactions,
})

function Transactions() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const { from, to } = withMonthDefault(search)
  const kind = search.kind
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const q = useBankTransactions(businessId, from, to, kind)
  const accountLabel = useAccountLabel(businessId)
  const contacts = useContactOptions(businessId)
  const rows = q.data ?? []
  return (
    <>
      <TopBar
        title={<BankCrumb businessId={businessId} items={[t('bank.tab.transactions')]} />}
        actions={
          <>
            <DateRangePicker value={{ from, to }} onChange={(r) => void navigate({ search: (s) => ({ ...s, ...r }) })} />
            {can(grants, 'bank', 'create') && (
              <>
                <Link to="/b/$businessId/bank/transactions/new" params={{ businessId }} search={{ kind: 'receive' }} className={buttonClasses({ size: 'sm', variant: 'secondary' })}>
                  {t('bank.tx.receive')}
                </Link>
                <Link to="/b/$businessId/bank/transactions/new" params={{ businessId }} search={{ kind: 'spend' }} className={buttonClasses({ size: 'sm' })}>
                  {t('bank.tx.spend')}
                </Link>
              </>
            )}
          </>
        }
      />
      <PageContent>
        <BankTabs businessId={businessId} />
        <SegmentedControl<KindFilter>
          size="sm"
          value={kind ?? 'all'}
          onChange={(k) => void navigate({ search: (s) => ({ ...s, kind: k === 'all' ? undefined : k }) })}
          options={[
            { value: 'all', label: t('bank.filter.all') },
            { value: 'receive', label: t('bank.tx.kind.receive') },
            { value: 'spend', label: t('bank.tx.kind.spend') },
          ]}
        />
        <div className="overflow-hidden rounded-[10px] border border-border">
          {q.isPending ? (
            <PageSpinner />
          ) : q.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('bank.tx.empty')} description={t('bank.tx.emptyBody')} />
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[820px]">
                <THead>
                  <tr>
                    <TH>{t('bank.date')}</TH>
                    <TH>{t('bank.col.number')}</TH>
                    <TH>{t('bank.tx.kind')}</TH>
                    <TH>{t('bank.account')}</TH>
                    <TH>{t('bank.contact')}</TH>
                    <TH align="right">{t('bank.amount')}</TH>
                  </tr>
                </THead>
                <TBody>
                  {rows.map((r) => (
                    <TR key={r.id} onClick={() => void navigate({ to: '/b/$businessId/bank/transactions/$transactionId', params: { businessId, transactionId: r.id } })}>
                      <TD muted>{formatDate(r.date, locale)}</TD>
                      <TD mono>{r.number}</TD>
                      <TD>
                        <Badge tone={r.kind === 'receive' ? 'positive' : 'neutral'}>{t(`bank.tx.kind.${r.kind}`)}</Badge>
                      </TD>
                      <TD className="max-w-[220px] truncate">{accountLabel(r.account_id)}</TD>
                      <TD className="max-w-[200px] truncate" muted>
                        {r.contact_id ? (contacts.byId.get(r.contact_id)?.name ?? '…') : '–'}
                      </TD>
                      <TD align="right" mono>
                        {r.voided_at ? <VoidBadge /> : <Amount value={r.total} className={r.kind === 'receive' ? 'text-positive' : ''} />}
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
          )}
        </div>
      </PageContent>
    </>
  )
}
