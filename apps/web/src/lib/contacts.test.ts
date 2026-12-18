import { describe, expect, it } from 'vitest'
import { contactKind, defaultNitku, formatTaxNumber, matchesTab, taxIdLine } from './contacts'

describe('defaultNitku', () => {
  it('appends 000000 to a 16-digit NPWP or NIK', () => {
    expect(defaultNitku('NPWP', '0912441033812000')).toBe('0912441033812000000000')
    expect(defaultNitku('NIK', '3171 0123 4567 8901')).toBe('3171012345678901000000')
  })
  it('converts a 15-digit NPWP to 16 digits first', () => {
    expect(defaultNitku('NPWP', '09.124.410.3-381.200')).toBe('0091244103381200000000')
  })
  it('is empty for incomplete numbers and other id types', () => {
    expect(defaultNitku('NPWP', '1234')).toBe('')
    expect(defaultNitku('NIK', '091244103381200')).toBe('')
    expect(defaultNitku('PASSPORT', '0912441033812000')).toBe('')
  })
})

describe('formatTaxNumber', () => {
  it('groups 16 and 22 digit numbers by four', () => {
    expect(formatTaxNumber('0912441033812000')).toBe('0912 4410 3381 2000')
    expect(formatTaxNumber('0912441033812000000000')).toBe('0912 4410 3381 2000 0000 00')
  })
  it('leaves other values alone', () => {
    expect(formatTaxNumber('A1234567')).toBe('A1234567')
  })
})

describe('contact tabs and tags', () => {
  const both = { is_customer: true, is_supplier: true, is_employee: false, is_foreign: false }
  it('tags and filters', () => {
    expect(contactKind(both)).toBe('both')
    expect(contactKind({ ...both, is_customer: false, is_supplier: false, is_employee: true })).toBe('employee')
    expect(contactKind({ ...both, is_foreign: true })).toBe('foreign')
    expect(matchesTab(both, 'both')).toBe(true)
    expect(matchesTab({ ...both, is_supplier: false }, 'both')).toBe(false)
    expect(matchesTab(both, 'employee')).toBe(false)
  })
  it('describes the tax id', () => {
    expect(taxIdLine({ tax_id_type: 'NPWP', tax_id_number: '0912441033812000', is_foreign: false, country_code: 'IDN' })).toBe('NPWP 0912 4410 3381 2000')
    expect(taxIdLine({ tax_id_type: 'OTHER', tax_id_number: '', is_foreign: true, country_code: 'USA' })).toBe('USA')
  })
})
