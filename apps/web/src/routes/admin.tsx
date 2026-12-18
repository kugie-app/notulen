import { createFileRoute, Link, redirect } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Badge, Button, DateInput, Dialog, EmptyState, PageContent, PageHeading, PageSpinner, SearchField, SegmentedControl, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { api } from '../lib/api'
import { useSave } from '../lib/mutation'
import { qk, useAdminBusinesses } from '../lib/queries'
import { lastBusiness, requireMe } from '../lib/session'
import type { AdminBusiness } from '../lib/types'

export const Route = createFileRoute('/admin')({
  beforeLoad: async ({ context, location }) => {
    const me = await requireMe(context.queryClient, location.href)
    if (!me.user.is_admin) throw redirect({ to: '/' })
    return { me }
  },
  component: Admin,
})

/** Notulen staff console: every business with its lead answers and usage; Pro is switched on here. */
function Admin() {
  const t = useT()
  const { locale } = useLocale()
  const { me } = Route.useRouteContext()
  const { data, isPending } = useAdminBusinesses(true)
  const [query, setQuery] = useState('')
  const [editing, setEditing] = useState<AdminBusiness | null>(null)
  const back = lastBusiness(me)
  const q = query.trim().toLowerCase()
  const rows = (data ?? []).filter((b) => !q || b.name.toLowerCase().includes(q) || (b.owner_email ?? '').toLowerCase().includes(q))

  return (
    <div className="flex min-h-screen flex-col bg-surface">
      <TopBar
        title={t('admin.title')}
        actions={
          back && (
            <Link to="/b/$businessId" params={{ businessId: back }} className="text-[13px] text-ink-dim hover:text-ink">
              {t('admin.back')}
            </Link>
          )
        }
      />
      <PageContent>
        <PageHeading
          title={t('admin.businesses')}
          subtitle={t('admin.count', { count: String(data?.length ?? 0) })}
          actions={<SearchField className="w-72" shortcut="" placeholder={t('admin.search')} value={query} onChange={(e) => setQuery(e.target.value)} />}
        />
        <div className="overflow-hidden rounded-[10px] border border-border">
          {isPending ? (
            <PageSpinner />
          ) : rows.length === 0 ? (
            <EmptyState title={t('admin.empty')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>{t('admin.business')}</TH>
                  <TH>{t('admin.lead')}</TH>
                  <TH align="right">{t('admin.members')}</TH>
                  <TH align="right">{t('admin.entries')}</TH>
                  <TH>{t('admin.lastActivity')}</TH>
                  <TH>{t('admin.plan')}</TH>
                  <TH />
                </tr>
              </THead>
              <TBody>
                {rows.map((b) => (
                  <TR key={b.id}>
                    <TD>
                      <p className="text-[14px] font-medium text-ink">{b.name}</p>
                      <p className="text-[12px] text-ink-faint">
                        {b.owner_email ?? '–'} · {formatDate(b.created_at, locale)}
                      </p>
                    </TD>
                    <TD muted className="text-[12px]">
                      {[b.sells && t(`business.sells.${b.sells}` as 'business.sells.goods'), b.team_size && t(`business.teamSize.${b.team_size}` as 'business.teamSize.1'), b.revenue_band && t(`business.revenue.${b.revenue_band}` as 'business.revenue.<500jt')]
                        .filter(Boolean)
                        .join(' · ') || '–'}
                    </TD>
                    <TD align="right" mono>
                      {b.members}
                    </TD>
                    <TD align="right" mono>
                      {b.entries}
                    </TD>
                    <TD muted className="text-[13px]">
                      {b.last_activity ? formatDate(b.last_activity, locale, 'dateTime') : '–'}
                    </TD>
                    <TD>
                      {b.plan === 'pro' ? (
                        <Badge tone="positive">{b.plan_until ? t('admin.proUntil', { date: formatDate(b.plan_until, locale) }) : t('plan.pro')}</Badge>
                      ) : (
                        <Badge tone="neutral">{t('plan.free')}</Badge>
                      )}
                    </TD>
                    <TD align="right">
                      <Button size="sm" variant="ghost" label={t('admin.setPlan')} onClick={() => setEditing(b)} />
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </div>
      </PageContent>
      <PlanDialog business={editing} onClose={() => setEditing(null)} />
    </div>
  )
}

function PlanDialog({ business, onClose }: { business: AdminBusiness | null; onClose: () => void }) {
  const t = useT()
  const [plan, setPlan] = useState<'free' | 'pro'>('pro')
  const [until, setUntil] = useState('')
  const [seen, setSeen] = useState<string | null>(null)
  if (business && seen !== business.id) {
    setSeen(business.id)
    setPlan(business.plan)
    setUntil(business.plan_until?.slice(0, 10) ?? '')
  }
  const save = useSave({
    mutationFn: (v: { id: string; plan: 'free' | 'pro'; until: string }) =>
      api.put(`/admin/businesses/${v.id}/plan`, { plan: v.plan, until: v.plan === 'pro' && v.until ? `${v.until}T23:59:59+07:00` : null }),
    optimistic: {
      queryKey: () => qk.admin,
      update: (old, v) => ((old as AdminBusiness[] | undefined) ?? []).map((b) => (b.id === v.id ? { ...b, plan: v.plan, plan_until: v.plan === 'pro' && v.until ? v.until : null } : b)),
    },
    success: 'admin.saved',
    onSuccess: onClose,
  })
  return (
    <Dialog
      open={Boolean(business)}
      onClose={onClose}
      size="sm"
      title={t('admin.setPlan')}
      description={business?.name}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} onClick={() => business && save.mutate({ id: business.id, plan, until })} />
        </>
      }
    >
      <SegmentedControl
        className="self-start"
        value={plan}
        onChange={setPlan}
        options={[
          { value: 'free', label: t('plan.free') },
          { value: 'pro', label: t('plan.pro') },
        ]}
      />
      {plan === 'pro' && <DateInput label={t('admin.until')} helper={t('admin.until.help')} value={until} onChange={setUntil} />}
    </Dialog>
  )
}
