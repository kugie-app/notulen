import { useEffect, useState, type ReactNode } from 'react'
import { formatIDR, groupThousands, parseIDR, toCents } from '../lib/money'
import { cx } from '../lib/cx'
import { Description, ErrorText, Field, Input, Label } from './Field'

/** Formats what is being typed: groups the whole part with ".", keeps the "," part as typed. */
export function formatTyping(raw: string): string {
  const neg = raw.trim().startsWith('-')
  const cleaned = raw.replace(/[^\d,]/g, '')
  const [int = '', ...rest] = cleaned.split(',')
  const frac = rest.join('').slice(0, 2)
  const grouped = int === '' ? '' : groupThousands(int)
  const hasComma = cleaned.includes(',')
  return `${neg ? '-' : ''}${grouped}${hasComma ? ',' + frac : ''}`
}

function display(value: string | null | undefined): string {
  if (value === null || value === undefined || value === '') return ''
  if (toCents(value) === null) return ''
  return formatIDR(value, { symbol: false })
}

/**
 * Rupiah amount input. value and onChange use API decimal strings
 * ("1234567.50"); the field shows "1.234.567,50" with a Rp prefix.
 * onChange gets "" when the field is empty.
 */
export function MoneyInput({
  value,
  onChange,
  label,
  helper,
  error,
  allowNegative = false,
  placeholder = '0',
  disabled,
  className,
  bare,
  'aria-label': ariaLabel,
  autoFocus,
}: {
  value: string | null | undefined
  onChange: (v: string) => void
  label?: ReactNode
  helper?: ReactNode
  error?: ReactNode
  allowNegative?: boolean
  placeholder?: string
  disabled?: boolean
  className?: string
  /** No Rp prefix and a quieter box, for dense tables */
  bare?: boolean
  'aria-label'?: string
  autoFocus?: boolean
}) {
  const [text, setText] = useState(() => display(value))
  const [focused, setFocused] = useState(false)
  // Follow outside changes when the person is not typing.
  useEffect(() => {
    if (!focused) setText(display(value))
  }, [value, focused])

  const input = (
    <Input
      numeric
      inputMode="decimal"
      prefix={bare ? undefined : 'Rp'}
      value={text}
      placeholder={placeholder}
      disabled={disabled}
      aria-label={ariaLabel}
      autoFocus={autoFocus}
      invalid={Boolean(error)}
      boxClassName={cx(bare && 'h-8 border-transparent bg-transparent px-2 hover:border-border')}
      onFocus={() => setFocused(true)}
      onBlur={() => {
        setFocused(false)
        setText(display(value))
      }}
      onChange={(e) => {
        let next = formatTyping(e.target.value)
        if (!allowNegative) next = next.replace('-', '')
        setText(next)
        if (next === '' || next === '-') return onChange('')
        const parsed = parseIDR(next.endsWith(',') ? next.slice(0, -1) : next)
        if (parsed !== null) onChange(parsed)
      }}
    />
  )
  if (bare && !label) return <div className={className}>{input}</div>
  return (
    <Field className={className} disabled={disabled}>
      {label && <Label>{label}</Label>}
      {input}
      {error ? <ErrorText>{error}</ErrorText> : helper ? <Description>{helper}</Description> : null}
    </Field>
  )
}

/** An amount in Geist Mono, formatted with formatIDR. Negative amounts can be shown in red. */
export function Amount({
  value,
  className,
  symbol = true,
  colorNegative = false,
  signed = false,
  fraction,
}: {
  value: string | number | null | undefined
  className?: string
  symbol?: boolean
  colorNegative?: boolean
  signed?: boolean
  fraction?: 'auto' | 'always' | 'never'
}) {
  const neg = (toCents(value ?? null) ?? 0n) < 0n
  return (
    <span className={cx('font-mono whitespace-nowrap tabular-nums', colorNegative && neg && 'text-negative', className)}>
      {formatIDR(value, { symbol, signed, fraction })}
    </span>
  )
}
