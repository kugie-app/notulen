import { emailEvents } from './sales'
import { describe, expect, it } from 'vitest'
import type { TFunction } from '@notulen/i18n'
import { convertSources, isPositiveQty, pphBaseLeft, settlementEvents, type InvoiceSettlement } from './sales'
import { publicLineAmount } from './publicInvoice'
import { fromTaxValue, taxValue } from '../components/SalesLines'
import { topReceivables } from '../components/SalesDashboard'
import { recentInvoice } from './dashboard'
import { publicStatus } from './publicInvoice'
import {
  addDays,
  allocate,
  calcRequest,
  daysBetween,
  invoiceBadge,
  isBlankLine,
  linesForApi,
  matchesInvoiceTab,
  newLine,
  publicInvoiceUrl,
  roughLineAmount,
  tokenFromPublicUrl,
  withholdingAmount,
  type EditorLine,
  type InvoiceRow,
} from './sales'

const line = (p: Partial<EditorLine>): EditorLine => ({ ...newLine(), ...p })
const doc = { date: '2026-12-18', prices_include_tax: false, transaction_code: '04', discount: { percent: '0', amount: '0' } }

describe('invoice status', () => {
  it('maps statuses to Paper badges', () => {
    expect(invoiceBadge('paid')).toEqual({ status: 'paid' })
    expect(invoiceBadge('overdue')).toEqual({ status: 'overdue' })
    expect(invoiceBadge('awaiting_bank')).toEqual({ status: 'claimed' })
    expect(invoiceBadge('partial')).toEqual({ status: 'due' })
    expect(invoiceBadge('unpaid')).toEqual({ status: 'sent' })
    expect(invoiceBadge('void')).toEqual({ tone: 'faint' })
  })
  it('puts partly paid invoices under the unpaid tab', () => {
    expect(matchesInvoiceTab('partial', 'unpaid')).toBe(true)
    expect(matchesInvoiceTab('unpaid', 'unpaid')).toBe(true)
    expect(matchesInvoiceTab('overdue', 'unpaid')).toBe(false)
    expect(matchesInvoiceTab('void', 'all')).toBe(true)
  })
})

describe('calcRequest', () => {
  it('drops blank lines and sends explicit taxes', () => {
    const req = calcRequest(doc, [line({ description: 'Jasa', qty: '2', unit_price: '1000000', tax_ids: ['ppn'] }), line({})])
    expect(req?.lines).toEqual([{ qty: '2', unit_price: '1000000', discount: { percent: '0', amount: '0' }, tax_ids: ['ppn'], tax_group_id: null }])
    expect(req?.transaction_code).toBe('04')
  })
  it('waits while nothing can be calculated', () => {
    expect(calcRequest(doc, [line({})])).toBeNull()
    expect(calcRequest(doc, [line({ description: 'x', qty: '0', unit_price: '5' })])).toBeNull()
    expect(calcRequest(doc, [line({ description: 'x', qty: 'abc', unit_price: '5' })])).toBeNull()
  })
  it('treats empty numbers as zero', () => {
    const req = calcRequest({ ...doc, discount: { percent: '', amount: '' } }, [line({ description: 'x', qty: '1', unit_price: '' })])
    expect(req?.lines[0]?.unit_price).toBe('0')
    expect(req?.discount).toEqual({ percent: '0', amount: '0' })
  })
})

describe('linesForApi', () => {
  it('keeps saved ids and source links, drops blank rows', () => {
    const out = linesForApi([line({ id: 'l1', item_id: 'i1', order_line_id: 'o1', qty: '3' }), line({})])
    expect(out).toHaveLength(1)
    expect(out[0]).toMatchObject({ id: 'l1', item_id: 'i1', order_line_id: 'o1', qty: '3' })
    expect(isBlankLine(line({ description: '  ' }))).toBe(true)
  })
})

