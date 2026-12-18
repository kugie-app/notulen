import type { ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { NotulenMark } from './NotulenMark'

export interface InvoiceDocumentProps {
  /** FAKTUR, PENAWARAN, ... */
  title?: ReactNode
  number: ReactNode
  /** "Terbit 18 Des 2026 · jatuh tempo 17 Jan 2027" */
  dates?: ReactNode
  business: { name: ReactNode; legalName?: ReactNode; lines?: ReactNode[]; logo?: ReactNode }
  billTo: { name: ReactNode; lines?: ReactNode[] }
  lines: Array<{ key: string; name: ReactNode; qty: ReactNode; price: ReactNode; total: ReactNode }>
  totals: Array<{ label: ReactNode; value: ReactNode }>
  grandTotal: ReactNode
  payment?: ReactNode
  /** Free plan footer "Dibuat dengan Notulen". Pro can hide it */
  poweredBy?: boolean
}

/**
 * Paper InvoiceDocument: the printable invoice. Colours are fixed by Notulen
 * (they print the same everywhere); only the logo belongs to the business.
 */
export function InvoiceDocument({ title, number, dates, business, billTo, lines, totals, grandTotal, payment, poweredBy = true }: InvoiceDocumentProps) {
  const t = useT()
  const ink = '#0C0A08'
  const ash = '#6D6C6B'
  return (
    <div className="flex w-[560px] flex-col gap-6 rounded-[4px] border border-[#E5E7EB] bg-white px-10 pt-9 pb-7 font-sans" style={{ color: ink }}>
      <div className="flex items-start justify-between">
        <div className="flex flex-col gap-2.5">
          {business.logo}
          <div className="flex flex-col gap-0.5 text-[11px] leading-[15px]" style={{ color: ash }}>
            <p className="text-[12px] font-medium" style={{ color: ink }}>
              {business.legalName ?? business.name}
            </p>
            {business.lines?.map((l, i) => <p key={i}>{l}</p>)}
          </div>
        </div>
        <div className="flex flex-col items-end gap-1">
          <p className="text-[20px] font-semibold tracking-[0.04em]">{title ?? t('ui.invoice.title')}</p>
          <p className="font-mono text-[12px]">{number}</p>
          {dates && <p className="text-[11px]" style={{ color: ash }}>{dates}</p>}
        </div>
      </div>
      <div className="flex flex-col gap-0.5 text-[11px] leading-[15px]" style={{ color: ash }}>
        <p className="text-[10px] tracking-[0.06em] text-[#9A9896] uppercase">{t('ui.invoice.billTo')}</p>
        <p className="text-[13px] font-medium" style={{ color: ink }}>
          {billTo.name}
        </p>
        {billTo.lines?.map((l, i) => <p key={i}>{l}</p>)}
      </div>
      <div className="flex flex-col">
        <div className="flex gap-3 pb-2 text-[10px] tracking-[0.04em] text-[#9A9896] uppercase" style={{ borderBottom: `1.5px solid ${ink}` }}>
          <p className="flex-1">{t('ui.invoice.item')}</p>
          <p className="w-[60px] text-right">{t('ui.invoice.qty')}</p>
          <p className="w-[90px] text-right">{t('ui.invoice.price')}</p>
          <p className="w-[100px] text-right">{t('ui.invoice.total')}</p>
        </div>
        {lines.map((l) => (
          <div key={l.key} className="flex gap-3 border-b border-[#E5E7EB] py-2.5 text-[12px]">
            <p className="flex-1">{l.name}</p>
            <p className="w-[60px] text-right" style={{ color: ash }}>{l.qty}</p>
            <p className="w-[90px] text-right font-mono text-[11px]" style={{ color: ash }}>{l.price}</p>
            <p className="w-[100px] text-right font-mono text-[11px]">{l.total}</p>
          </div>
        ))}
      </div>
      <div className="flex w-60 flex-col gap-1.5 self-end">
        {totals.map((r, i) => (
          <div key={i} className="flex justify-between text-[11px]" style={{ color: ash }}>
            <p>{r.label}</p>
            <p className="font-mono">{r.value}</p>
          </div>
        ))}
        <div className="flex justify-between pt-2 text-[13px] font-semibold" style={{ borderTop: `1px solid ${ink}` }}>
          <p>{t('ui.invoice.total')}</p>
          <p className="font-mono">{grandTotal}</p>
        </div>
      </div>
      {payment && (
        <div className="flex flex-col gap-0.5 rounded-[6px] bg-[#F4F2F0] px-3 py-2.5 text-[11px] leading-[15px]" style={{ color: ash }}>
          <p className="font-medium" style={{ color: ink }}>
            {t('ui.invoice.payment')}
          </p>
          <p>{payment}</p>
        </div>
      )}
      {poweredBy && (
        <div className="flex items-center justify-center gap-1.5 pt-1">
          <NotulenMark size={12} />
          <p className="text-[10px] text-[#9A9896]">{t('ui.invoice.poweredBy')}</p>
        </div>
      )}
    </div>
  )
}
