import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, PageContent, TopBar } from '@notulen/ui'
import { ReportViewer } from '../../../../components/ReportViewer'
import { can } from '../../../../lib/grants'
import { useBusiness } from '../../../../lib/queries'
import { findReport, type ReportParams } from '../../../../lib/reportRegistry'

const DATE = /^\d{4}-\d{2}-\d{2}$/
const UUID = /^[0-9a-f-]{36}$/i

/** Keeps only well-formed report params from the URL. */
export function reportSearch(s: Record<string, unknown>): ReportParams {
  const str = (k: string) => (typeof s[k] === 'string' ? (s[k] as string) : typeof s[k] === 'number' ? String(s[k]) : undefined)
  const date = (k: string) => {
    const v = str(k)
    return v && DATE.test(v) ? v : undefined
  }
  const id = (k: string) => {
    const v = str(k)
    return v && UUID.test(v) ? v : undefined
  }
  const compare = str('compare')
  const year = str('year')
  const count = str('compare_count')
  return {
    from: date('from'),
    to: date('to'),
    as_of: date('as_of'),
    year: year && /^\d{4}$/.test(year) ? year : undefined,
    compare: compare === 'previous_period' || compare === 'previous_year' ? compare : undefined,
    compare_count: count && /^([1-9]|1[0-2])$/.test(count) ? count : undefined,
    columns: str('columns') === 'monthly' ? 'monthly' : undefined,
    show_zero: str('show_zero') === '1' ? '1' : undefined,
    account_id: id('account_id'),
    item_id: id('item_id'),
    warehouse_id: id('warehouse_id'),
  }
}

export const Route = createFileRoute('/b/$businessId/reports/$reportKey')({
  validateSearch: reportSearch,
  component: ReportPage,
})

function ReportPage() {
  const { businessId, reportKey } = Route.useParams()
  const search = Route.useSearch()
  const t = useT()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const entry = findReport(reportKey)
  if (!entry || !can(grants, entry.module)) {
    return (
      <>
        <TopBar title={t('nav.reports')} />
        <PageContent>
          <EmptyState title={t(entry ? 'error.forbidden' : 'reports.notFound')} />
        </PageContent>
      </>
    )
  }
  return <ReportViewer key={entry.key} businessId={businessId} entry={entry} params={search} onParams={(p) => void navigate({ search: p, replace: true })} />
}