describe('roughLineAmount', () => {
  it('multiplies quantity and price and takes the line discount', () => {
    expect(roughLineAmount('2', '1500000', { percent: '0', amount: '0' })).toBe('3000000.00')
    expect(roughLineAmount('1.5', '1000', { percent: '10', amount: '0' })).toBe('1350.00')
    expect(roughLineAmount('3', '1000', { percent: '0', amount: '500' })).toBe('2500.00')
    expect(roughLineAmount('', '', { percent: '', amount: '' })).toBe('0.00')
  })
})

describe('tax picker value', () => {
  it('round-trips taxes and groups', () => {
    expect(taxValue({ tax_ids: [], tax_group_id: null })).toBe('')
    expect(taxValue({ tax_ids: ['a'], tax_group_id: null })).toBe('t:a')
    expect(taxValue({ tax_ids: ['a', 'b'], tax_group_id: null })).toBe('m:a,b')
    expect(taxValue({ tax_ids: [], tax_group_id: 'g' })).toBe('g:g')
    expect(fromTaxValue('m:a,b')).toEqual({ tax_ids: ['a', 'b'], tax_group_id: null })
    expect(fromTaxValue('g:g')).toEqual({ tax_ids: [], tax_group_id: 'g' })
    expect(fromTaxValue('')).toEqual({ tax_ids: [], tax_group_id: null })
  })
})

describe('dates', () => {
  it('adds days across months and counts them back', () => {
    expect(addDays('2026-12-18', 30)).toBe('2027-01-17')
    expect(daysBetween('2026-12-18', '2027-01-17')).toBe(30)
  })
})

describe('payments', () => {
  it('allocates oldest first until the money runs out', () => {
    const m = allocate('1500', [
      { id: 'a', balance: '1000' },
      { id: 'b', balance: '1000' },
      { id: 'c', balance: '1000' },
    ])
    expect([...m.values()]).toEqual(['1000.00', '500.00', '0.00'])
  })
  it('withholds PPh like the server: floor(base × rate) to whole rupiah', () => {
    expect(withholdingAmount('10000000', '2')).toBe('200000.00')
    expect(withholdingAmount('1234567', '2')).toBe('24691.00')
    expect(withholdingAmount('999', '0.5')).toBe('4.00')
  })
})

describe('public link', () => {
  it('builds and reads /i/<token>', () => {
    expect(publicInvoiceUrl('https://app.example/', 'abc')).toBe('https://app.example/i/abc')
    expect(tokenFromPublicUrl('https://x.test/i/tok123?x=1')).toBe('tok123')
    expect(tokenFromPublicUrl(undefined)).toBe('')
  })
  it('shows paid, claimed or open', () => {
    const inv = (status: string) => ({ invoice: { status } as never, claim_pending: false })
    expect(publicStatus(inv('paid'), true)).toBe('paid')
    expect(publicStatus(inv('unpaid'), true)).toBe('claimed')
    expect(publicStatus({ ...inv('unpaid'), claim_pending: true }, false)).toBe('claimed')
    expect(publicStatus(inv('awaiting_bank'), false)).toBe('claimed')
    expect(publicStatus(inv('overdue'), false)).toBe('open')
  })
})

const row = (p: Partial<InvoiceRow>): InvoiceRow => ({
  id: 'x',
  number: 'INV-1',
  date: '2026-12-01',
  due_date: '2026-12-31',
  contact_id: 'c',
  contact_name: 'PT A',
  reference: '',
  total: '100',
  paid_amount: '0',
  balance: '100',
  state: 'posted',
  status: 'unpaid',
  faktur_number: '',
  ...p,
})

describe('dashboard', () => {
  it('lists overdue receivables first, then the largest', () => {
    const top = topReceivables([
      row({ id: 'small', balance: '50' }),
      row({ id: 'paid', status: 'paid', balance: '0' }),
      row({ id: 'big', balance: '900' }),
      row({ id: 'late', status: 'overdue', balance: '10' }),
    ])
    expect(top.map((r) => r.id)).toEqual(['late', 'big', 'small'])
  })
  it('maps invoice rows for the recent invoices card', () => {
    expect(recentInvoice(row({ status: 'awaiting_bank' })).status).toBe('claimed')
    expect(recentInvoice(row({ status: 'overdue' }))).toMatchObject({ overdue: true, status: 'overdue', due: '2026-12-31', amount: '100' })
  })
})

