import { createFileRoute } from '@tanstack/react-router'
import { useEffect, useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Breadcrumb, Button, Card, DateInput, EmptyState, formatIDR, fromCents, MoneyInput, PageContent, PageHeading, PageSpinner, toCents, TopBar, TotalRow } from '@notulen/ui'
import { AccountingTabs } from '../../../../components/AccountingTabs'
import { api, biz } from '../../../../lib/api'
import { dateOnly } from '../../../../lib/dates'
import { can } from '../../../../lib/grants'
import { accountName } from '../../../../lib/ledger'
import { useSave } from '../../../../lib/mutation'
import { useAccounts, useBusiness, useOpeningBalances } from '../../../../lib/queries'
import type { AccountCategory, OpeningBalances } from '../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/accounting/opening-balances')({ component: OpeningBalancesPage })

const balanceSheet: AccountCategory[] = [
  'cash_bank',
  'receivable',
  'inventory',
  'other_current_asset',
  'fixed_asset',
  'depreciation',
  'other_asset',
  'payable',
  'credit_card',
  'other_current_liability',
  'long_term_liability',
  'equity',
]

interface OpeningLineReq {
  account_id: string
  debit: string
  credit: string
  contact_id: string | null
  description: string
  number?: string
  date?: string
  due_date?: string
}

interface Amounts {
  debit: string
  credit: string
}

/**
 * Opening balances: one entry dated the day before the conversion date. Any
 * difference between debits and credits goes to Opening Balance Equity on the server.
 */
function OpeningBalancesPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const editable = can(grants, 'ledger', 'edit')
  const accounts = useAccounts(businessId)
  const opening = useOpeningBalances(businessId)
  const [date, setDate] = useState('')
  const [values, setValues] = useState<Record<string, Amounts>>({})

  useEffect(() => {
    if (!opening.data) return
    setDate(opening.data.date ? dateOnly(opening.data.date) : '')
    const v: Record<string, Amounts> = {}
    for (const l of opening.data.lines) {
      v[l.account_id] = { debit: toCents(l.debit) ? l.debit : '', credit: toCents(l.credit) ? l.credit : '' }
    }
    setValues(v)
  }, [opening.data])

  const rows = useMemo(
    () => (accounts.data ?? []).filter((a) => !a.is_header && !a.is_archived && balanceSheet.includes(a.category)).sort((a, b) => a.code.localeCompare(b.code)),
    [accounts.data],
  )
  const obeIds = useMemo(() => new Set((opening.data?.lines ?? []).filter((l) => l.description === 'Ekuitas saldo awal').map((l) => l.account_id)), [opening.data])

  const docs = opening.data?.documents ?? []
  let debit = 0n
  let credit = 0n
  for (const [id, v] of Object.entries(values)) {
    if (obeIds.has(id)) continue
    debit += toCents(v.debit) ?? 0n
    credit += toCents(v.credit) ?? 0n
  }
  for (const d of docs) {
    if (d.kind === 'invoice') debit += toCents(d.amount) ?? 0n
    else credit += toCents(d.amount) ?? 0n
  }
  const diff = debit - credit

  const save = useSave({
    mutationFn: () =>
      api.put<OpeningBalances>(biz(businessId, '/opening-balances'), {
        date,
        lines: Object.entries(values)
          .filter(([id, v]) => !obeIds.has(id) && ((toCents(v.debit) ?? 0n) !== 0n || (toCents(v.credit) ?? 0n) !== 0n))
          .map(([account_id, v]): OpeningLineReq => ({ account_id, debit: v.debit || '0', credit: v.credit || '0', contact_id: null, description: '' }))
          // The opening invoices and bills go back unchanged, so the server keeps them.
          .concat(
            docs.map((d) => ({
              account_id: d.account_id,
              debit: d.kind === 'invoice' ? d.amount : '0',
              credit: d.kind === 'bill' ? d.amount : '0',
              contact_id: d.contact_id,
              description: '',
              number: d.number,
              date: d.date,
              due_date: d.due_date,
            })),
          ),
      }),
    invalidate: () => [['biz', businessId, 'ledger']],
    onSuccess: (data) => {
      // The server answers with the new opening entry.
      setDate(data.date ? dateOnly(data.date) : date)
    },
    success: 'opening.saved',
  })

  return (
    <>
      <TopBar
        title={<Breadcrumb items={[t('nav.section.accounting'), t('accounting.opening')]} />}
        actions={editable && <Button size="sm" label={t('common.save')} loading={save.isPending} disabled={!date} onClick={() => save.mutate()} />}
      />
      <PageContent>
        <AccountingTabs businessId={businessId} />
        <PageHeading title={t('opening.title')} subtitle={t('opening.subtitle')} />
        <div className="flex items-end gap-6">
          <DateInput className="w-56" label={t('opening.date')} helper={t('opening.date.help')} value={date} onChange={setDate} error={save.fieldErrors.date} disabled={!editable} />
          <div className="ml-auto flex w-[360px] flex-col gap-2">
            <TotalRow label={t('ledger.debit')} value={formatIDR(fromCents(debit))} />
            <TotalRow label={t('ledger.credit')} value={formatIDR(fromCents(credit))} />
            <TotalRow emphasis label={t('opening.toEquity')} value={formatIDR(fromCents(diff < 0n ? -diff : diff))} hint={diff === 0n ? '' : diff > 0n ? t('ledger.credit') : t('ledger.debit')} />
          </div>
        </div>
        <Card>
          {accounts.isPending || opening.isPending ? (
            <PageSpinner />
          ) : rows.length === 0 ? (
            <EmptyState title={t('accounts.empty')} />
          ) : (
            <div className="flex flex-col">
              <div className="flex h-8 items-center gap-3 border-b border-border bg-canvas px-5 text-[12px] text-ink-faint">
                <p className="w-28">{t('accounts.code')}</p>
                <p className="flex-1">{t('accounts.name')}</p>
                <p className="w-48 text-right">{t('ledger.debit')}</p>
                <p className="w-48 text-right">{t('ledger.credit')}</p>
              </div>
              {rows.map((a) => {
                const v = values[a.id] ?? { debit: '', credit: '' }
                const set = (patch: Partial<Amounts>) => setValues((x) => ({ ...x, [a.id]: { ...v, ...patch } }))
                return (
                  <div key={a.id} className="flex items-center gap-3 border-b border-border px-5 py-1 last:border-b-0">
                    <p className="w-28 font-mono text-[13px] text-ink-dim">{a.code}</p>
                    <p className="flex-1 truncate text-[14px] text-ink">
                      {accountName(a, locale)}
                      <span className="ml-2 text-[12px] text-ink-faint">{t(`category.${a.category}`)}</span>
                    </p>
                    <MoneyInput bare className="w-48" aria-label={t('ledger.debit')} value={v.debit} disabled={!editable || obeIds.has(a.id)} onChange={(d) => set({ debit: d, credit: d ? '' : v.credit })} />
                    <MoneyInput bare className="w-48" aria-label={t('ledger.credit')} value={v.credit} disabled={!editable || obeIds.has(a.id)} onChange={(c) => set({ credit: c, debit: c ? '' : v.debit })} />
                  </div>
                )
              })}
            </div>
          )}
        </Card>
        {docs.length > 0 && (
          <Card>
            <div className="flex flex-col gap-1 border-b border-border px-5 py-3">
              <p className="text-[14px] font-semibold text-ink">{t('opening.documents')}</p>
              <p className="text-[12px] text-ink-dim">{t('opening.documents.help')}</p>
            </div>
            {docs.map((d) => (
              <div key={d.id} className="flex items-center gap-4 border-b border-border px-5 py-2 text-[13px] last:border-b-0">
                <span className="w-16 shrink-0 text-ink-faint">{t(d.kind === 'invoice' ? 'palette.type.invoice' : 'palette.type.bill')}</span>
                <span className="w-40 shrink-0 truncate font-mono text-ink-dim">{d.number}</span>
                <span className="min-w-0 flex-1 truncate text-ink">{d.contact_name}</span>
                <span className="w-28 shrink-0 text-ink-dim">{formatDate(d.date, locale, 'short')}</span>
                <span className="w-32 shrink-0 text-right text-ink-faint">{d.balance !== d.amount ? t('opening.documents.balance', { amount: formatIDR(d.balance, { symbol: false }) }) : ''}</span>
                <span className="w-36 shrink-0 text-right font-mono text-ink">{formatIDR(d.amount)}</span>
              </div>
            ))}
          </Card>
        )}
      </PageContent>
    </>
  )
}
