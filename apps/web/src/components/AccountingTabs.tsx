import { Link } from '@tanstack/react-router'
import { useT, type MessageKey } from '@notulen/i18n'
import { Tab } from '@notulen/ui'
import type { FileRouteTypes } from '../routeTree.gen'

const tabs: Array<{ to: FileRouteTypes['to']; label: MessageKey }> = [
  { to: '/b/$businessId/accounting/accounts', label: 'nav.accounts' },
  { to: '/b/$businessId/accounting/journals', label: 'nav.journals' },
  { to: '/b/$businessId/accounting/opening-balances', label: 'accounting.opening' },
  { to: '/b/$businessId/accounting/periods', label: 'accounting.periods' },
]

/** Tabs across the Akuntansi screens. */
export function AccountingTabs({ businessId }: { businessId: string }) {
  const t = useT()
  return (
    <div role="tablist" className="flex gap-6 border-b border-border">
      {tabs.map((tab) => (
        <Link key={tab.to} to={tab.to} params={{ businessId }} className="-mb-px">
          {({ isActive }) => <Tab label={t(tab.label)} active={isActive} />}
        </Link>
      ))}
    </div>
  )
}
