import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Button, Checkbox, ContactRow, EmptyState, formatIDR, PageContent, PageSpinner, SearchField, SegmentedControl, TopBar } from '@notulen/ui'
import { ContactDrawer } from '../../../../components/ContactDrawer'
import { contactKind, contactTabCounts, matchesTab, taxIdLine, useContactList, type ContactTab } from '../../../../lib/contacts'
import { useLedgerSummary } from '../../../../lib/dashboard'
import { can } from '../../../../lib/grants'
import { useBusiness } from '../../../../lib/queries'

const TABS: ContactTab[] = ['all', 'customer', 'supplier', 'both', 'employee']

export const Route = createFileRoute('/b/$businessId/contacts/')({
  validateSearch: (s: Record<string, unknown>): { tab?: ContactTab; new?: boolean } => ({
    tab: typeof s.tab === 'string' && (TABS as string[]).includes(s.tab) ? (s.tab as ContactTab) : undefined,
    new: s.new === true || s.new === 'true' ? true : undefined,
  }),
  component: ContactsPage,
})

function ContactsPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const tab = search.tab ?? 'all'
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const [query, setQuery] = useState('')
  const [archived, setArchived] = useState(false)
  const [foreignOnly, setForeignOnly] = useState(false)
  const [creating, setCreating] = useState(Boolean(search.new))
  // Opened from the command palette with ?new=true: show the form once.
  useEffect(() => {
    if (search.new) {
      setCreating(true)
      void navigate({ search: (s) => ({ ...s, new: undefined }), replace: true })
    }
  }, [search.new, navigate])
  const { data, isPending, error } = useContactList(businessId, { q: query, archived })
  const showMoney = can(grants, 'ledger')

  const rows = useMemo(() => (data?.rows ?? []).filter((c) => matchesTab(c, tab) && (!foreignOnly || c.is_foreign)), [data, tab, foreignOnly])
  const counts = useMemo(() => contactTabCounts(data?.rows ?? [], data?.counts, { foreignOnly, archived }), [data, foreignOnly, archived])
  const bothCount = counts.both

  return (
    <>
      <TopBar title={t('nav.contacts')} actions={can(grants, 'contacts', 'create') && <Button size="sm" label={t('contacts.new')} onClick={() => setCreating(true)} />} />
      <PageContent>
        {can(grants, 'ledger') && <Totals businessId={businessId} />}
        <div className="flex flex-wrap items-center gap-3">
          <SegmentedControl<ContactTab>
            aria-label={t('contacts.type')}
            value={tab}
            onChange={(v) => void navigate({ search: { tab: v === 'all' ? undefined : v } })}
            options={TABS.map((k) => ({ value: k, label: `${t(`contacts.tab.${k}`)} · ${counts[k]}` }))}
          />
          <SearchField className="w-72 max-w-full" size="sm" shortcut="" placeholder={t('contacts.search')} aria-label={t('contacts.search')} value={query} onChange={(e) => setQuery(e.target.value)} />
          <div className="ml-auto flex items-center gap-4">
            {bothCount > 0 && tab !== 'both' && <p className="hidden text-[12px] text-ink-faint xl:block">{t('contacts.bothNote', { count: bothCount })}</p>}
            <Checkbox checked={foreignOnly} onChange={setForeignOnly} label={t('contacts.foreignOnly')} />
            <Checkbox
              checked={archived}
              onChange={setArchived}
              label={data?.counts.archived ? `${t('contacts.showArchived')} · ${data.counts.archived}` : t('contacts.showArchived')}
            />
          </div>
        </div>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {isPending ? (
            <PageSpinner />
          ) : error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState
              title={query || tab !== 'all' || foreignOnly ? t('contacts.empty.filtered') : t('contacts.empty')}
              description={query || tab !== 'all' || foreignOnly ? undefined : t('contacts.empty.body')}
              action={!query && tab === 'all' && can(grants, 'contacts', 'create') ? <Button size="sm" label={t('contacts.new')} onClick={() => setCreating(true)} /> : undefined}
            />
          ) : (
            <div className="overflow-x-auto">
              <div className="min-w-[760px]">
                <ContactRow header />
                {rows.map((c, i) => (
                  <div key={c.id} className={c.is_archived ? 'opacity-60' : undefined}>
                    <ContactRow
                      name={c.name}
                      type={contactKind(c)}
                      taxId={[c.code, taxIdLine(c) || (c.is_foreign ? '' : t('contacts.noTaxId'))].filter(Boolean).join(' · ')}
                      receivable={showMoney && Number(c.receivable) !== 0 ? formatIDR(c.receivable) : undefined}
                      payable={showMoney && Number(c.payable) !== 0 ? formatIDR(c.payable) : undefined}
                      lastActivity={c.is_archived ? t('contacts.archived') : c.last_activity_at ? formatDate(c.last_activity_at, locale, 'medium') : t('contacts.noActivity')}
                      last={i === rows.length - 1}
                      onClick={() => void navigate({ to: '/b/$businessId/contacts/$contactId', params: { businessId, contactId: c.id } })}
                    />
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      </PageContent>
      <ContactDrawer
        businessId={businessId}
        open={creating}
        onClose={() => setCreating(false)}
        contact={null}
        kind={tab}
        onSaved={(c) => void navigate({ to: '/b/$businessId/contacts/$contactId', params: { businessId, contactId: c.id } })}
      />
    </>
  )
}

/** Paper C1 header: what customers owe you and what you owe suppliers, from the ledger. */
function Totals({ businessId }: { businessId: string }) {
  const t = useT()
  const { summary, isPending, error } = useLedgerSummary(businessId)
  const value = (v: string) => (isPending ? '…' : error ? '–' : formatIDR(v))
  return (
    <div className="flex gap-14">
      <div className="flex flex-col gap-1">
        <p className="text-[13px] text-ink-dim">{t('contacts.totals.receivable')}</p>
        <p className="font-mono text-[22px] font-semibold tracking-[-0.02em] text-ink">{value(summary.receivable)}</p>
      </div>
      <div className="flex flex-col gap-1">
        <p className="text-[13px] text-ink-dim">{t('contacts.totals.payable')}</p>
        <p className="font-mono text-[22px] font-semibold tracking-[-0.02em] text-ink">{value(summary.payable)}</p>
      </div>
    </div>
  )
}
