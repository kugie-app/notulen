import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/react'
import { createFileRoute, Link, Outlet, redirect, useLocation, useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { AppSidebar, Button, Dialog, NavIcon, NavItem, NavSection, ProNudge, SearchButton, WorkspaceHeader } from '@notulen/ui'
import { CommandPalette, isMac, usePaletteShortcut } from '../../../components/CommandPalette'
import { BusinessFields, emptyBusiness, type NewBusiness } from '../../../components/BusinessFields'
import { navFor } from '../../../nav'
import { useActions } from '../../../lib/actions'
import { api, isApiError } from '../../../lib/api'
import { can, onlyReimbursements } from '../../../lib/grants'
import { useLedgerSyncInvalidation } from '../../../lib/ledger'
import { useSave } from '../../../lib/mutation'
import { businessQuery, qk, useBusiness, useMe } from '../../../lib/queries'
import { useReimbursementCounts } from '../../../lib/reimbursements'
import { rememberBusiness, requireMe, signOut } from '../../../lib/session'

export const Route = createFileRoute('/b/$businessId')({
  beforeLoad: async ({ context, params, location }) => {
    await requireMe(context.queryClient, location.href)
    try {
      await context.queryClient.ensureQueryData(businessQuery(params.businessId))
    } catch (e) {
      // Not a member (404/403): back to the default business.
      if (isApiError(e) && (e.status === 404 || e.status === 403)) {
        rememberBusiness('')
        throw redirect({ to: '/' })
      }
      throw e
    }
    rememberBusiness(params.businessId)
  },
  component: Shell,
})

function Shell() {
  const { businessId } = Route.useParams()
  const t = useT()
  const me = useMe().data
  const business = useBusiness(businessId).data
  const { locale, setLocale } = useLocale()
  const grants = business?.grants
  const own = onlyReimbursements(grants)
  const openActions = useActions(businessId).data?.length
  const counts = useReimbursementCounts(businessId, can(grants, 'reimbursements')).data
  const countOf = { actions: openActions, approvals: counts?.approvals, reimbursements: (counts?.returned ?? 0) + (counts?.payable ?? 0), purchaseRequests: counts?.returned_purchases }
  // On phones the sidebar is behind a menu button; it closes when the page changes.
  const [menu, setMenu] = useState(false)
  const path = useLocation({ select: (l) => l.pathname })
  useEffect(() => setMenu(false), [path])
  const [palette, setPalette] = usePaletteShortcut()

  // The account's saved language wins when it loads (it is changed in Pengaturan → Akun saya).
  const synced = useRef<string | null>(null)
  useEffect(() => {
    const l = me?.user.locale
    if (l && synced.current !== l) {
      synced.current = l
      if (l !== locale) setLocale(l)
    }
  }, [me?.user.locale, locale, setLocale])

  return (
    <div className="flex h-dvh flex-col overflow-hidden bg-surface md:flex-row">
      <header className="flex h-12 shrink-0 items-center gap-3 border-b border-border bg-canvas px-4 font-sans md:hidden">
        <button type="button" aria-label={t('nav.menu')} aria-expanded={menu} onClick={() => setMenu(true)} className="-ml-2 flex size-9 items-center justify-center rounded-[6px] hover:bg-raised">
          <svg width="18" height="18" viewBox="0 0 16 16" fill="none" aria-hidden>
            <path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
          </svg>
        </button>
        <p className="min-w-0 flex-1 truncate text-[14px] font-semibold text-ink">{business?.name}</p>
      </header>
      {menu && <div className="fixed inset-0 z-30 bg-ink/30 md:hidden" onClick={() => setMenu(false)} />}
      <AppSidebar
        className={menu ? 'max-md:fixed max-md:inset-y-0 max-md:left-0 max-md:z-40 max-md:w-[280px]' : 'max-md:hidden'}
        workspace={<BusinessSwitcher businessId={businessId} />}
        search={<SearchButton label={t('nav.search')} shortcut={isMac ? '⌘K' : 'Ctrl K'} onClick={() => setPalette(true)} />}
        proNudge={
          business && !business.is_pro && can(grants, 'settings') ? (
            <ProNudge
              title={t('pro.nudge.title')}
              body={t('pro.nudge.body')}
              action={
                <Link to="/b/$businessId/settings/plan" params={{ businessId }} className="hover:underline">
                  {t('pro.nudge.action')}
                </Link>
              }
            />
          ) : undefined
        }
        settings={
          can(grants, 'settings') || can(grants, 'users') ? (
            <Link to="/b/$businessId/settings" params={{ businessId }} className="block">
              {({ isActive }) => <NavItem label={t('nav.settings')} active={isActive} icon={<NavIcon name="pengaturan" active={isActive} />} />}
            </Link>
          ) : (
            <Link to="/b/$businessId/settings/me" params={{ businessId }} className="block">
              {({ isActive }) => <NavItem label={t(own ? 'nav.profile' : 'nav.settings')} active={isActive} icon={<NavIcon name="pengaturan" active={isActive} />} />}
            </Link>
          )
        }
      >
        {navFor(grants, counts?.approver ?? false).map((g, gi) => {
          return (
            <div key={gi} className="flex flex-col gap-px">
              {g.label && <NavSection>{t(g.label)}</NavSection>}
              {g.items.map((it) => (
                <Link key={it.to} to={it.to} params={{ businessId }} activeOptions={{ exact: it.exact }} className="block">
                  {({ isActive }) => (
                    <NavItem
                      label={t(it.label)}
                      active={isActive}
                      icon={<NavIcon name={it.icon} active={isActive} />}
                      count={it.count && countOf[it.count] ? String(countOf[it.count]) : undefined}
                    />
                  )}
                </Link>
              ))}
            </div>
          )
        })}
      </AppSidebar>
      <main className="flex min-w-0 flex-1 flex-col overflow-y-auto">
        {me && !me.user.email_verified && <VerifyBanner />}
        <LedgerSync businessId={businessId} enabled={can(grants, 'ledger')} />
        <Outlet />
      </main>
      <CommandPalette businessId={businessId} open={palette} onClose={() => setPalette(false)} />
    </div>
  )
}

function LedgerSync({ businessId, enabled }: { businessId: string; enabled: boolean }) {
  return enabled ? <LedgerSyncOn businessId={businessId} /> : null
}
function LedgerSyncOn({ businessId }: { businessId: string }) {
  useLedgerSyncInvalidation(businessId)
  return null
}

function VerifyBanner() {
  const t = useT()
  const resend = useSave({ mutationFn: () => api.post('/auth/resend-verification'), success: 'auth.verify.resent', failureTitle: 'error.title' })
  return (
    <div className="flex items-center justify-between gap-4 border-b border-warning/20 bg-warning-tint px-8 py-2 font-sans text-[13px] text-warning">
      <span>{t('auth.verify.banner')}</span>
      <button type="button" className="font-medium hover:underline" disabled={resend.isPending || resend.isSuccess} onClick={() => resend.mutate()}>
        {resend.isSuccess ? t('auth.verify.resent') : t('auth.verify.resend')}
      </button>
    </div>
  )
}

function BusinessSwitcher({ businessId }: { businessId: string }) {
  const t = useT()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const me = useMe().data
  const business = useBusiness(businessId).data
  const [creating, setCreating] = useState(false)
  const planLabel = business ? (business.is_pro ? t('plan.pro') : t('plan.free')) : ''
  const item = 'flex w-full items-center gap-2 rounded-[6px] px-2.5 py-2 text-left text-[13px] text-ink data-[focus]:bg-raised'
  return (
    <>
      <Menu>
        <MenuButton className="w-full rounded-[6px] outline-none hover:bg-raised/60 data-[open]:bg-raised/60">
          <WorkspaceHeader name={business?.name ?? '…'} plan={planLabel} logo={business?.logo_url} />
        </MenuButton>
        <MenuItems anchor="bottom start" className="z-50 flex w-[232px] flex-col rounded-[10px] border border-border bg-surface p-1.5 font-sans shadow-[var(--shadow-pop)] outline-none [--anchor-gap:4px]">
          <p className="px-2.5 pt-1.5 pb-1 text-[11px] font-medium tracking-[0.04em] text-ink-faint uppercase">{t('switcher.businesses')}</p>
          {me?.businesses.map((b) => (
            <MenuItem key={b.id}>
              <Link to="/b/$businessId" params={{ businessId: b.id }} className={item}>
                <span className="flex-1 truncate">{b.name}</span>
                {b.id === businessId && <span className="text-ink-faint">✓</span>}
              </Link>
            </MenuItem>
          ))}
          <MenuItem as="button" type="button" className={item} onClick={() => setCreating(true)}>
            {t('switcher.add')}
          </MenuItem>
          <MenuItem>
            <Link to="/portfolio" className={item}>
              {t('switcher.portfolio')}
            </Link>
          </MenuItem>
          <div className="mx-1 my-1.5 h-px bg-border" />
          <p className="truncate px-2.5 pb-1 text-[12px] text-ink-faint">{me?.user.email}</p>
          <MenuItem>
            <Link to="/b/$businessId/settings/me" params={{ businessId }} className={item}>
              {t('switcher.account')}
            </Link>
          </MenuItem>
          {me?.user.is_admin && (
            <MenuItem>
              <Link to="/admin" className={item}>
                {t('switcher.admin')}
              </Link>
            </MenuItem>
          )}
          <MenuItem
            as="button"
            type="button"
            className={item}
            onClick={async () => {
              await signOut(qc)
              await navigate({ to: '/auth/sign-in' })
            }}
          >
            {t('switcher.signOut')}
          </MenuItem>
        </MenuItems>
      </Menu>
      <NewBusinessDialog open={creating} onClose={() => setCreating(false)} />
    </>
  )
}

function NewBusinessDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const [b, setB] = useState<NewBusiness>(emptyBusiness)
  const save = useSave({
    mutationFn: (v: NewBusiness, ctx) => api.post<{ id: string }>('/businesses', { ...v, locale }, ctx),
    invalidate: () => [qk.me],
    onSuccess: (r) => {
      onClose()
      setB(emptyBusiness)
      void navigate({ to: '/b/$businessId', params: { businessId: r.id } })
    },
  })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('business.create.title')}
      description={t('business.create.subtitle')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('business.create.submit')} loading={save.isPending} onClick={() => save.mutate(b)} />
        </>
      }
    >
      <BusinessFields value={b} onChange={setB} errors={save.fieldErrors} />
    </Dialog>
  )
}
