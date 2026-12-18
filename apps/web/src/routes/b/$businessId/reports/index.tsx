import { createFileRoute, Link } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, NavIcon, PageContent, PageHeading, TopBar } from '@notulen/ui'
import { can } from '../../../../lib/grants'
import { useBusiness } from '../../../../lib/queries'
import { REPORT_GROUPS, REPORTS } from '../../../../lib/reportRegistry'

export const Route = createFileRoute('/b/$businessId/reports/')({ component: ReportsIndex })

/** Every registered report, grouped, filtered by the member's grants. */
function ReportsIndex() {
  const { businessId } = Route.useParams()
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const groups = REPORT_GROUPS.map((g) => ({ ...g, items: REPORTS.filter((r) => r.group === g.key && can(grants, r.module)) })).filter((g) => g.items.length > 0)
  return (
    <>
      <TopBar title={t('nav.reports')} />
      <PageContent>
        <PageHeading title={t('reports.title')} subtitle={t('reports.subtitle')} />
        {groups.length === 0 ? (
          <EmptyState title={t('reports.none')} />
        ) : (
          <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
            {groups.map((g) => (
              <section key={g.key} className="flex flex-col overflow-hidden rounded-[10px] border border-border">
                <h2 className="border-b border-border bg-canvas px-5 py-2.5 text-[12px] font-medium tracking-[0.04em] text-ink-dim uppercase">{t(g.label)}</h2>
                {g.items.map((r, i) => (
                  <Link
                    key={r.key}
                    to="/b/$businessId/reports/$reportKey"
                    params={{ businessId, reportKey: r.key }}
                    className={`flex items-center gap-3 px-5 py-3 hover:bg-canvas ${i < g.items.length - 1 ? 'border-b border-border' : ''}`}
                  >
                    <NavIcon name="laporan" />
                    <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                      <span className="text-[14px] font-medium text-ink">{t(r.label)}</span>
                      <span className="truncate text-[12px] text-ink-dim">{t(r.description)}</span>
                    </span>
                    <span className="text-ink-faint" aria-hidden>
                      →
                    </span>
                  </Link>
                ))}
              </section>
            ))}
          </div>
        )}
      </PageContent>
    </>
  )
}
