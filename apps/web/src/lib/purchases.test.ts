import { describe, expect, it } from 'vitest'
import { creditablePpn, differentUnit, receiptUnbilled } from './purchases'
import { billSettlements } from '../components/purchases/BillDetail'
import { addDays, allocationSummary, autoAllocate, pphAmount, billStats, isOverdue, matchesBillTab, remainingQty, statusView, sumMoney } from './purchases'

describe('bill status', () => {
  const today = '2026-12-18'
  it('marks unpaid bills past due as overdue', () => {
    expect(isOverdue({ status: 'open', due_date: '2026-12-17' }, today)).toBe(true)
    expect(isOverdue({ status: 'partial', due_date: '2026-12-18' }, today)).toBe(false)
    expect(isOverdue({ status: 'paid', due_date: '2026-01-01' }, today)).toBe(false)
  })
  it('filters tabs', () => {
    expect(matchesBillTab({ status: 'partial', due_date: null }, 'unpaid', today)).toBe(true)
    expect(matchesBillTab({ status: 'void', due_date: null }, 'unpaid', today)).toBe(false)
    expect(matchesBillTab({ status: 'void', due_date: null }, 'void', today)).toBe(true)
    expect(matchesBillTab({ status: 'open', due_date: '2026-12-01' }, 'overdue', today)).toBe(true)
  })
  it('maps statuses to tones', () => {
    expect(statusView('open')).toEqual({ key: 'open', tone: 'warning' })
    expect(statusView('paid').tone).toBe('positive')
    expect(statusView('void').tone).toBe('faint')
    expect(statusView('open', { overdue: true }).key).toBe('overdue')
    expect(statusView('weird').key).toBe('other')
  })
})

describe('money', () => {
  it('sums decimal strings exactly', () => {
    expect(sumMoney(['0.10', '0.20', null])).toBe('0.30')
  })
  it('computes the stat strip', () => {
    const s = billStats(
      [
        { status: 'open', due_date: '2026-12-10', balance: '100.00', total: '100.00' },
        { status: 'partial', due_date: '2026-12-24', balance: '50.00', total: '80.00' },
        { status: 'open', due_date: '2027-01-30', balance: '10.00', total: '10.00' },
        { status: 'paid', due_date: '2026-12-01', balance: '0', total: '999.00' },
      ],
      '2026-12-18',
    )
    expect(s).toEqual({ unpaid: '160.00', dueWeek: '150.00', overdue: '100.00' })
  })
  it('adds days across months', () => {
    expect(addDays('2026-12-28', 7)).toBe('2027-01-04')
  })
})

describe('allocation', () => {
  const bills = [
    { bill_id: 'b', number: 'TAG-2', due_date: '2026-12-20', balance: '300.00' },
    { bill_id: 'a', number: 'TAG-1', due_date: '2026-12-10', balance: '200.00' },
  ]
  it('pays the oldest due first and keeps the rest as leftover', () => {
    const r = autoAllocate('250.00', bills)
    expect(r.allocations.map((a) => [a.bill_id, a.amount])).toEqual([
      ['a', '200.00'],
      ['b', '50.00'],
    ])
    expect(r.leftover).toBe('0.00')
    expect(autoAllocate('600', bills).leftover).toBe('100.00')
  })
  it('summarises allocations', () => {
    expect(allocationSummary('500.00', [{ amount: '200.00', discount: '5.00' }, { amount: '350.00', discount: '0' }])).toEqual({
      allocated: '550.00',
      discount: '5.00',
      unallocated: '-50.00',
    })
  })
  it('rounds PPh down to a whole rupiah', () => {
    expect(pphAmount('5000000.00', '2')).toBe('100000')
    expect(pphAmount('1234567.89', '1.75')).toBe('21604')
    expect(pphAmount('', '2')).toBe('0')
    expect(pphAmount('100', '')).toBe('0')
  })
  it('computes remaining quantities', () => {
    expect(remainingQty('10.0000', '2.5000')).toBe('7.5')
    expect(remainingQty('3', '5')).toBe('0')
    expect(remainingQty('4', null)).toBe('4')
  })
})

describe('bill list PPN', () => {
  it('adds creditable PPN of live bills', () => {
    expect(creditablePpn([{ status: 'open', ppn: '110' }, { status: 'void', ppn: '50' }, { status: 'paid', ppn: '20', ppn_creditable: false }, { status: 'paid', ppn: '11.5', ppn_creditable: true }, { status: 'draft' }])).toBe('121.50')
  })
})

describe('receipt lines', () => {
  it('prefers the API unbilled quantity', () => {
    expect(receiptUnbilled({ qty: '10', qty_billed: '4', qty_unbilled: '6' })).toBe('6')
    expect(receiptUnbilled({ qty: '10', qty_billed: '4' })).toBe('6')
    expect(receiptUnbilled({ qty: '10', qty_billed: '12', qty_unbilled: '-2' })).toBe('0')
  })
  it('tells when the line is in another unit', () => {
    expect(differentUnit({ qty: '2', base_qty: '24' })).toBe(true)
    expect(differentUnit({ qty: '2', base_qty: '2.0000' })).toBe(false)
    expect(differentUnit({ qty: '2' })).toBe(false)
  })
})

describe('bill settlements', () => {
  it('drops void ones and sorts by date', () => {
    const got = billSettlements({
      settlements: [
        { type: 'return', id: 'r', number: 'R-1', date: '2026-12-05', amount: '5', discount: '0', withheld: '0', state: 'posted' },
        { type: 'payment', id: 'p', number: 'P-1', date: '2026-12-01', amount: '10', discount: '1', withheld: '0', state: 'posted' },
        { type: 'deposit', id: 'd', number: 'D-1', date: '2026-12-02', amount: '3', discount: '0', withheld: '0', state: 'void' },
      ],
    })
    expect(got.map((s) => s.id)).toEqual(['p', 'r'])
    expect(billSettlements({})).toEqual([])
  })
})
