import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Breadcrumb, Button, Checkbox, cx, EmptyState, PageContent, PageSpinner, SearchField, Table, TBody, TD, TH, THead, TopBar, TR, Tabs } from '@notulen/ui'
import { AccountDialog } from '../../../../../components/AccountDialog'
import { AccountingTabs } from '../../../../../components/AccountingTabs'
import { can } from '../../../../../lib/grants'
import { accountName, buildAccountTree, flattenTree } from '../../../../../lib/ledger'
import { useAccounts, useBusiness } from '../../../../../lib/queries'
import type { AccountCategory, AccountWithBalance } from '../../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/accounting/accounts/')({ component: ChartOfAccounts })

type Group = 'all' | 'asset' | 'liability' | 'equity' | 'income' | 'expense'
const groups: Record<Exclude<Group, 'all'>, AccountCategory[]> = {
  asset: ['cash_bank', 'receivable', 'inventory', 'other_current_asset', 'fixed_asset', 'depreciation', 'other_asset'],
  liability: ['payable', 'credit_card', 'other_current_liability', 'long_term_liability'],
  equity: ['equity'],
  income: ['revenue', 'other_income'],
  expense: ['cogs', 'expense', 'other_expense'],
}

function ChartOfAccounts() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const { data, isPending, error } = useAccounts(businessId)
  const [group, setGroup] = useState<Group>('all')
  const [query, setQuery] = useState('')
  const [archived, setArchived] = useState(false)
  const [editing, setEditing] = useState<AccountWithBalance | null | undefined>(undefined)

  const rows = useMemo(() => {
    const all = data ?? []
    const q = query.trim().toLowerCase()
    const filtered = all.filter(
      (a) =>
        (archived || !a.is_archived) &&
        (group === 'all' || groups[group].includes(a.category)) &&
        (!q || a.code.toLowerCase().includes(q) || a.name.toLowerCase().includes(q) || a.name_en.toLowerCase().includes(q)),
    )
    // While searching, show matches flat; otherwise as a tree.
    if (q) return filtered.sort((a, b) => a.code.localeCompare(b.code)).map((account) => ({ account, depth: 0 }))
    return flattenTree(buildAccountTree(filtered))
  }, [data, group, query, archived])

  const counts = useMemo(() => {
    const all = (data ?? []).filter((a) => archived || !a.is_archived)
    const c = (g: Exclude<Group, 'all'>) => String(all.filter((a) => groups[g].includes(a.category)).length)
    return { all: String(all.length), asset: c('asset'), liability: c('liability'), equity: c('equity'), income: c('income'), expense: c('expense') }
  }, [data, archived])

  return (
    <>
      <TopBar
        title={<Breadcrumb items={[t('nav.section.accounting'), t('nav.accounts')]} />}
        actions={can(grants, 'ledger', 'create') && <Button size="sm" label={t('accounts.new')} onClick={() => setEditing(null)} />}
      />
      <PageContent>
        <AccountingTabs businessId={businessId} />
        <div className="flex items-center justify-between gap-4">
          <Tabs<Group>
            className="border-b-0"
            value={group}
            onChange={setGroup}
            options={(['all', 'asset', 'liability', 'equity', 'income', 'expense'] as const).map((g) => ({ value: g, label: t(`accounts.group.${g}`), count: counts[g] }))}
          />
          <div className="flex items-center gap-4">
            <Checkbox checked={archived} onChange={setArchived} label={t('accounts.showArchived')} />
            <SearchField className="w-64" shortcut="" placeholder={t('accounts.search')} value={query} onChange={(e) => setQuery(e.target.value)} />
          </div>
        </div>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {isPending ? (
            <PageSpinner />
          ) : error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('accounts.empty')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH className="w-28">{t('accounts.code')}</TH>
                  <TH>{t('accounts.name')}</TH>
                  <TH className="w-56">{t('accounts.category')}</TH>
                  <TH align="right" className="w-44">
                    {t('accounts.balance')}
                  </TH>
                  <TH className="w-16" />
                </tr>
              </THead>
              <TBody>
                {rows.map(({ account: a, depth }) => (
                  <TR
                    key={a.id}
                    onClick={a.is_header || a.id.startsWith('tmp-') ? undefined : () => void navigate({ to: '/b/$businessId/accounting/accounts/$accountId', params: { businessId, accountId: a.id } })}
                    className={cx(a.id.startsWith('tmp-') && 'opacity-60')}
                  >
                    <TD mono muted>
                      {a.code}
                    </TD>
                    <TD>
                      <span className={cx('flex items-center gap-2', a.is_header && 'font-medium')} style={{ paddingLeft: depth * 20 }}>
                        {accountName(a, locale)}
                        {a.is_archived && <Badge tone="faint">{t('accounts.archived')}</Badge>}
                      </span>
                    </TD>
                    <TD muted className="text-[13px]">
                      {t(`category.${a.category}`)}
                    </TD>
                    <TD align="right" className={cx('text-[13px]', a.is_header && 'text-ink-faint')}>
                      {a.is_header ? '' : <Amount value={a.balance} colorNegative />}
                    </TD>
                    <TD align="right">
                      {can(grants, 'ledger', 'edit') && !a.id.startsWith('tmp-') && (
                        <button
                          type="button"
                          className="rounded-[6px] px-2 py-1 text-[12px] text-ink-dim hover:bg-raised hover:text-ink"
                          onClick={(e) => {
                            e.stopPropagation()
                            setEditing(a)
                          }}
                        >
                          {t('common.edit')}
                        </button>
                      )}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </div>
      </PageContent>
      <AccountDialog
        businessId={businessId}
        open={editing !== undefined}
        onClose={() => setEditing(undefined)}
        account={editing ?? null}
        accounts={data ?? []}
        canDelete={can(grants, 'ledger', 'delete')}
      />
    </>
  )
}
