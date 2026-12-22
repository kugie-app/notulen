import { describe, expect, it } from 'vitest'
import { accountText, pageRange } from './bank'
import { absAmount, accountTail, cleanMapping, giroTone, guessDelimiter, isMoneyIn, lineState, mappingComplete, newestFirst, parseCsvPreview, paymentWithheld, reconcileTotals, splitCsvLine, suggestionKind } from './bank'

describe('statement lines', () => {
  it('maps status to the StatementLine state', () => {
    expect(lineState('unmatched')).toBe('open')
    expect(lineState('matched')).toBe('matched')
    expect(lineState('created')).toBe('matched')
    expect(lineState('ignored')).toBe('skipped')
  })
  it('maps the best suggestion to a kind', () => {
    expect(suggestionKind(undefined)).toBe('none')
    expect(suggestionKind({ kind: 'rule', score: 30, reason: 'rule' })).toBe('rule')
    expect(suggestionKind({ kind: 'match', score: 90, reason: 'amount_date' })).toBe('match')
    expect(suggestionKind({ kind: 'payment', score: 48, reason: 'reference' })).toBe('match')
  })
  it('counts PPh only when the bank line is the balance less that PPh', () => {
    const d = { balance: '5000000', withheld: '100000' }
    expect(paymentWithheld('4900000', d)).toBe('100000.00')
    expect(paymentWithheld('5000000', d)).toBe('0.00')
    expect(paymentWithheld('3000000', d)).toBe('0.00')
    expect(paymentWithheld('-750000', { balance: '750000', withheld: '0' })).toBe('0.00')
  })
  it('signs and absolute amounts', () => {
    expect(isMoneyIn('15800000.00')).toBe(true)
    expect(isMoneyIn('-15000.00')).toBe(false)
    expect(absAmount('-15000.50')).toBe('15000.50')
  })
  it('sorts newest first', () => {
    const rows = [
      { id: 'a', date: '2026-12-01', created_at: '2026-12-17T01:00:00Z' },
      { id: 'b', date: '2026-12-16', created_at: '2026-12-17T01:00:00Z' },
      { id: 'c', date: '2026-12-16', created_at: '2026-12-17T02:00:00Z' },
    ]
    expect(newestFirst(rows).map((r) => r.id)).toEqual(['c', 'b', 'a'])
  })
})

describe('reconcileTotals', () => {
  it('adds ticked lines to the previous cleared balance', () => {
    const r = reconcileTotals('1000000.00', '1200000.00', [
      { amount: '500000.00', cleared: true },
      { amount: '-300000.00', cleared: true },
      { amount: '999.00', cleared: false },
    ])
    expect(r.cleared).toBe('1200000.00')
    expect(r.difference).toBe('0.00')
    expect(r.ticked).toBe(2)
  })
  it('reports a negative difference when too much is cleared', () => {
    expect(reconcileTotals('0', '100.00', [{ amount: '150.00', cleared: true }]).difference).toBe('-50.00')
  })
})

describe('CSV preview', () => {
  it('splits quoted fields', () => {
    expect(splitCsvLine('"a,b",c,"d ""e"""', ',')).toEqual(['a,b', 'c', 'd "e"'])
  })
  it('guesses the delimiter', () => {
    expect(guessDelimiter(['a;b;c', '1;2;3'])).toBe(';')
    expect(guessDelimiter(['a,b', '1,2'])).toBe(',')
    expect(guessDelimiter(['a\tb\tc'])).toBe('\t')
  })
  it('finds the header row below a title block', () => {
    const csv = 'Informasi Rekening - Mutasi\nNo. rekening : 1234\n\nTanggal;Keterangan;Jumlah;DB/CR;Saldo\n01/12;TRF MASUK;1.500.000,00;CR;2.000.000\n02/12;BIAYA ADM;15.000;DB;1.985.000\n'
    const p = parseCsvPreview(csv)
    expect(p.delimiter).toBe(';')
    expect(p.headerRow).toBe(3)
    expect(p.header).toEqual(['Tanggal', 'Keterangan', 'Jumlah', 'DB/CR', 'Saldo'])
    expect(p.rows).toHaveLength(2)
  })
  it('honours an explicit header row and an empty file', () => {
    expect(parseCsvPreview('x,y\na,b\n1,2', 2).header).toEqual(['a', 'b'])
    expect(parseCsvPreview('').header).toEqual([])
  })
})

describe('mapping', () => {
  it('needs date, description and amounts', () => {
    expect(mappingComplete({ date: 'Tanggal', description: 'Ket' })).toBe(false)
    expect(mappingComplete({ date: 'Tanggal', description: 'Ket', amount: 'Jumlah' })).toBe(true)
    expect(mappingComplete({ date: 'Tanggal', description: 'Ket', debit: 'D' })).toBe(false)
    expect(mappingComplete({ date: 'Tanggal', description: 'Ket', debit: 'D', credit: 'K' })).toBe(true)
  })
  it('drops empty fields', () => {
    expect(cleanMapping({ date: 'T', description: 'K', amount: 'J', dc: '', debit: '', header_row: 0, negate_amount: false })).toEqual({ date: 'T', description: 'K', amount: 'J' })
  })
})

describe('labels', () => {
  it('formats account tails and giro tones', () => {
    expect(accountTail('123-456-4821')).toBe('•4821')
    expect(accountTail('12')).toBe('')
    expect(giroTone('held')).toBe('warning')
    expect(giroTone('bounced')).toBe('negative')
  })
})

describe('row names and paging', () => {
  it('joins an account code and name', () => {
    expect(accountText('1-1101', 'Bank')).toBe('1-1101 · Bank')
    expect(accountText('', 'Bank')).toBe('Bank')
    expect(accountText(undefined, undefined)).toBe('')
  })
  it('works out the page range', () => {
    expect(pageRange(0, 100, 250)).toEqual({ from: 1, to: 100, prev: false, next: true })
    expect(pageRange(200, 50, 250)).toEqual({ from: 201, to: 250, prev: true, next: false })
    expect(pageRange(0, 0, 0)).toEqual({ from: 0, to: 0, prev: false, next: false })
  })
})
