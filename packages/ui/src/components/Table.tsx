import type { HTMLAttributes, ReactNode, TdHTMLAttributes, ThHTMLAttributes } from 'react'
import { cx } from '../lib/cx'

/**
 * Generic table in the visual language of Paper's InvoiceTableHeader and
 * InvoiceRow: 32px canvas header with 12px faint labels, 42px rows with a
 * bottom rule, 20px side padding.
 */
export function Table({ children, className, ...rest }: HTMLAttributes<HTMLTableElement>) {
  return (
    <div className="w-full overflow-x-auto">
      <table className={cx('w-full border-collapse font-sans', className)} {...rest}>
        {children}
      </table>
    </div>
  )
}

export function THead({ children }: { children: ReactNode }) {
  return <thead className="bg-canvas">{children}</thead>
}

export function TBody({ children }: { children: ReactNode }) {
  return <tbody>{children}</tbody>
}

export function TR({ children, className, onClick, selected, ...rest }: HTMLAttributes<HTMLTableRowElement> & { selected?: boolean }) {
  return (
    <tr
      onClick={onClick}
      className={cx('border-b border-border last:border-b-0', onClick && 'cursor-pointer hover:bg-canvas', selected && 'bg-carbon-tint', className)}
      {...rest}
    >
      {children}
    </tr>
  )
}

export function TH({ children, className, align = 'left', ...rest }: ThHTMLAttributes<HTMLTableCellElement> & { align?: 'left' | 'right' | 'center' }) {
  return (
    <th
      className={cx(
        'h-8 border-y border-border px-3 text-[12px] font-normal whitespace-nowrap text-ink-faint first:pl-5 last:pr-5',
        align === 'right' ? 'text-right' : align === 'center' ? 'text-center' : 'text-left',
        className,
      )}
      {...rest}
    >
      {children}
    </th>
  )
}

export function TD({
  children,
  className,
  align = 'left',
  mono,
  muted,
  ...rest
}: TdHTMLAttributes<HTMLTableCellElement> & { align?: 'left' | 'right' | 'center'; mono?: boolean; muted?: boolean }) {
  return (
    <td
      className={cx(
        'h-[42px] px-3 first:pl-5 last:pr-5',
        mono ? 'font-mono text-[13px]' : 'text-[14px]',
        muted ? 'text-ink-dim' : 'text-ink',
        align === 'right' ? 'text-right' : align === 'center' ? 'text-center' : 'text-left',
        className,
      )}
      {...rest}
    >
      {children}
    </td>
  )
}
