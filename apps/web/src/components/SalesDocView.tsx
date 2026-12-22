import { useMemo } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { formatIDR, fromCents, InvoiceDocument, toCents } from '@notulen/ui'
import { formatTaxNumber } from '../lib/contacts'
import { useUnits } from '../lib/inventory'
import { formatQty } from '../lib/qty'
import { useBusiness } from '../lib/queries'
import type { Invoice, SalesDoc } from '../lib/sales'

const nz = (v: string | undefined) => (toCents(v ?? '0') ?? 0n) !== 0n

/**
 * The printable document (Paper InvoiceDocument) for a quote, order or
 * invoice, built from the saved document: the server's line totals and
 * document taxes as they are.
 */
export function SalesDocView({ businessId, doc, kind, dates }: { businessId: string; doc: SalesDoc; kind: 'quote' | 'order' | 'invoice'; dates?: string }) {
  const t = useT()
  const { locale } = useLocale()
  const business = useBusiness(businessId).data
  const units = useUnits(businessId)
  const unitName = useMemo(() => new Map((units.data ?? []).map((u) => [u.id, u.code || u.name])), [units.data])
  const inv = kind === 'invoice' ? (doc as Invoice) : null
  const code = doc.transaction_code
  const totals: Array<{ label: string; value: string }> = [{ label: t('sales.totals.subtotal'), value: formatIDR(doc.subtotal) }]
  if (nz(doc.discount_total)) totals.push({ label: t('sales.totals.discount'), value: formatIDR(`-${doc.discount_total}`) })
  totals.push({ label: t('sales.totals.dpp'), value: formatIDR(doc.dpp) })
  if (code === '04' && nz(doc.other_dpp)) totals.push({ label: t('sales.totals.otherDpp'), value: formatIDR(doc.other_dpp) })
  totals.push({ label: t('sales.totals.ppn'), value: formatIDR(doc.ppn) })
  if (nz(doc.ppnbm)) totals.push({ label: t('sales.totals.ppnbm'), value: formatIDR(doc.ppnbm) })
  const settings = business?.invoice_settings
  const payment = kind === 'invoice' ? [settings?.payment_instructions, doc.notes].filter(Boolean).join(' · ') : doc.notes
  return (
    <InvoiceDocument
      title={t(kind === 'invoice' ? 'ui.invoice.title' : kind === 'quote' ? 'sales.doc.quoteTitle' : 'sales.doc.orderTitle').toUpperCase()}
      number={doc.number}
      dates={dates}
      business={{
        name: business?.name ?? '',
        logo:
          business?.logo_url && (settings?.show_logo ?? true) ? (
            <img src={business.logo_url} alt="" className="h-[27px] max-w-[220px] self-start object-contain object-left" onError={(e) => (e.currentTarget.hidden = true)} />
          ) : undefined,
        legalName: business?.legal_name || business?.name,
        lines: [[business?.address, business?.city].filter(Boolean).join(', '), business?.npwp ? `NPWP ${formatTaxNumber(business.npwp)}` : ''].filter(Boolean),
      }}
      billTo={{
        name: inv?.buyer_name || doc.contact_name,
        lines: [inv?.buyer_address ?? '', inv?.buyer_tax_id_number ? `${inv.buyer_tax_id_type} ${formatTaxNumber(inv.buyer_tax_id_number)}` : '', inv?.buyer_nitku ? `NITKU ${inv.buyer_nitku}` : ''].filter(Boolean),
      }}
      lines={(doc.lines ?? []).map((l) => ({
        key: l.id,
        name: l.description,
        qty: `${formatQty(l.qty, locale)}${l.unit_id && unitName.get(l.unit_id) ? ' ' + unitName.get(l.unit_id) : ''}`,
        price: formatIDR(l.unit_price, { symbol: false }),
        total: formatIDR(fromLine(l.gross, l.line_discount), { symbol: false }),
      }))}
      totals={totals}
      grandTotal={formatIDR(doc.total)}
      payment={payment || undefined}
      poweredBy={!(business?.is_pro && settings?.hide_notulen_branding)}
    />
  )
}

function fromLine(gross: string, discount: string): string {
  return fromCents((toCents(gross) ?? 0n) - (toCents(discount) ?? 0n))
}

/** "Terbit 18 Des 2026 · jatuh tempo 17 Jan 2027" for an invoice. */
export function useDocDates() {
  const t = useT()
  const { locale } = useLocale()
  return (date: string, label2?: 'due' | 'expiry' | 'expected', date2?: string | null) =>
    [t('sales.doc.issued', { date: formatDate(date, locale) }), date2 && label2 ? t(`sales.doc.${label2}`, { date: formatDate(date2, locale) }) : ''].filter(Boolean).join(' · ')
}
