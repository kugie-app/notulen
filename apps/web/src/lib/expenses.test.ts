import { describe, expect, it } from 'vitest'
import { blankExpense, blankLine, calcRequest, expenseToForm, formToInput, isOverdue, linesSubtotal, outstanding, splitTaxes } from './expenses'

const wh = (id: string) => id.startsWith('pph')

describe('expenses', () => {
  it('splits tax ids into PPN and PPh', () => {
    expect(splitTaxes(['ppn11', 'pph23'], wh)).toEqual({ vat_id: 'ppn11', pph_id: 'pph23' })
    expect(splitTaxes(null, wh)).toEqual({ vat_id: null, pph_id: null })
  })
  it('builds the API body from used lines only', () => {
    const f = blankExpense('2026-12-18', 'acct-bank')
    f.lines = [
      { ...blankLine(), account_id: 'a1', amount: '1000000', vat_id: 'ppn11', pph_id: 'pph23' },
      blankLine(),
    ]
    f.slips = { pph23: { slip_number: 'BP-1', slip_date: '2026-12-20' }, pph21: { slip_number: 'x', slip_date: '' } }
    const body = formToInput(f)
    expect(body.lines).toHaveLength(1)
    expect(body.lines[0]?.tax_ids).toEqual(['ppn11', 'pph23'])
    expect(body.withholding_slips).toEqual([{ tax_id: 'pph23', slip_number: 'BP-1', slip_date: '2026-12-20' }])
    expect(body.pay_from_account_id).toBe('acct-bank')
    expect(body.due_date).toBe('')
    f.pay_later = true
    f.due_date = '2027-01-17'
    expect(formToInput(f)).toMatchObject({ pay_from_account_id: null, due_date: '2027-01-17' })
  })
  it('round-trips an expense into the form', () => {
    const f = expenseToForm(
      { date: '2026-12-01T00:00:00Z', contact_id: 'c1', pay_later: true, due_date: null, lines: [{ account_id: 'a1', amount: '50000.00', tax_ids: ['pph23'] }], withholdings: [] },
      wh,
      '2026-12-18',
    )
    expect(f.date).toBe('2026-12-01')
    expect(f.lines[0]).toMatchObject({ account_id: 'a1', pph_id: 'pph23', vat_id: null })
  })
  it('calculates subtotal, request and outstanding', () => {
    const lines = [
      { ...blankLine(), amount: '1500.50' },
      { ...blankLine(), amount: '499.50' },
    ]
    expect(linesSubtotal(lines)).toBe('2000.00')
    const f = { ...blankExpense('2026-12-18'), lines: [{ ...blankLine(), account_id: 'a', amount: '100' }] }
    expect(calcRequest(f).lines[0]).toMatchObject({ qty: '1', unit_price: '100', tax_ids: [] })
    expect(outstanding({ amount_due: '1000.00', amount_paid: '400.00', status: 'partial' })).toBe('600.00')
    expect(outstanding({ amount_due: '1000.00', amount_paid: '0', status: 'void' })).toBe('0.00')
  })
  it('flags overdue open expenses', () => {
    expect(isOverdue({ status: 'unpaid', due_date: '2026-12-01' }, '2026-12-18')).toBe(true)
    expect(isOverdue({ status: 'paid', due_date: '2026-12-01' }, '2026-12-18')).toBe(false)
    expect(isOverdue({ status: 'partial', due_date: null }, '2026-12-18')).toBe(false)
  })
})
