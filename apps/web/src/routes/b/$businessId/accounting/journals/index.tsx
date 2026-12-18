import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Breadcrumb, buttonClasses, DateRangePicker, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { AccountingTabs } from '../../../../../components/AccountingTabs'
import { rangeSearch, withMonthDefault } from '../../../../../lib/dates'
import { can } from '../../../../../lib/grants'
import { sourceKey } from '../../../../../lib/ledger'
import { useBusiness, useJournals } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/accounting/journals/')({
  validateSearch: rangeSearch,
  component: Journals,
})

function Journals() {
  const { businessId } = Route.useParams()
  const { from, to } = withMonthDefault(Route.useSearch())
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const { data, isPending, error } = useJournals(businessId, from, to)

  return (
    <>
      <TopBar
        title={<Breadcrumb items={[t('nav.section.accounting'), t('nav.journals')]} />}
        actions={
          <>
            <DateRangePicker value={{ from, to }} onChange={(r) => void navigate({ search: r })} />
            {can(grants, 'ledger', 'create') && (
              <Link to="/b/$businessId/accounting/journals/new" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
                {t('journal.new')}
              </Link>
            )}
          </>
        }
      />
      <PageContent>
        <AccountingTabs businessId={businessId} />
        <div className="overflow-hidden rounded-[10px] border border-border">
          {isPending ? (
            <PageSpinner />
          ) : error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : data.length === 0 ? (
            <EmptyState title={t('journal.empty')} description={t('journal.emptyBody')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH className="w-28">{t('ledger.date')}</TH>
                  <TH className="w-44">{t('ledger.number')}</TH>
                  <TH className="w-48">{t('journal.source')}</TH>
                  <TH>{t('journal.memo')}</TH>
                  <TH align="right" className="w-44">
                    {t('journal.total')}
                  </TH>
                </tr>
              </THead>
              <TBody>
                {data.map((j) => (
                  <TR key={j.id} onClick={() => void navigate({ to: '/b/$businessId/accounting/journals/$journalId', params: { businessId, journalId: j.id } })}>
                    <TD muted className="text-[13px]">
                      {formatDate(j.date, locale)}
                    </TD>
                    <TD mono muted>
                      {j.number}
                    </TD>
                    <TD className="text-[13px]">
                      <span className="flex items-center gap-2">
                        {t(`source.${sourceKey(j.source_type)}`)}
                        {j.source_number && <span className="font-mono text-[12px] text-ink-faint">{j.source_number}</span>}
                      </span>
                    </TD>
                    <TD className="text-[13px]">
                      <span className="flex items-center gap-2">
                        <span className="max-w-[360px] truncate">{j.memo}</span>
                        {j.reversed_by && <Badge tone="faint">{t('journal.reversed')}</Badge>}
                        {j.reversal_of && <Badge tone="neutral">{t('journal.reversal')}</Badge>}
                      </span>
                    </TD>
                    <TD align="right" mono>
                      <Amount value={j.total} />
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </div>
      </PageContent>
    </>
  )
}
