import type { MessageKey } from '@notulen/i18n'
import type { NavIconName } from '@notulen/ui'
import type { Module } from './lib/types'
import type { FileRouteTypes } from './routeTree.gen'

/**
 * The sidebar, as data. To add a screen to the nav: create the route file
 * under src/routes/b/$businessId/, then add an entry here with its full
 * route path, an i18n label key, an icon from navIconPaths and the
 * permission module that must grant "view" for the entry to show.
 */
export interface NavEntry {
  /** Full route path, e.g. '/b/$businessId/sales' (type-checked against the route tree). */
  to: FileRouteTypes['to']
  label: MessageKey
  icon: NavIconName
  /** Hidden unless the member's grants include view on this module. Omit for always visible. */
  module?: Module
  /** Active only on an exact path match (the dashboard). */
  exact?: boolean
}

export interface NavGroup {
  /** Section label; omit for the top group */
  label?: MessageKey
  items: NavEntry[]
}

export const navGroups: NavGroup[] = [
  {
    items: [
      { to: '/b/$businessId', label: 'nav.dashboard', icon: 'ringkasan', exact: true },
      { to: '/b/$businessId/actions', label: 'nav.actions', icon: 'tindakan' },
      { to: '/b/$businessId/contacts', label: 'nav.contacts', icon: 'kontak', module: 'contacts' },
    ],
  },
  {
    label: 'nav.sales',
    items: [
      { to: '/b/$businessId/sales/invoices', label: 'nav.sales.invoices', icon: 'faktur', module: 'sales' },
      { to: '/b/$businessId/sales/quotes', label: 'nav.sales.quotes', icon: 'penawaran', module: 'sales' },
      { to: '/b/$businessId/sales/orders', label: 'nav.sales.orders', icon: 'penawaran', module: 'sales' },
      { to: '/b/$businessId/sales/deliveries', label: 'nav.sales.deliveries', icon: 'persediaan', module: 'sales' },
      { to: '/b/$businessId/sales/payments', label: 'nav.sales.payments', icon: 'kas', module: 'sales' },
      { to: '/b/$businessId/sales/deposits', label: 'nav.sales.deposits', icon: 'kas', module: 'sales' },
      { to: '/b/$businessId/sales/returns', label: 'nav.sales.returns', icon: 'faktur', module: 'sales' },
      { to: '/b/$businessId/sales/claims', label: 'nav.sales.claims', icon: 'tindakan', module: 'sales' },
    ],
  },
  {
    label: 'nav.section.transactions',
    items: [
      { to: '/b/$businessId/purchases', label: 'nav.purchases', icon: 'tagihan', module: 'purchases' },
      { to: '/b/$businessId/bank', label: 'nav.bank', icon: 'kas', module: 'bank' },
    ],
  },
  {
    label: 'nav.section.stock',
    items: [
      { to: '/b/$businessId/inventory', label: 'nav.inventory', icon: 'persediaan', module: 'inventory' },
      { to: '/b/$businessId/assets', label: 'nav.assets', icon: 'aset', module: 'assets' },
    ],
  },
  {
    label: 'nav.section.taxReports',
    items: [
      { to: '/b/$businessId/tax', label: 'nav.tax', icon: 'ppn', module: 'tax' },
      { to: '/b/$businessId/reports', label: 'nav.reports', icon: 'laporan', module: 'reports' },
    ],
  },
  {
    label: 'nav.section.accounting',
    items: [
      { to: '/b/$businessId/accounting/accounts', label: 'nav.accounts', icon: 'akun', module: 'ledger' },
      { to: '/b/$businessId/accounting/journals', label: 'nav.journals', icon: 'jurnal', module: 'ledger' },
    ],
  },
]
