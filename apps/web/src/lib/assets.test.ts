import { describe, expect, it } from 'vitest'
import { applyCategory, blankAssetForm, diffInput, fiscalYearLabel, fiscalYearOf, formToInput, mergeSchedules, NIL_UUID, uiModeOf, type AssetCategory } from './assets'

describe('formToInput', () => {
  const base = { ...blankAssetForm('2026-03-10'), name: ' Laptop ', cost: '15000000' }

  it('defaults depreciation start to the acquisition date and leaves empty accounts out', () => {
    const v = formToInput(base)
    expect(v.name).toBe('Laptop')
    expect(v.depreciation_start).toBe('2026-03-10')
    expect(v.acquisition_mode).toBe('paid_elsewhere')
    expect(v.credit_account_id).toBeNull()
    expect('asset_account_id' in v).toBe(false)
    expect(v.opening_as_of).toBe('')
    expect(v.opening_accumulated).toBe('0')
  })

  it('maps "Saldo awal" to a credit acquisition with opening figures', () => {
    const v = formToInput({ ...base, mode: 'opening', credit_account_id: 'eq', opening_as_of: '2026-01-01', opening_accumulated: '3000000' })
    expect(v.acquisition_mode).toBe('credit')
    expect(v.credit_account_id).toBe('eq')
    expect(v.opening_as_of).toBe('2026-01-01')
    expect(v.opening_accumulated).toBe('3000000')
    expect(v.opening_fiscal_accumulated).toBe('0')
  })

  it('sends no useful life for an asset that is not depreciated', () => {
    expect(formToInput({ ...base, method: 'none', useful_life_months: '48' }).useful_life_months).toBe(0)
  })
})

describe('uiModeOf', () => {
  it('reads opening, credit and paid', () => {
    expect(uiModeOf({ acquisition_mode: 'credit', opening_as_of: '2026-01-01T00:00:00Z' })).toBe('opening')
    expect(uiModeOf({ acquisition_mode: 'credit', opening_as_of: null })).toBe('credit')
    expect(uiModeOf({ acquisition_mode: 'paid_elsewhere', opening_as_of: null })).toBe('paid')
  })
})

describe('diffInput', () => {
  it('keeps changed fields only, ignoring amount formatting', () => {
    const d = diffInput({ name: 'A', cost: '100.00', location: 'X' }, { name: 'A', cost: '100', location: 'Y' })
    expect(d).toEqual({ location: 'Y' })
  })
  it('clears a contact with the nil UUID', () => {
    expect(diffInput({ contact_id: 'c1' }, { contact_id: null })).toEqual({ contact_id: NIL_UUID })
  })
})

describe('applyCategory', () => {
  it('copies the category defaults', () => {
    const c: AssetCategory = {
      id: 'k', business_id: 'b', name: 'Kendaraan', asset_account_id: 'a1', accumulated_account_id: null, expense_account_id: null,
      method: 'straight_line', useful_life_months: 96, fiscal_group: 'kelompok_2', fiscal_method: 'straight_line', is_archived: false, created_at: '', updated_at: '', usage_count: 0,
    }
    const f = applyCategory(blankAssetForm('2026-01-01'), c)
    expect(f).toMatchObject({ category_id: 'k', useful_life_months: '96', fiscal_group: 'kelompok_2', asset_account_id: 'a1', accumulated_account_id: '' })
  })
})

describe('schedules', () => {
  it('finds the fiscal year of a month', () => {
    expect(fiscalYearOf('2026-03', 1)).toBe(2026)
    expect(fiscalYearOf('2026-03', 7)).toBe(2025)
    expect(fiscalYearOf('2026-07', 7)).toBe(2026)
    expect(fiscalYearLabel(2026, 1)).toBe('2026')
    expect(fiscalYearLabel(2025, 7)).toBe('2025/2026')
  })
  it('merges both books by month', () => {
    const row = (month: string) => ({ month, amount: '1', accumulated: '1', book_value: '1' })
    const m = mergeSchedules({ commercial: [{ ...row('2026-02'), posted: true }, { ...row('2026-01'), posted: true }], fiscal: [row('2026-01'), row('2026-03')], fiscal_year_start: 1 })
    expect(m.map((r) => [r.month, Boolean(r.commercial), Boolean(r.fiscal)])).toEqual([
      ['2026-01', true, true],
      ['2026-02', true, false],
      ['2026-03', false, true],
    ])
  })
})
