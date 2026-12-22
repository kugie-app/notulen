import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import {
  Amount,
  Badge,
  Breadcrumb,
  Button,
  Card,
  DateRangePicker,
  Dialog,
  EmptyState,
  formatIDR,
  PageContent,
  PageHeading,
  PageSpinner,
  Table,
  TBody,
  TD,
  TH,
  THead,
  toCents,
  TopBar,
  TR,
} from '@notulen/ui'
import { ContactDrawer, txTypeLabel } from '../../../../components/ContactDrawer'
import { SupplierStatement } from '../../../../components/purchases/SupplierStatement'
import { CustomerStatement } from '../../../../components/CustomerStatement'
import { api, biz } from '../../../../lib/api'
import { contactKeys, contactKind, contactToInput, formatTaxNumber, useContact, useContactBalance, useContactLedger, type Contact } from '../../../../lib/contacts'
import { rangeSearch, withMonthDefault } from '../../../../lib/dates'
import { can } from '../../../../lib/grants'
import { sourceKey } from '../../../../lib/ledger'
import { useSave } from '../../../../lib/mutation'
import { ContactCreateMenu } from '../../../../components/CreateMenu'
import { useBusiness } from '../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/contacts/$contactId')({
  validateSearch: rangeSearch,
  component: ContactPage,
})

function ContactPage() {
  const { businessId, contactId } = Route.useParams()
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const navigate = useNavigate({ from: Route.fullPath })
  const { data: c, isPending, error } = useContact(businessId, contactId)
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const archive = useSave({
    mutationFn: (v: Contact) => api.put<Contact>(biz(businessId, `/contacts/${v.id}`), { ...contactToInput(v), is_archived: !v.is_archived }),
    optimistic: { queryKey: () => contactKeys.one(businessId, contactId), update: (old) => (old ? { ...(old as Contact), is_archived: !(old as Contact).is_archived } : old) },
    invalidate: () => [contactKeys.all(businessId)],
    success: (r) => (r.is_archived ? t('contacts.archivedToast') : t('contacts.restoredToast')),
  })
  const remove = useSave({
    mutationFn: () => api.delete(biz(businessId, `/contacts/${contactId}`)),
    invalidate: () => [contactKeys.all(businessId)],
    success: 'contacts.deleted',
    onSuccess: () => void navigate({ to: '/b/$businessId/contacts', params: { businessId } }),
  })
  const inUse = (remove.error as { code?: string } | null)?.code === 'contact_in_use'

  const crumb = (
    <Breadcrumb
      items={[
        <Link key="c" to="/b/$businessId/contacts" params={{ businessId }} className="hover:text-ink">
          {t('nav.contacts')}
        </Link>,
        c?.name ?? '…',
      ]}
    />
  )
  if (isPending || error || !c) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent>{isPending ? <PageSpinner /> : <EmptyState title={t('error.title')} description={t('error.loadFailed')} />}</PageContent>
      </>
    )
  }

  const kind = contactKind(c)
  return (
    <>
      <TopBar
        title={crumb}
        actions={
          <>
            {can(grants, 'contacts', 'delete') && <Button variant="ghost" size="sm" label={t('common.delete')} onClick={() => (remove.reset(), setDeleting(true))} />}
            {can(grants, 'contacts', 'edit') && (
              <Button variant="secondary" size="sm" label={c.is_archived ? t('contacts.restore') : t('contacts.archive')} loading={archive.isPending} onClick={() => archive.mutate(c)} />
            )}
            {can(grants, 'contacts', 'edit') && <Button variant="secondary" size="sm" label={t('common.edit')} onClick={() => setEditing(true)} />}
            <ContactCreateMenu businessId={businessId} contact={c} />
          </>
        }
      />
      <PageContent>
        <PageHeading
          title={
            <span className="flex items-center gap-3">
              {c.name}
              <Badge tone={kind === 'foreign' ? 'warning' : 'neutral'}>{t(`ui.contact.${kind}`)}</Badge>
              {c.is_archived && <Badge tone="faint">{t('contacts.archived')}</Badge>}
            </span>
          }
          subtitle={[c.code, c.company && c.company !== c.name ? c.company : ''].filter(Boolean).join(' · ')}
        />
        <Balances businessId={businessId} contact={c} />
        <div className="grid grid-cols-2 gap-6 max-[1180px]:grid-cols-1">
          <Details contact={c} />
          <TaxDetails contact={c} />
        </div>
        <ContactLedgerCard businessId={businessId} contactId={contactId} />
        {c.is_supplier && can(grants, 'purchases', 'view') && <SupplierStatement businessId={businessId} supplierId={c.id} />}
        {c.is_customer && can(grants, 'sales') && <CustomerStatement businessId={businessId} contactId={contactId} name={c.name} />}
      </PageContent>
      <ContactDrawer businessId={businessId} open={editing} onClose={() => setEditing(false)} contact={c} />
      <Dialog
        open={deleting}
        onClose={() => setDeleting(false)}
        size="sm"
        title={t('contacts.delete.title', { name: c.name })}
        description={inUse ? t('error.contact_in_use') : t('contacts.delete.body')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setDeleting(false)} />
            {inUse ? (
              !c.is_archived && (
                <Button
                  label={t('contacts.archive')}
                  onClick={() => {
                    setDeleting(false)
                    archive.mutate(c)
                  }}
                />
              )
            ) : (
              <Button variant="danger" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate()} />
            )}
          </>
        }
      />
    </>
  )
}

