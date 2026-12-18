import {
  Checkbox as HCheckbox,
  Description as HDescription,
  Field as HField,
  Input as HInput,
  Label as HLabel,
  Switch as HSwitch,
  Textarea as HTextarea,
} from '@headlessui/react'
import { forwardRef, type InputHTMLAttributes, type ReactNode, type TextareaHTMLAttributes } from 'react'
import { cx } from '../lib/cx'

/** Groups a label, a control, help text and an error; wires ids and aria for them. */
export function Field({ children, className, disabled }: { children: ReactNode; className?: string; disabled?: boolean }) {
  return (
    <HField disabled={disabled} className={cx('flex min-w-0 flex-col gap-1.5', className)}>
      {children}
    </HField>
  )
}

export function Label({ children, className }: { children: ReactNode; className?: string }) {
  return <HLabel className={cx('font-sans text-[13px] font-medium whitespace-nowrap text-ink', className)}>{children}</HLabel>
}

export function Description({ children, className }: { children: ReactNode; className?: string }) {
  return <HDescription className={cx('font-sans text-[12px] text-ink-faint', className)}>{children}</HDescription>
}

/** Field error text, read by screen readers with the control. */
export function ErrorText({ children, className }: { children?: ReactNode; className?: string }) {
  if (!children) return null
  return (
    <HDescription role="alert" className={cx('font-sans text-[12px] text-negative', className)}>
      {children}
    </HDescription>
  )
}

/** The bordered 36px box of Paper's Input. Focus and error states follow the kit. */
export function fieldBoxClasses(invalid?: boolean): string {
  return cx(
    'flex h-9 items-center gap-2 overflow-hidden rounded-[8px] border bg-surface px-3 transition-shadow',
    invalid ? 'border-negative' : 'border-border-strong',
    'focus-within:border-carbon focus-within:shadow-[0_0_0_3px_var(--color-focus)]',
    'data-[disabled]:bg-canvas',
  )
}

export interface InputProps extends Omit<InputHTMLAttributes<HTMLInputElement>, 'prefix'> {
  /** Amounts and codes: Geist Mono, right aligned */
  numeric?: boolean
  /** Text before the value, e.g. Rp */
  prefix?: ReactNode
  /** Element at the end, e.g. a chevron */
  end?: ReactNode
  invalid?: boolean
  boxClassName?: string
}

/** Bare input in Paper's field box. Use inside Field, or use TextField for label + help. */
export const Input = forwardRef<HTMLInputElement, InputProps>(function Input({ numeric, prefix, end, invalid, className, boxClassName, ...rest }, ref) {
  const font = numeric ? 'font-mono' : 'font-sans'
  return (
    <div className={cx(fieldBoxClasses(invalid), boxClassName)}>
      {prefix !== undefined && prefix !== '' && <span className={cx(font, 'text-[14px] text-ink-faint')}>{prefix}</span>}
      <HInput
        ref={ref}
        invalid={invalid}
        className={cx(
          'min-w-0 flex-1 bg-transparent text-[14px] text-ink outline-none placeholder:text-ink-faint',
          font,
          numeric && 'text-right font-medium placeholder:font-normal',
          className,
        )}
        {...rest}
      />
      {end}
    </div>
  )
})

export interface TextFieldProps extends InputProps {
  label?: ReactNode
  /** Help text under the field */
  helper?: ReactNode
  /** Error text; also turns the border red */
  error?: ReactNode
  fieldClassName?: string
}

/** Paper's Input component: label, field, helper or error. */
export const TextField = forwardRef<HTMLInputElement, TextFieldProps>(function TextField({ label, helper, error, fieldClassName, ...rest }, ref) {
  return (
    <Field className={fieldClassName}>
      {label !== undefined && label !== '' && <Label>{label}</Label>}
      <Input ref={ref} invalid={Boolean(error)} {...rest} />
      {error ? <ErrorText>{error}</ErrorText> : helper ? <Description>{helper}</Description> : null}
    </Field>
  )
})

export interface TextareaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  label?: ReactNode
  helper?: ReactNode
  error?: ReactNode
  fieldClassName?: string
}

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaProps>(function Textarea({ label, helper, error, fieldClassName, className, rows = 3, ...rest }, ref) {
  return (
    <Field className={fieldClassName}>
      {label !== undefined && label !== '' && <Label>{label}</Label>}
      <HTextarea
        ref={ref}
        rows={rows}
        invalid={Boolean(error)}
        className={cx(
          'rounded-[8px] border bg-surface px-3 py-2 font-sans text-[14px] text-ink outline-none placeholder:text-ink-faint',
          error ? 'border-negative' : 'border-border-strong',
          'focus:border-carbon focus:shadow-[0_0_0_3px_var(--color-focus)]',
          className,
        )}
        {...rest}
      />
      {error ? <ErrorText>{error}</ErrorText> : helper ? <Description>{helper}</Description> : null}
    </Field>
  )
})

/** Checkbox with an optional label to its right. */
export function Checkbox({
  checked,
  onChange,
  label,
  description,
  disabled,
  className,
}: {
  checked: boolean
  onChange: (v: boolean) => void
  label?: ReactNode
  description?: ReactNode
  disabled?: boolean
  className?: string
}) {
  const box = (
    <HCheckbox
      checked={checked}
      onChange={onChange}
      disabled={disabled}
      className="group mt-px flex size-4 shrink-0 items-center justify-center rounded-[4px] border border-border-strong bg-surface data-[checked]:border-ink data-[checked]:bg-ink data-[disabled]:opacity-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
    >
      <svg className="hidden size-3 group-data-[checked]:block" viewBox="0 0 12 12" fill="none" aria-hidden>
        <path d="M2.5 6.2l2.3 2.3 4.7-5" stroke="#FFFFFF" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </HCheckbox>
  )
  if (!label) return <span className={className}>{box}</span>
  return (
    <HField disabled={disabled} className={cx('flex items-start gap-2', className)}>
      {box}
      <span className="flex flex-col gap-0.5">
        <HLabel className="font-sans text-[13px] text-ink">{label}</HLabel>
        {description && <HDescription className="font-sans text-[12px] text-ink-faint">{description}</HDescription>}
      </span>
    </HField>
  )
}

/** Toggle switch (Paper: the PKP toggle in Pengaturan). */
export function Switch({ checked, onChange, disabled, label }: { checked: boolean; onChange: (v: boolean) => void; disabled?: boolean; label?: string }) {
  return (
    <HSwitch
      checked={checked}
      onChange={onChange}
      disabled={disabled}
      aria-label={label}
      className="group relative inline-flex h-5 w-9 shrink-0 items-center rounded-full bg-border-strong transition-colors data-[checked]:bg-ink data-[disabled]:opacity-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
    >
      <span className="size-4 translate-x-0.5 rounded-full bg-surface shadow-sm transition-transform group-data-[checked]:translate-x-[18px]" />
    </HSwitch>
  )
}
