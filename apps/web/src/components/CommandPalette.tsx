import { Combobox, ComboboxInput, ComboboxOption, ComboboxOptions, Dialog, DialogBackdrop, DialogPanel } from '@headlessui/react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { translate, useLocale, useT, type Locale, type MessageKey } from '@notulen/i18n'
import { formatIDR, Spinner } from '@notulen/ui'
import { navFor } from '../nav'
import { api, biz } from '../lib/api'
import { can } from '../lib/grants'
import { useSave } from '../lib/mutation'
import { qk, useBusiness, useMe } from '../lib/queries'
import { useReimbursementCounts } from '../lib/reimbursements'
import { REPORTS } from '../lib/reportRegistry'
import { signOut } from '../lib/session'
import type { Me, Module } from '../lib/types'
import type { FileRouteTypes } from '../routeTree.gen'

type To = FileRouteTypes['to']
type Group = 'results' | 'goto' | 'create' | 'actions' | 'businesses'

interface Command {
  key: string
  group: Group
  label: string
  /** Shown on the right: where it lives, or the type of a search result. */
  hint?: string
  /** Extra words that find it (both languages). */
  words?: string
  amount?: string
  run: () => void | Promise<void>
}

interface SearchResult {
  type: 'invoice' | 'bill' | 'expense' | 'contact' | 'item' | 'account' | 'journal'
  id: string
  title: string
  subtitle: string
  amount?: string | null
  status?: string
}

/** Both languages of a message, so "invoice" finds "Faktur" in Indonesian. */
const both = (k: MessageKey) => `${translate('id', k)} ${translate('en', k)}`

// Pages the sidebar doesn't list, by module.
const pages: Array<{ to: To; label: MessageKey; module?: Module; words?: string }> = [
  { to: '/b/$businessId/accounting/opening-balances', label: 'palette.page.openingBalances', module: 'ledger', words: 'opening saldo awal neraca awal' },
  { to: '/b/$businessId/accounting/periods', label: 'palette.page.periods', module: 'ledger', words: 'lock kunci tutup buku year end' },
  { to: '/b/$businessId/bank/transactions', label: 'palette.page.bankTransactions', module: 'bank' },
  { to: '/b/$businessId/bank/transfers', label: 'palette.page.bankTransfers', module: 'bank' },
  { to: '/b/$businessId/bank/giros', label: 'palette.page.giros', module: 'bank', words: 'cheque bilyet' },
  { to: '/b/$businessId/bank/rules', label: 'palette.page.bankRules', module: 'bank' },
  { to: '/b/$businessId/expenses/recurring', label: 'palette.page.recurring', module: 'expenses' },
  { to: '/b/$businessId/inventory/stock', label: 'palette.page.stock', module: 'inventory' },
  { to: '/b/$businessId/inventory/stock-card', label: 'palette.page.stockCard', module: 'inventory' },
  { to: '/b/$businessId/inventory/adjustments', label: 'palette.page.adjustments', module: 'inventory' },
  { to: '/b/$businessId/inventory/counts', label: 'palette.page.counts', module: 'inventory', words: 'opname count' },
  { to: '/b/$businessId/inventory/transfers', label: 'palette.page.transfers', module: 'inventory', words: 'gudang warehouse' },
  { to: '/b/$businessId/inventory/settings', label: 'palette.page.inventorySettings', module: 'inventory' },
  { to: '/b/$businessId/assets/categories', label: 'palette.page.assetCategories', module: 'assets' },
]

const settingsPages: Array<{ to: To; label: MessageKey; module?: Module; words?: string }> = [
  { to: '/b/$businessId/settings', label: 'settings.profile', module: 'settings', words: 'npwp alamat address logo company perusahaan' },
  { to: '/b/$businessId/settings/invoice', label: 'settings.invoice', module: 'settings', words: 'template faktur invoice' },
  { to: '/b/$businessId/settings/users', label: 'settings.users', module: 'users', words: 'team tim invite undang role peran' },
  { to: '/b/$businessId/settings/plan', label: 'settings.plan', module: 'settings', words: 'pro billing paket langganan' },
  { to: '/b/$businessId/settings/email', label: 'settings.emailLog', module: 'settings' },
  { to: '/b/$businessId/settings/approvals', label: 'settings.approvals', module: 'settings', words: 'approval limit batas persetujuan' },
  { to: '/b/$businessId/settings/departments', label: 'settings.departments', module: 'settings', words: 'divisi kepala head team' },
  { to: '/b/$businessId/settings/categories', label: 'settings.categories', module: 'settings', words: 'biaya expense reimburse' },
  { to: '/b/$businessId/settings/account-mapping', label: 'settings.mapping', module: 'ledger' },
  { to: '/b/$businessId/settings/import', label: 'settings.import', module: 'imports', words: 'migrate migrasi csv excel' },
  { to: '/b/$businessId/settings/backup', label: 'settings.backup', module: 'backups', words: 'export ekspor' },
  { to: '/b/$businessId/settings/audit', label: 'settings.audit', module: 'settings', words: 'log history riwayat' },
  { to: '/b/$businessId/settings/agent', label: 'settings.agent', module: 'settings', words: 'mcp ai claude chatgpt grok n8n' },
  { to: '/b/$businessId/settings/me', label: 'settings.me', words: 'akun account nama name password' },
]

