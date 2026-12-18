import { en } from './en'
import { id } from './id'

export type Locale = 'id' | 'en'
export const LOCALES: Locale[] = ['id', 'en']

/** Every message key. Indonesian (id.ts) is the source of truth; en.ts must have the same keys. */
export type MessageKey = keyof typeof id
export type Messages = Record<MessageKey, string>
export type Vars = Record<string, string | number>
export type TFunction = (key: MessageKey, vars?: Vars) => string

export const dictionaries: Record<Locale, Messages> = { id, en }

export function isLocale(v: unknown): v is Locale {
  return v === 'id' || v === 'en'
}

/** True when key is a known message key, e.g. to translate an API error code. */
export function hasKey(key: string): key is MessageKey {
  return Object.prototype.hasOwnProperty.call(id, key)
}

/** Replaces {name} placeholders with vars. Unknown placeholders are left as they are. */
export function interpolate(template: string, vars?: Vars): string {
  if (!vars) return template
  return template.replace(/\{(\w+)\}/g, (m, name: string) => (name in vars ? String(vars[name]) : m))
}

export function translate(locale: Locale, key: MessageKey, vars?: Vars): string {
  const msg = dictionaries[locale][key] ?? dictionaries.id[key] ?? key
  return interpolate(msg, vars)
}

export function createT(locale: Locale): TFunction {
  return (key, vars) => translate(locale, key, vars)
}

/** Intl locale tag used for dates and numbers. */
export function intlTag(locale: Locale): string {
  return locale === 'id' ? 'id-ID' : 'en-GB'
}

/** Parses "YYYY-MM-DD" (or an ISO timestamp) without timezone drift for plain dates. */
export function toDate(value: string | Date): Date {
  if (value instanceof Date) return value
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value)
  if (m) return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
  const d = new Date(value)
  // Plain dates sent as midnight UTC timestamps: keep the calendar day.
  if (/T00:00:00(\.0+)?Z$/.test(value)) return new Date(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate())
  return d
}

export type DateStyle = 'short' | 'medium' | 'long' | 'monthYear' | 'dateTime'

/** formatDate("2026-12-18", "id", "medium") → "18 Des 2026". */
export function formatDate(value: string | Date | null | undefined, locale: Locale, style: DateStyle = 'medium'): string {
  if (!value) return '–'
  const d = toDate(value)
  if (Number.isNaN(d.getTime())) return '–'
  const opts: Intl.DateTimeFormatOptions =
    style === 'short'
      ? { day: 'numeric', month: 'short' }
      : style === 'long'
        ? { day: 'numeric', month: 'long', year: 'numeric' }
        : style === 'monthYear'
          ? { month: 'long', year: 'numeric' }
          : style === 'dateTime'
            ? { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }
            : { day: 'numeric', month: 'short', year: 'numeric' }
  return new Intl.DateTimeFormat(intlTag(locale), opts).format(d)
}
