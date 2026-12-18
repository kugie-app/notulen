import { formatDate, hasKey, storedLocale, type Locale, type TFunction } from '@notulen/i18n'
import { isApiError } from './api'

/** Codes whose message carries a date the sentence needs ("... dated 2026-12-01 or later"). */
const DATED_CODES = new Set(['backdate_limit'])

/** A sentence for the person, from an API error code (error.<code> in the dictionaries). */
export function errorMessage(err: unknown, t: TFunction, locale: Locale = storedLocale()): string {
  if (isApiError(err)) {
    if (err.isInvalid) {
      const first = Object.values(err.fields)[0]
      const key = `error.${first}`
      if (first && hasKey(key)) return t(key)
      return t('error.invalid')
    }
    const key = `error.${err.code}`
    if (DATED_CODES.has(err.code)) {
      const date = /(\d{4}-\d{2}-\d{2})/.exec(err.message)?.[1]
      const dated = `${key}.date`
      if (date && hasKey(dated)) return t(dated, { date: formatDate(date, locale) })
    }
    if (hasKey(key)) return t(key)
    return err.message || t('error.internal')
  }
  return t('error.internal')
}

/** Per-field messages from a 422 "invalid" error: { email: "Email ini sudah dipakai." }. */
export function fieldErrors(err: unknown, t: TFunction): Record<string, string> {
  if (!isApiError(err)) return {}
  const out: Record<string, string> = {}
  for (const [field, code] of Object.entries(err.fields)) {
    const key = `error.${code}`
    out[field] = hasKey(key) ? t(key) : code
  }
  return out
}
