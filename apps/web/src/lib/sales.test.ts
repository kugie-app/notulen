import { describe, expect, it } from 'vitest'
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
