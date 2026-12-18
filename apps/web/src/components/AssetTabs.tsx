import { Link } from '@tanstack/react-router'
import { useT, type MessageKey } from '@notulen/i18n'
import { Badge, Tab } from '@notulen/ui'
import type { AssetStatus } from '../lib/assets'
import type { FileRouteTypes } from '../routeTree.gen'

const tabs: Array<{ to: FileRouteTypes['to']; label: MessageKey }> = [
  { to: '/b/$businessId/assets', label: 'assets.tab.list' },
  { to: '/b/$businessId/assets/categories', label: 'assets.tab.categories' },
]

/** Tabs across the Aset tetap screens, with links to the two asset reports. */
export function AssetTabs({ businessId }: { businessId: string }) {
  const t = useT()
  return (
    <div className="flex items-end justify-between gap-4 border-b border-border">
      <div role="tablist" className="flex gap-6">
        {tabs.map((tab) => (
          <Link key={tab.to} to={tab.to} params={{ businessId }} activeOptions={{ exact: true }} className="-mb-px">
            {({ isActive }) => <Tab label={t(tab.label)} active={isActive} />}
          </Link>
        ))}
      </div>
      <div className="flex gap-4 pb-2.5 text-[13px]">
        <Link to="/b/$businessId/reports/$reportKey" params={{ businessId, reportKey: 'asset-register' }} className="text-ink-dim hover:text-ink">
          {t('assets.report.register')}
        </Link>
        <Link to="/b/$businessId/reports/$reportKey" params={{ businessId, reportKey: 'fiscal-correction' }} className="text-ink-dim hover:text-ink">
          {t('assets.report.fiscal')}
        </Link>
      </div>
    </div>
  )
}

const statusTone = { active: 'positive', fully_depreciated: 'neutral', disposed: 'faint' } as const

export function AssetStatusBadge({ status }: { status: AssetStatus }) {
  const t = useT()
  return <Badge tone={statusTone[status]}>{t(`assets.status.${status}`)}</Badge>
}