function Figure({ label, children, hint }: { label: ReactNode; children: ReactNode; hint?: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-1 flex-col gap-1 rounded-[10px] border border-border px-5 py-4">
      <p className="text-[13px] text-ink-dim">{label}</p>
      <div className="text-[20px] font-semibold tracking-[-0.02em] text-ink">{children}</div>
      {hint && <p className="text-[12px] text-ink-faint">{hint}</p>}
    </div>
  )
}

function Balances({ businessId, contact }: { businessId: string; contact: Contact }) {
  const t = useT()
  const { data, isPending, error } = useContactBalance(businessId, contact.id)
  const v = (x: string | undefined) => (isPending ? <span className="text-ink-faint">…</span> : error || x === undefined ? '–' : <Amount value={x} colorNegative />)
  const limit = toCents(contact.credit_limit) ?? 0n
  const over = limit > 0n && (toCents(data?.receivable) ?? 0n) > limit
  return (
    <div className="flex gap-4">
      <Figure label={t('contacts.balance.receivable')} hint={limit > 0n ? <span className={over ? 'text-negative' : undefined}>{t('contacts.balance.limit', { limit: formatIDR(contact.credit_limit) })}</span> : undefined}>
        {v(data?.receivable)}
      </Figure>
      <Figure label={t('contacts.balance.payable')}>{v(data?.payable)}</Figure>
      <Figure label={t('contacts.balance.net')} hint={t('contacts.balance.netHint')}>
        {v(data?.net)}
      </Figure>
    </div>
  )
}

function InfoRow({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <div className="flex gap-4 border-b border-border px-5 py-2.5 text-[13px] last:border-b-0">
      <p className="w-40 shrink-0 text-ink-dim">{label}</p>
      <div className="min-w-0 flex-1 text-ink [overflow-wrap:anywhere]">{children || <span className="text-ink-faint">–</span>}</div>
    </div>
  )
}

function address(...parts: string[]) {
  return parts.filter(Boolean).join(', ')
}

function Details({ contact: c }: { contact: Contact }) {
  const t = useT()
  const types = [c.is_customer && t('contacts.type.customer'), c.is_supplier && t('contacts.type.supplier'), c.is_employee && t('contacts.type.employee')].filter(Boolean).join(', ')
  return (
    <Card title={t('contacts.form.identity')}>
      <InfoRow label={t('contacts.type')}>{types}</InfoRow>
      <InfoRow label={t('contacts.emails')}>{(c.emails ?? []).join(', ')}</InfoRow>
      <InfoRow label={t('contacts.phones')}>{(c.phones ?? []).join(', ')}</InfoRow>
      <InfoRow label={t('contacts.billingAddress')}>{address(c.billing_address, c.billing_city, c.billing_postal_code)}</InfoRow>
      <InfoRow label={t('contacts.shippingAddress')}>{address(c.shipping_address, c.shipping_city, c.shipping_postal_code)}</InfoRow>
      {c.notes && <InfoRow label={t('contacts.notes')}>{c.notes}</InfoRow>}
    </Card>
  )
}

