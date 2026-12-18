/**
 * Rupiah formatting and parsing. Amounts travel as decimal strings
 * ("1234567.80"), never floats: all maths here is BigInt on cents.
 * Display follows Indonesian convention: thousands ".", decimals ",".
 */

export type AmountInput = string | number | bigint | null | undefined

const DECIMAL = /^(-)?(\d*)(?:\.(\d*))?$/

/** Converts an API decimal string (or integer number) to cents, rounding half up. Returns null if not a number. */
export function toCents(value: AmountInput): bigint | null {
  if (value === null || value === undefined) return null
  if (typeof value === 'bigint') return value * 100n
  let s = typeof value === 'number' ? numberToString(value) : value.trim()
  if (s === '') return null
  if (s.startsWith('+')) s = s.slice(1)
  const m = DECIMAL.exec(s)
  if (!m) return null
  const [, sign, intPart = '', fracPart = ''] = m
  if (intPart === '' && fracPart === '') return null
  const frac = (fracPart + '000').slice(0, 3)
  let cents = BigInt(intPart || '0') * 100n + BigInt(frac.slice(0, 2))
  if (Number(frac[2]) >= 5) cents += 1n
  return sign ? -cents : cents
}

function numberToString(n: number): string {
  if (!Number.isFinite(n)) return ''
  // toFixed avoids exponent notation for the sizes money uses.
  return n.toFixed(Math.min(20, Math.max(0, (String(n).split('.')[1] ?? '').length)))
}

/** Cents back to an API decimal string with two places: 123450n → "1234.50". */
export function fromCents(cents: bigint): string {
  const neg = cents < 0n
  const abs = neg ? -cents : cents
  const int = abs / 100n
  const frac = (abs % 100n).toString().padStart(2, '0')
  return `${neg ? '-' : ''}${int.toString()}.${frac}`
}

/** Sums decimal strings exactly. Empty and invalid values count as zero. */
export function sumAmounts(values: AmountInput[]): string {
  let total = 0n
  for (const v of values) total += toCents(v) ?? 0n
  return fromCents(total)
}

/** Groups the digits of a non-negative integer string with ".". */
export function groupThousands(digits: string): string {
  const clean = digits.replace(/^0+(?=\d)/, '')
  return clean.replace(/\B(?=(\d{3})+(?!\d))/g, '.')
}

export interface FormatIDROptions {
  /** Prefix with "Rp ". Default true. */
  symbol?: boolean
  /** "auto" shows ",xx" only when there are cents; "always" always shows two places; "never" rounds to whole rupiah. */
  fraction?: 'auto' | 'always' | 'never'
  /** Text for null or invalid input. Default "–". */
  empty?: string
  /** Show a leading "+" for positive amounts. */
  signed?: boolean
}

/** formatIDR("186420000") → "Rp 186.420.000"; formatIDR("-1500.5") → "-Rp 1.500,50". */
export function formatIDR(value: AmountInput, opts: FormatIDROptions = {}): string {
  const { symbol = true, fraction = 'auto', empty = '–', signed = false } = opts
  let cents = toCents(value)
  if (cents === null) return empty
  if (fraction === 'never') {
    const neg = cents < 0n
    const abs = neg ? -cents : cents
    let whole = abs / 100n
    if (abs % 100n >= 50n) whole += 1n
    cents = (neg ? -whole : whole) * 100n
  }
  const neg = cents < 0n
  const abs = neg ? -cents : cents
  const int = groupThousands((abs / 100n).toString())
  const c = abs % 100n
  const showFrac = fraction === 'always' || (fraction === 'auto' && c !== 0n)
  const body = showFrac ? `${int},${c.toString().padStart(2, '0')}` : int
  const sign = neg ? '-' : signed && abs !== 0n ? '+' : ''
  return `${sign}${symbol ? 'Rp ' : ''}${body}`
}

/**
 * Parses what a person typed into an API decimal string.
 * parseIDR("Rp 1.234.567,8") → "1234567.80". "." is always a thousands
 * separator and "," the decimal mark. Returns null when it is not an amount.
 */
export function parseIDR(input: string | null | undefined): string | null {
  if (input === null || input === undefined) return null
  let s = input.trim().replace(/\s+/g, '')
  if (s === '') return null
  let neg = false
  if (/^\(.*\)$/.test(s)) {
    neg = true
    s = s.slice(1, -1)
  }
  if (s.startsWith('-') || s.startsWith('−')) {
    neg = !neg
    s = s.slice(1)
  }
  s = s.replace(/^rp\.?/i, '')
  if (s.startsWith('-') || s.startsWith('−')) {
    neg = !neg
    s = s.slice(1)
  }
  if (!/^[\d.]*(,\d*)?$/.test(s)) return null
  const [intRaw = '', fracRaw = ''] = s.split(',')
  if (intRaw !== '' && !/^\d{1,3}(\.\d{3})*$|^\d+$/.test(intRaw)) return null
  const int = intRaw.replace(/\./g, '')
  if (int === '' && fracRaw === '') return null
  const cents = toCents(`${neg ? '-' : ''}${int || '0'}.${fracRaw}`)
  return cents === null ? null : fromCents(cents)
}

/** Shortens big amounts for charts and headlines: 226000000 → "Rp 226 jt" (id) / "Rp 226M" (en). */
export function formatIDRShort(value: AmountInput, locale: 'id' | 'en' = 'id'): string {
  const cents = toCents(value)
  if (cents === null) return '–'
  const neg = cents < 0n
  const rp = Number((neg ? -cents : cents) / 100n)
  const units: Array<[number, string, string]> = [
    [1e12, 'T', 'T'],
    [1e9, 'M', 'B'],
    [1e6, 'jt', 'M'],
    [1e3, 'rb', 'K'],
  ]
  for (const [size, id, en] of units) {
    if (rp >= size) {
      const v = Math.round((rp / size) * 10) / 10
      const num = String(v).replace('.', locale === 'id' ? ',' : '.')
      return `${neg ? '-' : ''}Rp ${num}${locale === 'id' ? ' ' + id : en}`
    }
  }
  return formatIDR(value)
}
