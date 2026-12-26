import type { MessageKey } from '@notulen/i18n'
import type { NavIconName } from '@notulen/ui'
import { can, onlyReimbursements } from './lib/grants'
import type { Grants, Module } from './lib/types'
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
  /** Active only on an exact path match (the dashboard, and screens with sibling entries below them). */
  exact?: boolean
  /** A live count shown on the right of the entry ('actions': open "Perlu tindakan" items). */
  count?: 'actions' | 'approvals' | 'reimbursements' | 'purchaseRequests'
  /** Label for members who can only use their own reimbursements. */
  ownLabel?: MessageKey
  /** Hidden from members who can only use their own reimbursements. */
  team?: boolean
  /** Only for finance and department heads. */
  budgets?: boolean
}

export interface NavGroup {
  /** Section label; omit for the top group */
  label?: MessageKey
  items: NavEntry[]
}

export const navGroups: NavGroup[] = [
  {
    items: [
      { to: '/b/$businessId', label: 'nav.dashboard', icon: 'ringkasan', exact: true, team: true },
      { to: '/b/$businessId/actions', label: 'nav.actions', icon: 'tindakan', count: 'actions', team: true },
      { to: '/b/$businessId/approvals', label: 'nav.approvals', icon: 'persetujuan', module: 'reimbursements', count: 'approvals' },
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
      { to: '/b/$businessId/reimbursements', label: 'nav.reimbursements', ownLabel: 'nav.myReimbursements', icon: 'reimburse', module: 'reimbursements', count: 'reimbursements' },
      { to: '/b/$businessId/expenses', label: 'nav.expenses', icon: 'tagihan', module: 'expenses' },
      { to: '/b/$businessId/budgets', label: 'nav.budgets', icon: 'laporan', module: 'reimbursements', budgets: true },
      { to: '/b/$businessId/bank', label: 'nav.bank', icon: 'kas', module: 'bank' },
    ],
  },
  {
    label: 'nav.section.purchases',
    items: [
      { to: '/b/$businessId/purchase-requests', label: 'nav.purchaseRequests', icon: 'faktur', module: 'reimbursements', count: 'purchaseRequests' },
      { to: '/b/$businessId/purchases/orders', label: 'nav.purchases.orders', icon: 'penawaran', module: 'purchases' },
      { to: '/b/$businessId/purchases/receipts', label: 'nav.purchases.receipts', icon: 'persediaan', module: 'purchases' },
      { to: '/b/$businessId/purchases/bills', label: 'nav.purchases.bills', icon: 'tagihan', module: 'purchases' },
      { to: '/b/$businessId/purchases/payments', label: 'nav.purchases.payments', icon: 'kas', module: 'purchases' },
      { to: '/b/$businessId/purchases/deposits', label: 'nav.purchases.deposits', icon: 'faktur', module: 'purchases' },
      { to: '/b/$businessId/purchases/returns', label: 'nav.purchases.returns', icon: 'rekonsiliasi', module: 'purchases' },
      { to: '/b/$businessId/purchases/exchanges', label: 'nav.purchases.exchanges', icon: 'jurnal', module: 'purchases' },
      { to: '/b/$businessId/purchases/withholdings', label: 'nav.purchases.withholdings', icon: 'pajak', module: 'purchases' },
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
      { to: '/b/$businessId/tax', label: 'nav.tax', icon: 'ppn', module: 'tax', exact: true },
      { to: '/b/$businessId/tax/vat', label: 'nav.vat', icon: 'coretax', module: 'tax' },
      { to: '/b/$businessId/tax/pph', label: 'nav.pph', icon: 'pajak', module: 'tax' },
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

/** The groups and entries a member sees. approver=false hides approvals, and budgets from members without access to expenses. */
export function navFor(grants: Grants | undefined, approver = true): NavGroup[] {
  const own = onlyReimbursements(grants)
  const out: NavGroup[] = []
  for (const g of navGroups) {
    const items = g.items
      .filter((it) => (!it.module || can(grants, it.module)) && !(own && it.team) && (it.count !== 'approvals' || approver) && (!it.budgets || approver || can(grants, 'expenses')))
      .map((it) => (own && it.ownLabel ? { ...it, label: it.ownLabel } : it))
    if (items.length === 0) continue
    // A handful of entries needs no section labels.
    if (own && out[0]) out[0].items.push(...items)
    else out.push(own ? { items } : { ...g, items })
  }
  return out
}