function TaxDetails({ contact: c }: { contact: Contact }) {
  const t = useT()
  return (
    <Card title={t('contacts.form.tax')}>
      {c.is_foreign ? (
        <>
          <InfoRow label={t('contacts.country')}>{c.country_code}</InfoRow>
          <InfoRow label={t('contacts.foreignTaxId')}>{c.tax_id_number}</InfoRow>
        </>
      ) : (
        <>
          <InfoRow label={t(`contacts.taxIdType.${c.tax_id_type}`)}>
            <span className="font-mono">{formatTaxNumber(c.tax_id_number)}</span>
          </InfoRow>
          <InfoRow label={t('contacts.taxpayerName')}>{c.taxpayer_name}</InfoRow>
          <InfoRow label={t('contacts.nitku')}>
            <span className="font-mono">{formatTaxNumber(c.nitku)}</span>
          </InfoRow>
          <InfoRow label={t('contacts.isPkp')}>{c.is_pkp ? [t('contacts.yes'), c.nppkp].filter(Boolean).join(' · ') : t('contacts.no')}</InfoRow>
          {!c.tax_address_same && <InfoRow label={t('contacts.taxAddress')}>{c.tax_address}</InfoRow>}
        </>
      )}
      {c.is_customer && (
        <InfoRow label={t('contacts.salesDefaults')}>
          {txTypeLabel(t, c.sales_transaction_type)}
          {!c.is_foreign && ` · ${t('contacts.code.short')} ${c.sales_transaction_code}`}
        </InfoRow>
      )}
      {c.is_supplier && (
        <InfoRow label={t('contacts.purchaseDefaults')}>
          {txTypeLabel(t, c.purchase_transaction_type)}
          {!c.is_foreign && ` · ${t('contacts.code.short')} ${c.purchase_transaction_code}`}
        </InfoRow>
      )}
      <InfoRow label={t('contacts.paymentTerms')}>
        {t('contacts.termsValue', { days: c.payment_terms_days })}
        {c.prices_include_tax ? ` · ${t('contacts.pricesIncludeTax')}` : ''}
      </InfoRow>
    </Card>
  )
}

function ContactLedgerCard({ businessId, contactId }: { businessId: string; contactId: string }) {
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const { from, to } = withMonthDefault(Route.useSearch())
  const ledger = useContactLedger(businessId, contactId, from, to)
  const lines = ledger.data?.lines ?? []
  return (
    <Card title={t('contacts.ledger')} meta={<DateRangePicker value={{ from, to }} onChange={(r) => void navigate({ search: r })} />}>
      {ledger.isPending ? (
        <PageSpinner />
      ) : ledger.error ? (
        <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
      ) : (
        <Table>
          <THead>
            <tr>
              <TH className="w-24">{t('ledger.date')}</TH>
              <TH className="w-40">{t('ledger.number')}</TH>
              <TH>{t('ledger.description')}</TH>
              <TH align="right" className="w-36">
                {t('ledger.debit')}
              </TH>
              <TH align="right" className="w-36">
                {t('ledger.credit')}
              </TH>
              <TH align="right" className="w-40">
                {t('ledger.balance')}
              </TH>
            </tr>
          </THead>
          <TBody>
            <TR className="bg-canvas/50">
              <TD muted className="text-[13px]">
                {formatDate(from, locale, 'short')}
              </TD>
              <TD />
              <TD muted>{t('ledger.opening')}</TD>
              <TD />
              <TD />
              <TD align="right" mono>
                <Amount value={ledger.data?.opening ?? '0'} colorNegative />
              </TD>
            </TR>
            {lines.length === 0 && (
              <TR>
                <TD colSpan={6} muted className="text-center text-[13px]">
                  {t('contacts.ledger.empty')}
                </TD>
              </TR>
            )}
            {lines.map((l, i) => (
              <TR key={`${l.entry_id}-${i}`} onClick={() => void navigate({ to: '/b/$businessId/accounting/journals/$journalId', params: { businessId, journalId: l.entry_id } })}>
                <TD muted className="text-[13px]">
                  {formatDate(l.date, locale, 'short')}
                </TD>
                <TD mono muted>
                  {l.source_number || l.number}
                </TD>
                <TD className="text-[13px]">
                  <span className="block max-w-[420px] truncate">
                    {l.description || l.memo || t(`source.${sourceKey(l.source_type)}`)}
                    <span className="text-ink-faint"> · {l.account_code} {l.account_name}</span>
                  </span>
                </TD>
                <TD align="right" mono>
                  {toCents(l.debit) ? <Amount value={l.debit} symbol={false} /> : ''}
                </TD>
                <TD align="right" mono>
                  {toCents(l.credit) ? <Amount value={l.credit} symbol={false} /> : ''}
                </TD>
                <TD align="right" mono>
                  <Amount value={l.balance} symbol={false} colorNegative />
                </TD>
              </TR>
            ))}
            <TR className="bg-canvas/50 font-medium">
              <TD />
              <TD />
              <TD className="text-[13px] font-medium">{t('contacts.ledger.closing')}</TD>
              <TD />
              <TD />
              <TD align="right" mono>
                <Amount value={ledger.data?.closing ?? '0'} colorNegative />
              </TD>
            </TR>
          </TBody>
        </Table>
      )}
    </Card>
  )
}
