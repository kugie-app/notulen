import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from 'react'
import { cx } from '../lib/cx'
import { Spinner } from './Spinner'

export type ButtonVariant = 'primary' | 'inverse' | 'secondary' | 'ghost' | 'danger' | 'disabled'
export type ButtonSize = 'md' | 'sm'

const variantClass: Record<ButtonVariant, string> = {
  primary: 'bg-highlight text-ink border-transparent hover:brightness-[0.97]',
  inverse: 'bg-inverse text-white border-transparent hover:bg-ink',
  secondary: 'bg-surface text-ink border-ink hover:bg-canvas',
  ghost: 'bg-transparent text-ink-dim border-transparent hover:bg-raised hover:text-ink',
  danger: 'bg-negative text-white border-transparent hover:brightness-95',
  disabled: 'bg-raised text-ink-faint border-transparent',
}

/** Class names for a Paper Button, for links and other elements styled as buttons. */
export function buttonClasses({
  variant = 'primary',
  size = 'md',
  fullWidth = false,
}: { variant?: ButtonVariant; size?: ButtonSize; fullWidth?: boolean } = {}): string {
  const md = size === 'md'
  return cx(
    'inline-flex shrink-0 items-center justify-center gap-2 whitespace-nowrap rounded-[6px] border font-sans font-medium transition-[background-color,filter] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink',
    md ? 'h-9 text-[14px]' : 'h-7 text-[13px]',
    variant === 'ghost' ? (md ? 'px-3' : 'px-[10px]') : md ? 'px-4' : 'px-3',
    variantClass[variant],
    fullWidth && 'w-full self-stretch',
  )
}

export interface ButtonProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'children'> {
  /** Paper: label. Children win over label. */
  label?: ReactNode
  children?: ReactNode
  variant?: ButtonVariant
  size?: ButtonSize
  /** Keyboard shortcut hint shown after the label */
  shortcut?: string
  fullWidth?: boolean
  /** Icon before the label */
  icon?: ReactNode
  /** Shows a spinner and disables the button */
  loading?: boolean
}

/** Button from the Paper UI kit. Primary uses the highlighter yellow. */
export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { label, children, variant = 'primary', size = 'md', shortcut = '', fullWidth, icon, loading, disabled, className, type = 'button', ...rest },
  ref,
) {
  const off = disabled || loading
  const v: ButtonVariant = disabled && !loading ? 'disabled' : variant
  return (
    <button ref={ref} type={type} disabled={off} className={cx(buttonClasses({ variant: v, size, fullWidth }), off && 'cursor-default', className)} {...rest}>
      {loading ? <Spinner size={size === 'md' ? 14 : 12} /> : icon}
      <span>{children ?? label}</span>
      {shortcut !== '' && <span aria-hidden className="font-mono text-[11px] opacity-60">{shortcut}</span>}
    </button>
  )
})
