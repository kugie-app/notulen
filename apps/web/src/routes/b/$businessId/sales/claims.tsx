import { useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Badge, Button, formatIDR, PageContent, Tabs, TopBar } from '@notulen/ui'
import { AcceptClaimDialog } from '../../../../components/SalesDialogs'
import { ConfirmDialog, DocStatusBadge, ListShell, ProofLink } from '../../../../components/SalesShared'
import { api, biz } from '../../../../lib/api'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { useBusiness } from '../../../../lib/queries'
import { salesKeys, useClaims, type ClaimStatus, type PaymentClaim } from '../../../../lib/sales'

type Tab = ClaimStatus | 'all'
const TABS: Tab[] = ['pending', 'accepted', 'rejected', 'all']

export const Route = createFileRoute('/b/$businessId/sales/claims')({
  validateSearch: (s: Record<string, unknown>): { status?: Tab } => ({ status: TABS.includes(s.status as Tab) && s.status !== 'pending' ? (s.status as Tab) : undefined }),
  component: ClaimsPage,
})

/**
 * Klaim pembayaran: customers who pressed "Saya sudah bayar" on the public
 * invoice page. Accepting records the payment; rejecting tells nobody but
 * keeps the reason.
 */
function ClaimsPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const tab = search.status ?? 'pending'
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const canEdit = can(grants, 'sales', 'edit')
  const list = useClaims(businessId, tab === 'all' ? '' : tab)
  const [accept, setAccept] = useState<PaymentClaim | null>(null)
  const [reject, setReject] = useState<PaymentClaim | null>(null)
  const rej = useSave({
    mutationFn: (v: { id: string; reason: string }, ctx) => api.post(biz(businessId, `/sales/payment-claims/${v.id}/reject`), { reason: v.reason }, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'actions']],
    success: 'sales.claim.rejected',
    onSuccess: () => setReject(null),
  })
  const rows = list.data ?? []
  return (
    <>
      <TopBar title={t('sales.claims')} />
      <PageContent>
        <p className="max-w-[640px] text-[13px] leading-5 text-ink-dim">{t('sales.claim.intro')}</p>
        <Tabs value={tab} onChange={(v) => void navigate({ search: { status: v === 'pending' ? undefined : v }, replace: true })} options={TABS.map((s) => ({ value: s, label: t(`sales.claim.tab.${s}`) }))} />
        <ListShell pending={list.isPending} error={list.error} empty={rows.length === 0} emptyTitle={t(tab === 'pending' ? 'sales.claim.emptyPending' : 'sales.claim.empty')}>
          {rows.map((c) => (
            <div key={c.id} className="flex flex-wrap items-start gap-4 border-b border-border px-5 py-4 last:border-b-0">
              <div className="flex min-w-[260px] flex-1 flex-col gap-1">
                <div className="flex items-center gap-2">
                  <Link to="/b/$businessId/sales/invoices/$invoiceId" params={{ businessId, invoiceId: c.invoice_id }} className="font-mono text-[13px] text-ink hover:underline">
                    {c.invoice_number}
                  </Link>
                  <span className="text-[14px] text-ink">{c.contact_name}</span>
                  {c.status === 'pending' ? <Badge status="claimed" label={t('sales.status.awaiting_bank')} /> : <DocStatusBadge status={c.status} />}
                </div>
                <p className="text-[13px] text-ink-dim">{t('sales.claim.says', { payer: c.payer_name, amount: formatIDR(c.amount), date: formatDate(c.paid_date, locale) })}</p>
                {c.note && <p className="text-[13px] text-ink">“{c.note}”</p>}
                {c.reject_reason && <p className="text-[12px] text-ink-faint">{t('sales.claim.rejectedBecause', { reason: c.reject_reason })}</p>}
                <p className="text-[12px] text-ink-faint">{t('sales.claim.sentAt', { date: formatDate(c.created_at.slice(0, 10), locale) })}</p>
              </div>
              <div className="flex items-center gap-3">
                {c.has_proof && <ProofLink businessId={businessId} claimId={c.id} />}
                <p className="font-mono text-[15px] font-medium text-ink">{formatIDR(c.amount)}</p>
                {c.status === 'pending' && canEdit && (
                  <>
                    <Button size="sm" label={t('sales.claim.accept')} onClick={() => setAccept(c)} />
                    <Button size="sm" variant="ghost" label={t('sales.claim.reject')} onClick={() => setReject(c)} />
                  </>
                )}
                {c.payment_id && (
                  <Link to="/b/$businessId/sales/payments/$paymentId" params={{ businessId, paymentId: c.payment_id }} className="text-[13px] text-ink-dim hover:text-ink">
                    {t('sales.claim.payment')} →
                  </Link>
                )}
              </div>
            </div>
          ))}
        </ListShell>
      </PageContent>
      {accept && <AcceptClaimDialog businessId={businessId} claim={accept} open onClose={() => setAccept(null)} />}
      <ConfirmDialog
        open={Boolean(reject)}
        onClose={() => setReject(null)}
        title={t('sales.claim.rejectTitle')}
        body={t('sales.claim.rejectBody')}
        reason={t('sales.claim.reason')}
        confirm={t('sales.claim.reject')}
        pending={rej.isPending}
        onConfirm={(reason) => reject && rej.mutate({ id: reject.id, reason })}
      />
    </>
  )
}