const creates: Array<{ to: To; label: MessageKey; module: Module; search?: Record<string, unknown> }> = [
  { to: '/b/$businessId/sales/invoices/new', label: 'palette.new.invoice', module: 'sales' },
  { to: '/b/$businessId/sales/quotes/new', label: 'palette.new.quote', module: 'sales' },
  { to: '/b/$businessId/sales/orders/new', label: 'palette.new.salesOrder', module: 'sales' },
  { to: '/b/$businessId/sales/deliveries/new', label: 'palette.new.delivery', module: 'sales' },
  { to: '/b/$businessId/sales/payments/new', label: 'palette.new.salesPayment', module: 'sales' },
  { to: '/b/$businessId/sales/deposits/new', label: 'palette.new.salesDeposit', module: 'sales' },
  { to: '/b/$businessId/sales/returns/new', label: 'palette.new.salesReturn', module: 'sales' },
  { to: '/b/$businessId/purchases/bills/new', label: 'palette.new.bill', module: 'purchases' },
  { to: '/b/$businessId/purchases/orders/new', label: 'palette.new.purchaseOrder', module: 'purchases' },
  { to: '/b/$businessId/purchases/receipts/new', label: 'palette.new.receipt', module: 'purchases' },
  { to: '/b/$businessId/purchases/payments/new', label: 'palette.new.billPayment', module: 'purchases' },
  { to: '/b/$businessId/purchases/deposits/new', label: 'palette.new.purchaseDeposit', module: 'purchases' },
  { to: '/b/$businessId/purchases/returns/new', label: 'palette.new.purchaseReturn', module: 'purchases' },
  { to: '/b/$businessId/purchases/exchanges/new', label: 'palette.new.exchange', module: 'purchases' },
  { to: '/b/$businessId/expenses/new', label: 'palette.new.expense', module: 'expenses' },
  { to: '/b/$businessId/reimbursements/edit', label: 'palette.new.reimbursement', module: 'reimbursements' },
  { to: '/b/$businessId/purchase-requests/edit', label: 'palette.new.purchaseRequest', module: 'reimbursements' },
  { to: '/b/$businessId/bank/transactions/new', label: 'palette.new.bankTransaction', module: 'bank' },
  { to: '/b/$businessId/accounting/journals/new', label: 'palette.new.journal', module: 'ledger' },
  { to: '/b/$businessId/inventory/items/new', label: 'palette.new.item', module: 'inventory' },
  { to: '/b/$businessId/inventory/adjustments/new', label: 'palette.new.adjustment', module: 'inventory' },
  { to: '/b/$businessId/inventory/counts/new', label: 'palette.new.count', module: 'inventory' },
  { to: '/b/$businessId/inventory/transfers/new', label: 'palette.new.transfer', module: 'inventory' },
  { to: '/b/$businessId/assets/new', label: 'palette.new.asset', module: 'assets' },
  { to: '/b/$businessId/contacts', label: 'palette.new.contact', module: 'contacts', search: { new: true } },
]

const resultRoute: Record<SearchResult['type'], { to: To; param: string; module: Module }> = {
  invoice: { to: '/b/$businessId/sales/invoices/$invoiceId', param: 'invoiceId', module: 'sales' },
  bill: { to: '/b/$businessId/purchases/bills/$billId', param: 'billId', module: 'purchases' },
  expense: { to: '/b/$businessId/expenses/$expenseId', param: 'expenseId', module: 'expenses' },
  contact: { to: '/b/$businessId/contacts/$contactId', param: 'contactId', module: 'contacts' },
  item: { to: '/b/$businessId/inventory/items/$itemId', param: 'itemId', module: 'inventory' },
  account: { to: '/b/$businessId/accounting/accounts/$accountId', param: 'accountId', module: 'ledger' },
  journal: { to: '/b/$businessId/accounting/journals/$journalId', param: 'journalId', module: 'ledger' },
}

