import { Link } from '@tanstack/react-router'
import { useT, type MessageKey } from '@notulen/i18n'
import { Badge, Breadcrumb, Tab } from '@notulen/ui'
import type { ReactNode } from 'react'
import { docStatusKey, docStatusTone } from '../lib/inventory'
import type { FileRouteTypes } from '../routeTree.gen'

const tabs: Array<{ to: FileRouteTypes['to']; label: MessageKey; exact?: boolean }> = [
  { to: '/b/$businessId/inventory', label: 'inventory.tab.items', exact: true },
  { to: '/b/$businessId/inventory/stock', label: 'inventory.tab.stock' },
  { to: '/b/$businessId/inventory/stock-card', label: 'inventory.tab.card' },
  { to: '/b/$businessId/inventory/adjustments', label: 'inventory.tab.adjustments' },
  { to: '/b/$businessId/inventory/transfers', label: 'inventory.tab.transfers' },
  { to: '/b/$businessId/inventory/counts', label: 'inventory.tab.counts' },
  { to: '/b/$businessId/inventory/settings', label: 'inventory.tab.settings' },
]

/** Tabs across the Persediaan screens. Items also stays active on an item's own page. */
export function InventoryTabs({ businessId }: { businessId: string }) {
  const t = useT()
  return (
    <div role="tablist" className="flex gap-6 overflow-x-auto border-b border-border">
      {tabs.map((tab) => (
        <Link key={tab.to} to={tab.to} params={{ businessId }} activeOptions={{ exact: tab.exact }} className="-mb-px shrink-0">
          {({ isActive }) => <Tab label={t(tab.label)} active={isActive} />}
        </Link>
      ))}
    </div>
  )
}

/** "Persediaan / <page>" breadcrumb for the top bar. */
export function InventoryCrumb({ businessId, items }: { businessId: string; items: ReactNode[] }) {
  const t = useT()
  return (
    <Breadcrumb
      items={[
        <Link key="inv" to="/b/$businessId/inventory" params={{ businessId }} className="hover:text-ink">
          {t('nav.inventory')}
        </Link>,
        ...items,
      ]}
    />
  )
}

/** Status badge for a stock adjustment, transfer or count. */
export function DocStatusBadge({ status }: { status: string }) {
  const t = useT()
  return <Badge tone={docStatusTone(status)}>{t(`inventory.status.${docStatusKey(status)}`)}</Badge>
}
