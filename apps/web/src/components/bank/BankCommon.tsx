import { Link } from '@tanstack/react-router'
import { useMemo, type ReactNode } from 'react'
import { useT, type MessageKey } from '@notulen/i18n'
import { Badge, Breadcrumb, Tab } from '@notulen/ui'
import { bankSourceKey, giroTone, type GiroStatus } from '../../lib/bank'
import { useAccountOptions } from '../../lib/ledger'
import type { AccountRow } from '../../lib/types'
import type { FileRouteTypes } from '../../routeTree.gen'

const tabs: Array<{ to: FileRouteTypes['to']; label: MessageKey; exact?: boolean }> = [
  { to: '/b/$businessId/bank', label: 'bank.tab.accounts', exact: true },
  { to: '/b/$businessId/bank/transactions', label: 'bank.tab.transactions' },
  { to: '/b/$businessId/bank/transfers', label: 'bank.tab.transfers' },
  { to: '/b/$businessId/bank/giros', label: 'bank.tab.giros' },
  { to: '/b/$businessId/bank/rules', label: 'bank.tab.rules' },
]

/** Tabs across the Kas & bank screens. */
export function BankTabs({ businessId }: { businessId: string }) {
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

/** "Kas & bank / <page>" breadcrumb for the top bar. */
export function BankCrumb({ businessId, items }: { businessId: string; items: ReactNode[] }) {
  const t = useT()
  return (
    <Breadcrumb
      items={[
        <Link key="bank" to="/b/$businessId/bank" params={{ businessId }} className="hover:text-ink">
          {t('nav.bank')}
        </Link>,
        ...items,
      ]}
    />
  )
}

const isCashBank = (a: AccountRow) => a.category === 'cash_bank'
const notCashBank = (a: AccountRow) => a.category !== 'cash_bank'

/** Picker options for cash and bank accounts. */
export function useCashBankOptions(businessId: string) {
  return useAccountOptions(businessId, isCashBank)
}

/** Picker options for counter accounts (anything but cash and bank). */
export function useCounterAccountOptions(businessId: string) {
  return useAccountOptions(businessId, notCashBank)
}

/** "1-1010 · Bank BCA" for an account id, from the synced chart. */
export function useAccountLabel(businessId: string) {
  const { byId } = useAccountOptions(businessId)
  return useMemo(
    () => (id: string | null | undefined) => {
      if (!id) return '–'
      const a = byId.get(id)
      return a ? `${a.code} · ${a.name}` : '…'
    },
    [byId],
  )
}

/** The journal source of a book line, in words. */
export function SourceLabel({ source }: { source: string }) {
  const t = useT()
  return <>{t(`bank.source.${bankSourceKey(source)}`)}</>
}

export function GiroBadge({ status }: { status: GiroStatus }) {
  const t = useT()
  return <Badge tone={giroTone(status)}>{t(`bank.giro.status.${status}`)}</Badge>
}

export function VoidBadge() {
  const t = useT()
  return <Badge tone="faint">{t('bank.void')}</Badge>
}

/** Label/value pairs above a document. */
export function Facts({ items }: { items: Array<[string, ReactNode]> }) {
  return (
    <dl className="flex flex-wrap gap-x-10 gap-y-3">
      {items.map(([k, v]) => (
        <div key={k} className="flex flex-col gap-0.5">
          <dt className="text-[12px] text-ink-faint">{k}</dt>
          <dd className="text-[14px] text-ink">{v}</dd>
        </div>
      ))}
    </dl>
  )
}
