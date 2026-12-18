import { hasKey, type TFunction } from '@notulen/i18n'
import { isApiError } from './api'

/** A sentence for the person, from an API error code (error.<code> in the dictionaries). */
export function errorMessage(err: unknown, t: TFunction): string {
  if (isApiError(err)) {
    if (err.isInvalid) {
      const first = Object.values(err.fields)[0]
      const key = `error.${first}`
      if (first && hasKey(key)) return t(key)
      return t('error.invalid')
    }
    const key = `error.${err.code}`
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
