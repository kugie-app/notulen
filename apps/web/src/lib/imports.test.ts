import { describe, expect, it } from 'vitest'
import { createT } from '@notulen/i18n'
import { ApiError } from './api'
import { errorMessage } from './errors'
import {
  cellRef,
  cleanColumns,
  formatBytes,
  formatPeriod,
  mappingFields,
  needsMapping,
  orderedEntities,
  parseBackdateDays,
  sortIssues,
  summaryTotals,
  wizardStep,
  type SheetAssignment,
} from './imports'

const sheet = (entity: string): SheetAssignment => ({ file_no: 1, file: 'a.csv', sheet: 'a', entity, rows: 3 })

describe('wizardStep', () => {
  it('starts at the source step without an import', () => {
    expect(wizardStep(null)).toBe('source')
    expect(wizardStep(undefined)).toBe('source')
  })
  it('asks for a mapping when no sheet was recognised', () => {
    expect(wizardStep({ preset: '', status: 'uploaded', sheets: [sheet('')] })).toBe('mapping')
    expect(wizardStep({ preset: '', status: 'uploaded', sheets: [] })).toBe('mapping')
  })
  it('goes straight to the preview when a preset recognised a sheet', () => {
    expect(wizardStep({ preset: 'preset_a', status: 'uploaded', sheets: [sheet('contact'), sheet('')] })).toBe('preview')
  })
  it('keeps the generic preset on the mapping step until the person confirms it', () => {
    const imp = { preset: 'generic', status: 'uploaded' as const, sheets: [sheet('contact')] }
    expect(wizardStep(imp)).toBe('mapping')
    expect(wizardStep(imp, true)).toBe('preview')
    expect(wizardStep({ ...imp, sheets: [sheet('')] }, true)).toBe('mapping')
  })
  it('follows the commit job', () => {
    expect(wizardStep({ preset: 'preset_a', status: 'queued', sheets: [sheet('contact')] })).toBe('running')
    expect(wizardStep({ preset: 'preset_a', status: 'running', sheets: [sheet('contact')] })).toBe('running')
    expect(wizardStep({ preset: 'preset_a', status: 'committed', sheets: [sheet('contact')] })).toBe('result')
    expect(wizardStep({ preset: 'preset_a', status: 'failed', sheets: [sheet('contact')] })).toBe('result')
    expect(wizardStep({ preset: 'preset_a', status: 'undone', sheets: [sheet('contact')] })).toBe('result')
  })
  it('needsMapping', () => {
    expect(needsMapping({ preset: 'preset_c', sheets: [sheet('account')] })).toBe(false)
    expect(needsMapping({ preset: 'generic', sheets: [sheet('account')] })).toBe(true)
  })
})

describe('summaries', () => {
  const s = {
    errors: 1,
    warnings: 0,
    entities: {
      journal: { rows: 2, created: 2, existing: 0, skipped: 0, failed: 0 },
      contact: { rows: 5, created: 3, existing: 1, skipped: 0, failed: 1 },
      zeta: { rows: 1, created: 0, existing: 0, skipped: 1, failed: 0 },
    },
  }
  it('adds up every entity', () => {
    expect(summaryTotals(s)).toEqual({ rows: 8, created: 5, existing: 1, skipped: 1, failed: 1 })
    expect(summaryTotals(null)).toEqual({ rows: 0, created: 0, existing: 0, skipped: 0, failed: 0 })
    expect(summaryTotals({ errors: 0, warnings: 0, entities: null })).toEqual({ rows: 0, created: 0, existing: 0, skipped: 0, failed: 0 })
  })
  it('orders entities by processing order, unknown ones last', () => {
    expect(orderedEntities(s).map(([e]) => e)).toEqual(['contact', 'journal', 'zeta'])
    expect(orderedEntities(s, ['journal', 'contact']).map(([e]) => e)).toEqual(['journal', 'contact', 'zeta'])
  })
  it('sorts issues errors first, then by sheet and row', () => {
    const out = sortIssues([
      { level: 'info', sheet: 'a', row: 1 },
      { level: 'warning', sheet: 'a', row: 9 },
      { level: 'error', sheet: 'b', row: 2 },
      { level: 'error', sheet: 'a', row: 7 },
    ])
    expect(out.map((i) => `${i.level}:${i.sheet}${i.row}`)).toEqual(['error:a7', 'error:b2', 'warning:a9', 'info:a1'])
  })
  it('formats cell references', () => {
    expect(cellRef({ sheet: 'Kontak', row: 4, cell: 'C4' })).toBe('Kontak · C4')
    expect(cellRef({ sheet: 'Kontak', row: 4, cell: '' })).toBe('Kontak · 4')
    expect(cellRef({ sheet: '', row: 0, cell: '' })).toBe('')
  })
})

describe('mapping', () => {
  it('lists header, line and expense fields', () => {
    expect(mappingFields({ header: { name: [], code: [] }, line: { qty: [] }, expense: { amount: [] } })).toEqual(['code', 'name', 'line.qty', 'expense.amount'])
    expect(mappingFields(undefined)).toEqual([])
  })
  it('drops blank column overrides', () => {
    expect(cleanColumns({ name: 'Nama', code: '', 'line.qty': ' Qty ' })).toEqual({ name: 'Nama', 'line.qty': 'Qty' })
    expect(cleanColumns({ name: '' })).toBeUndefined()
    expect(cleanColumns(undefined)).toBeUndefined()
  })
})

describe('parseBackdateDays', () => {
  it('reads blank as no limit', () => {
    expect(parseBackdateDays('')).toBeNull()
    expect(parseBackdateDays('   ')).toBeNull()
  })
  it('accepts whole days from 0 to 3650', () => {
    expect(parseBackdateDays('0')).toBe(0)
    expect(parseBackdateDays(' 30 ')).toBe(30)
    expect(parseBackdateDays('3650')).toBe(3650)
  })
  it('rejects anything else', () => {
    expect(parseBackdateDays('3651')).toBe('invalid')
    expect(parseBackdateDays('-1')).toBe('invalid')
    expect(parseBackdateDays('1.5')).toBe('invalid')
    expect(parseBackdateDays('30 hari')).toBe('invalid')
  })
})

describe('formatting', () => {
  it('formats sizes', () => {
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(1536, 'id')).toBe('1,5 KB')
    expect(formatBytes(1536, 'en')).toBe('1.5 KB')
    expect(formatBytes(5 * 1024 * 1024, 'en')).toBe('5 MB')
  })
  it('formats VAT periods', () => {
    expect(formatPeriod('2026-11', 'en')).toMatch(/Nov.*2026/)
    expect(formatPeriod(null)).toBe('')
    expect(formatPeriod('garbage')).toBe('garbage')
  })
})

describe('backdate_limit errors', () => {
  it('say which date is the earliest allowed', () => {
    const err = new ApiError(409, 'backdate_limit', 'you can only record or change transactions dated 2026-12-01 or later')
    expect(errorMessage(err, createT('en'), 'en')).toMatch(/dated 1 Dec 2026 or later/)
    expect(errorMessage(err, createT('id'), 'id')).toMatch(/1 Des 2026/)
  })
  it('fall back to the plain sentence without a date', () => {
    expect(errorMessage(new ApiError(409, 'backdate_limit', 'nope'), createT('en'), 'en')).toBe('This date is outside your backdate limit.')
  })
})