const fold = (s: string) =>
  s
    .toLowerCase()
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')

/** Every word of the query appears in the command's text; label starts rank first. */
function rank(c: Command, words: string[]): number {
  if (words.length === 0) return 1
  const label = fold(c.label)
  const text = `${label} ${fold(c.hint ?? '')} ${fold(c.words ?? '')}`
  if (!words.every((w) => text.includes(w))) return 0
  return label.startsWith(words[0]!) ? 3 : label.includes(words[0]!) ? 2 : 1
}

function useDebounced<T>(v: T, ms: number): T {
  const [d, setD] = useState(v)
  useEffect(() => {
    const h = setTimeout(() => setD(v), ms)
    return () => clearTimeout(h)
  }, [v, ms])
  return d
}

/** True on Apple keyboards, for the ⌘ / Ctrl label. */
export const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent)

/**
 * Opens on ⌘K / Ctrl+K anywhere, and on "/" outside a text field. Returns
 * [open, setOpen] for the sidebar's search button.
 */
export function usePaletteShortcut(): [boolean, (v: boolean) => void] {
  const [open, setOpen] = useState(false)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setOpen((o) => !o)
        return
      }
      if (e.key === '/' && !e.metaKey && !e.ctrlKey && !e.altKey) {
        const el = e.target as HTMLElement | null
        const typing = el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName))
        if (!typing) {
          e.preventDefault()
          setOpen(true)
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  return [open, setOpen]
}

export function CommandPalette({ businessId, open, onClose }: { businessId: string; open: boolean; onClose: () => void }) {
  const [query, setQuery] = useState('')
  useEffect(() => {
    if (!open) setQuery('')
  }, [open])
  return (
    <Dialog open={open} onClose={onClose} className="relative z-50">
      <DialogBackdrop transition className="fixed inset-0 bg-ink/30 transition-opacity duration-100 data-[closed]:opacity-0" />
      <div className="fixed inset-0 flex items-start justify-center p-4 pt-[14vh]">
        <DialogPanel
          transition
          className="flex max-h-[min(560px,72vh)] w-full max-w-[640px] flex-col overflow-hidden rounded-[12px] border border-border bg-surface font-sans shadow-[var(--shadow-pop)] transition duration-100 data-[closed]:scale-[0.98] data-[closed]:opacity-0"
        >
          {open && <Palette businessId={businessId} query={query} setQuery={setQuery} onClose={onClose} />}
        </DialogPanel>
      </div>
    </Dialog>
  )
}

