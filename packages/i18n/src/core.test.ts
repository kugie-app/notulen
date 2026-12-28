import { describe, expect, it } from 'vitest'
import { en } from './en'
import { id } from './id'
import { formatDate, hasKey, interpolate, translate } from './core'

describe('dictionaries', () => {
  it('have the same keys in both languages', () => {
    expect(Object.keys(en).sort()).toEqual(Object.keys(id).sort())
  })
  it('have no empty messages', () => {
    for (const [k, v] of [...Object.entries(id), ...Object.entries(en)]) expect(v, k).not.toBe('')
  })
  it('use the same placeholders in both languages', () => {
    const ph = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort().join(',')
    for (const k of Object.keys(id) as Array<keyof typeof id>) expect(ph(en[k]), k).toBe(ph(id[k]))
  })
  it('translate every API error code the server sends', () => {
    for (const code of [
      'invalid_credentials', 'email_taken', 'password_too_short', 'invalid_email', 'required', 'invalid_token',
      'period_locked', 'mapping_missing', 'unbalanced', 'code_taken', 'account_in_use', 'pro_required',
      'storage_full', 'not_found', 'forbidden', 'unauthenticated', 'internal', 'last_owner', 'cannot_remove',
      'already_closed', 'not_fiscal_year_end', 'not_manual', 'npwp_length', 'nitku_length', 'invalid_date',
      'invalid_role', 'header_or_archived', 'self_parent', 'invalid_category', 'idempotency_key_conflict',
      'sync_unavailable', 'storage_unavailable', 'bad_json', 'network', 'csrf', 'csrf_failed', 'reconciled',
      'vat_period_closed', 'unknown_coretax_code', 'nothing_to_export', 'invalid_period', 'columns_not_found',
      'backdate_limit', 'changed_since_import', 'file_has_errors', 'nothing_to_import', 'import_started', 'export_in_progress', 'unknown_preset', 'view_required',
      'turnstile_failed', 'tool_leads_unavailable', 'invalid_file', 'file_too_large', 'bad_form',
    ]) {
      expect(hasKey(`error.${code}`), code).toBe(true)
    }
  })
})

describe('translate', () => {
  it('fills placeholders', () => {
    expect(interpolate('Halo {name}, {n} faktur', { name: 'Rina', n: 3 })).toBe('Halo Rina, 3 faktur')
    expect(interpolate('{missing}', {})).toBe('{missing}')
    expect(translate('en', 'common.save')).toBe('Save')
    expect(translate('id', 'common.save')).toBe('Simpan')
  })
  it('formats plain dates without timezone drift', () => {
    expect(formatDate('2026-12-18', 'id')).toMatch(/18 Des 2026/)
    expect(formatDate('2026-12-18T00:00:00Z', 'en')).toMatch(/18 Dec 2026/)
    expect(formatDate(null, 'id')).toBe('–')
  })
})
