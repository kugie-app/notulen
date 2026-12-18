import type { ReactNode } from 'react'
import { TextField } from './Field'

/** Date field (YYYY-MM-DD) in Paper's field box, using the browser's date picker. */
export function DateInput({
  value,
  onChange,
  label,
  helper,
  error,
  min,
  max,
  disabled,
  className,
  required,
  'aria-label': ariaLabel,
}: {
  value: string | null | undefined
  onChange: (v: string) => void
  label?: ReactNode
  helper?: ReactNode
  error?: ReactNode
  min?: string
  max?: string
  disabled?: boolean
  className?: string
  required?: boolean
  'aria-label'?: string
}) {
  return (
    <TextField
      type="date"
      value={value ?? ''}
      onChange={(e) => onChange(e.target.value)}
      label={label}
      helper={helper}
      error={error}
      min={min}
      max={max}
      disabled={disabled}
      required={required}
      aria-label={ariaLabel}
      fieldClassName={className}
      className="font-mono [&::-webkit-calendar-picker-indicator]:opacity-50"
    />
  )
}