describe('conversion sources', () => {
  const lines = [{ id: 'a' }, { id: 'b' }, { id: 'c' }]
  it('reads positive quantities', () => {
    expect(isPositiveQty('0.5')).toBe(true)
    expect(isPositiveQty('0.0000')).toBe(false)
    expect(isPositiveQty('-1')).toBe(false)
    expect(isPositiveQty(undefined)).toBe(false)
  })
  it('keeps only lines with something left', () => {
    const got = convertSources(lines, [
      { line_id: 'a', qty: '5', used: '5', remaining: '0' },
      { line_id: 'b', qty: '5', used: '2', remaining: '3' },
    ])
    expect(got).toEqual([{ line: { id: 'b' }, remaining: '3' }])
  })
  it('offers every line when the API sent no progress', () => {
    expect(convertSources(lines, undefined).map((x) => x.remaining)).toEqual([null, null, null])
    expect(convertSources(null, [])).toEqual([])
  })
})

describe('invoice settlements', () => {
  const t = ((k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k)) as unknown as TFunction
  const s = (o: Partial<InvoiceSettlement>): InvoiceSettlement => ({ type: 'payment', id: 'p1', number: 'PAY-1', date: '2026-12-01', amount: '100', withholding: '0', withholding_base: '0', state: 'posted', ...o })
  it('turns settlements into history lines', () => {
    const ev = settlementEvents([s({ withholding: '2', withholding_base: '100' }), s({ type: 'deposit', id: 'd1', state: 'void' }), s({ type: 'claim', state: 'pending' })], t)
    expect(ev[0]).toMatchObject({ to: { kind: 'payment', id: 'p1' }, done: true })
    expect(ev[0]!.detail).toContain('sales.history.withheld')
    expect(ev[1]).toMatchObject({ to: { kind: 'deposit', id: 'd1' }, done: false, detail: 'sales.status.void' })
    expect(ev[2]!.done).toBe(false)
    expect(ev[2]!.to).toBeUndefined()
    expect(settlementEvents(undefined, t)).toEqual([])
  })
  it('leaves the PPh base not yet withheld on live payments', () => {
    expect(pphBaseLeft('1000', [s({ withholding_base: '400' }), s({ withholding_base: '500', state: 'void' }), s({ type: 'return', withholding_base: '100' })])).toBe('600.00')
    expect(pphBaseLeft('1000', [s({ withholding_base: '1500' })])).toBe('0.00')
    expect(pphBaseLeft('1000', undefined)).toBe('1000.00')
  })
})

describe('public invoice lines', () => {
  const l = { total: '111', dpp: '90', subtotal: '100' }
  it('shows the pre-tax subtotal, or the total when prices include tax', () => {
    expect(publicLineAmount(l as never, false)).toBe('100')
    expect(publicLineAmount(l as never, true)).toBe('111')
    expect(publicLineAmount({ ...l, subtotal: undefined } as never, false)).toBe('90')
  })
})

describe('email history', () => {
  const base = { id: '1', to: ['a@example.test'], error: '', created_at: '2026-12-22T01:00:00Z', sent_at: null, automatic: false } as const
  const t = ((k: string) => k) as never
  it('marks sent, queued and failed emails', () => {
    const out = emailEvents(
      [
        { ...base, to: [...base.to], kind: 'invoice', status: 'sent', sent_at: '2026-12-22T01:00:05Z' },
        { ...base, to: [...base.to], kind: 'reminder', status: 'queued', automatic: true },
        { ...base, to: [...base.to], kind: 'receipt', status: 'failed', error: 'rejected' },
      ],
      t,
    )
    expect(out[0]).toEqual({ date: '2026-12-22T01:00:05Z', title: 'sales.history.sent', detail: 'a@example.test', done: true, failed: false })
    expect(out[1]).toMatchObject({ title: 'sales.history.email.autoReminder', done: false, failed: false })
    expect(out[2]).toMatchObject({ title: 'sales.history.email.receipt', done: false, failed: true })
    expect(emailEvents(undefined, t)).toEqual([])
  })
})