function Palette({ businessId, query, setQuery, onClose }: { businessId: string; query: string; setQuery: (q: string) => void; onClose: () => void }) {
  const t = useT()
  const { locale, setLocale } = useLocale()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const me = useMe().data
  const business = useBusiness(businessId).data
  const grants = business?.grants
  const approver = useReimbursementCounts(businessId, can(grants, 'reimbursements')).data?.approver ?? false
  const q = query.trim()
  const deferred = useDebounced(q, 200)
  const searchable = deferred.length >= 2
  const search = useQuery({
    queryKey: ['palette-search', businessId, deferred],
    queryFn: ({ signal }) => api.get<{ results: SearchResult[] }>(biz(businessId, '/search'), { q: deferred, limit: '5' }, signal),
    enabled: searchable,
    staleTime: 15_000,
  })
  const saveLocale = useSave({
    mutationFn: (l: Locale) => api.patch<Me>('/auth/me', { name: me?.user.name ?? '', locale: l }),
    optimistic: { queryKey: () => qk.me, update: (old, l) => (old ? { ...(old as Me), user: { ...(old as Me).user, locale: l } } : old) },
    invalidate: () => [qk.me],
  })

  const go = (to: To, params: Record<string, string> = {}, search?: Record<string, unknown>) => {
    onClose()
    void navigate({ to, params: { businessId, ...params }, search } as never)
  }

  const commands = useMemo<Command[]>(() => {
    const out: Command[] = []
    const allowed = (m?: Module) => !m || can(grants, m)
    for (const g of navFor(grants, approver)) {
      for (const it of g.items) {
        out.push({ key: `nav:${it.to}`, group: 'goto', label: t(it.label), hint: g.label ? t(g.label) : undefined, words: `${both(it.label)} ${g.label ? both(g.label) : ''}`, run: () => go(it.to) })
      }
    }
    for (const p of pages) {
      if (!allowed(p.module)) continue
      out.push({ key: `page:${p.to}`, group: 'goto', label: t(p.label), words: `${both(p.label)} ${p.words ?? ''}`, run: () => go(p.to) })
    }
    for (const r of REPORTS) {
      if (!allowed(r.module)) continue
      out.push({ key: `report:${r.key}`, group: 'goto', label: t(r.label), hint: t('nav.reports'), words: `${both(r.label)} ${both('nav.reports')} report`, run: () => go('/b/$businessId/reports/$reportKey', { reportKey: r.key }) })
    }
    for (const s of settingsPages) {
      if (!allowed(s.module)) continue
      out.push({ key: `settings:${s.to}`, group: 'goto', label: t(s.label), hint: t('nav.settings'), words: `${both(s.label)} ${both('nav.settings')} settings ${s.words ?? ''}`, run: () => go(s.to) })
    }
    if (me?.businesses && me.businesses.length > 1) out.push({ key: 'page:/portfolio', group: 'goto', label: t('palette.page.portfolio'), words: both('palette.page.portfolio'), run: () => { onClose(); void navigate({ to: '/portfolio' }) } })
    if (me?.user.is_admin) out.push({ key: 'page:/admin', group: 'goto', label: t('palette.page.admin'), words: 'admin', run: () => { onClose(); void navigate({ to: '/admin' }) } })

    for (const c of creates) {
      if (!can(grants, c.module, 'create')) continue
      out.push({ key: `new:${c.label}`, group: 'create', label: t(c.label), words: `${both(c.label)} new baru buat create tambah add`, run: () => go(c.to, {}, c.search) })
    }

    const other: Locale = locale === 'id' ? 'en' : 'id'
    const langKey: MessageKey = other === 'id' ? 'palette.action.langId' : 'palette.action.langEn'
    out.push({
      key: 'lang',
      group: 'actions',
      label: t(langKey),
      words: `${both('palette.action.langId')} ${both('palette.action.langEn')} bahasa language english indonesia inggris`,
      run: () => {
        onClose()
        setLocale(other)
        saveLocale.mutate(other)
      },
    })
    if (can(grants, 'settings', 'edit')) {
      out.push({ key: 'logo', group: 'actions', label: t('palette.action.logo'), words: `${both('palette.action.logo')} logo brand gambar image`, run: () => go('/b/$businessId/settings', {}, { logo: true }) })
      out.push({ key: 'profile', group: 'actions', label: t('palette.action.profile'), words: `${both('palette.action.profile')} npwp alamat address nama name pkp`, run: () => go('/b/$businessId/settings') })
      out.push({ key: 'agent', group: 'actions', label: t('palette.action.agent'), words: `${both('palette.action.agent')} mcp claude chatgpt grok n8n`, run: () => go('/b/$businessId/settings/agent') })
    }
    if (can(grants, 'users', 'create')) out.push({ key: 'invite', group: 'actions', label: t('palette.action.invite'), words: both('palette.action.invite'), run: () => go('/b/$businessId/settings/users') })
    if (can(grants, 'imports')) out.push({ key: 'import', group: 'actions', label: t('palette.action.import'), words: `${both('palette.action.import')} csv excel migrasi`, run: () => go('/b/$businessId/settings/import') })
    out.push({
      key: 'signout',
      group: 'actions',
      label: t('palette.action.signOut'),
      words: `${both('palette.action.signOut')} sign out`,
      run: async () => {
        onClose()
        await signOut(qc)
        await navigate({ to: '/auth/sign-in' })
      },
    })
    for (const b of me?.businesses ?? []) {
      out.push({
        key: `biz:${b.id}`,
        group: 'businesses',
        label: b.name,
        hint: b.id === businessId ? t('palette.current') : undefined,
        words: `${both('palette.group.businesses')} switch pindah`,
        run: () => {
          onClose()
          void navigate({ to: '/b/$businessId', params: { businessId: b.id } })
        },
      })
    }
    return out
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [grants, approver, me, locale, businessId, t])

  const words = fold(q).split(/\s+/).filter(Boolean)
  const staticHits = useMemo(() => {
    const scored = commands.map((c) => ({ c, s: rank(c, words) })).filter((x) => x.s > 0)
    if (words.length === 0) {
      // An empty query shows a short start: the sidebar pages, then actions.
      return scored.filter((x) => (x.c.group === 'goto' && x.c.key.startsWith('nav:')) || x.c.group === 'actions').map((x) => x.c)
    }
    scored.sort((a, b) => b.s - a.s)
    return scored.map((x) => x.c)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [commands, q])

  const results: Command[] = useMemo(() => {
    if (!searchable) return []
    return (search.data?.results ?? [])
      .filter((r) => can(grants, resultRoute[r.type].module))
      .map((r) => ({
        key: `r:${r.type}:${r.id}`,
        group: 'results' as const,
        label: r.title,
        hint: `${t(`palette.type.${r.type}` as MessageKey)}${r.subtitle ? ` · ${r.subtitle}` : ''}`,
        amount: r.amount ?? undefined,
        run: () => go(resultRoute[r.type].to, { [resultRoute[r.type].param]: r.id }),
      }))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [search.data, searchable, grants, t])

  const groups: Array<{ group: Group; title: MessageKey; items: Command[]; cap: number }> = [
    { group: 'goto', title: 'palette.group.goto', items: staticHits.filter((c) => c.group === 'goto'), cap: words.length ? 8 : 12 },
    { group: 'create', title: 'palette.group.create', items: staticHits.filter((c) => c.group === 'create'), cap: 6 },
    { group: 'actions', title: 'palette.group.actions', items: staticHits.filter((c) => c.group === 'actions'), cap: 8 },
    { group: 'businesses', title: 'palette.group.businesses', items: staticHits.filter((c) => c.group === 'businesses'), cap: 6 },
  ]
  if (words.length > 0) {
    const best = (g: (typeof groups)[number]) => (g.items[0] ? rank(g.items[0], words) : 0)
    groups.sort((a, b) => best(b) - best(a))
  }
  // Documents found in the books lead when nothing else matches by name (an
  // invoice number), and follow the pages and actions otherwise.
  const resultGroup = { group: 'results' as const, title: 'palette.group.results' as MessageKey, items: results, cap: 35 }
  if (staticHits.length === 0) groups.unshift(resultGroup)
  else groups.push(resultGroup)
  const loading = q.length >= 2 && (q !== deferred || search.isFetching)
  const total = groups.reduce((n, g) => n + Math.min(g.items.length, g.cap), 0)

  return (
    <Combobox<Command | null> value={null} onChange={(c) => void c?.run()} immediate>
      <div className="flex items-center gap-2.5 border-b border-border px-4">
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
          <circle cx="7" cy="7" r="4.5" stroke="#8B909A" strokeWidth="1.5" />
          <path d="M10.5 10.5L13 13" stroke="#8B909A" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
        <ComboboxInput
          autoFocus
          className="h-12 min-w-0 flex-1 bg-transparent text-[15px] text-ink outline-none placeholder:text-ink-faint"
          placeholder={t('palette.placeholder')}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          autoComplete="off"
          spellCheck={false}
        />
        {loading && <Spinner size={14} />}
        <kbd className="rounded-[4px] border border-border px-1.5 py-0.5 font-mono text-[11px] text-ink-faint">esc</kbd>
      </div>
      <ComboboxOptions static className="flex-1 overflow-y-auto p-1.5 outline-none empty:hidden">
        {groups.map((g) =>
          g.items.length === 0 ? null : (
            <div key={g.group} className="pb-1">
              <p className="px-2.5 pt-2 pb-1 text-[11px] font-medium tracking-[0.04em] text-ink-faint uppercase">{t(g.title)}</p>
              {g.items.slice(0, g.cap).map((c) => (
                <Row key={c.key} command={c} />
              ))}
            </div>
          ),
        )}
      </ComboboxOptions>
      {loading && results.length === 0 && (
        <div className="flex items-center gap-2 px-4 py-3 text-[13px] text-ink-faint">
          <Spinner size={14} /> {t('palette.searching')}
        </div>
      )}
      {!loading && total === 0 && q && <p className="px-4 py-6 text-center text-[13px] text-ink-faint">{t('palette.empty', { q })}</p>}
      <div className="flex items-center justify-between border-t border-border bg-canvas px-4 py-2 text-[11px] text-ink-faint">
        <span>{t('palette.keys')}</span>
        <span className="font-mono">{isMac ? '⌘K' : 'Ctrl K'}</span>
      </div>
    </Combobox>
  )
}

function Row({ command: c }: { command: Command }) {
  return (
    <ComboboxOption
      value={c}
      className="group flex cursor-pointer items-center gap-3 rounded-[8px] px-2.5 py-2 text-[14px] text-ink data-[focus]:bg-raised"
    >
      <span className="min-w-0 flex-1 truncate">{c.label}</span>
      {c.hint && <span className="max-w-[55%] shrink-0 truncate text-[12px] text-ink-faint">{c.hint}</span>}
      {c.amount && <span className="shrink-0 font-mono text-[12px] text-ink-dim">{formatIDR(c.amount)}</span>}
      <Enter />
    </ComboboxOption>
  )
}

function Enter(): ReactNode {
  return (
    <span className="hidden shrink-0 font-mono text-[11px] text-ink-faint group-data-[focus]:inline" aria-hidden>
      ↵
    </span>
  )
}

