import type { ReactNode } from 'react'
import { cx } from '../lib/cx'

/** The 52px top bar of every app screen (Paper D1 "Top bar"): title or breadcrumb left, actions right. */
export function TopBar({ title, actions, className }: { title: ReactNode; actions?: ReactNode; className?: string }) {
  return (
    <header className={cx('flex h-[52px] shrink-0 items-center justify-between gap-4 border-b border-border px-8 font-sans', className)}>
      <div className="flex min-w-0 items-center gap-4 text-[14px] font-medium text-ink">{title}</div>
      {actions && <div className="flex items-center gap-4">{actions}</div>}
    </header>
  )
}

/** Breadcrumb for the top bar: "Pengaturan / Paket". */
export function Breadcrumb({ items }: { items: ReactNode[] }) {
  return (
    <div className="flex items-center gap-2 text-[14px]">
      {items.map((it, i) => (
        <span key={i} className="flex items-center gap-2">
          {i > 0 && <span className="text-ink-faint">/</span>}
          <span className={i === items.length - 1 ? 'font-medium text-ink' : 'font-normal text-ink-dim'}>{it}</span>
        </span>
      ))}
    </div>
  )
}

/** Main content area (Paper D1 "Content": 28px/32px padding, 24px gap). */
export function PageContent({ children, className, width }: { children: ReactNode; className?: string; width?: 'full' | 'form' }) {
  return <div className={cx('flex flex-1 flex-col gap-6 px-8 py-7', width === 'form' && 'max-w-[720px]', className)}>{children}</div>
}

/** Page heading with optional subtitle and actions (Paper: "Selamat sore, Rina", "Jejak audit"). */
export function PageHeading({ title, subtitle, actions }: { title: ReactNode; subtitle?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-6">
      <div className="flex min-w-0 flex-col gap-1">
        <h1 className="text-[24px] leading-[30px] font-semibold tracking-[-0.02em] text-ink">{title}</h1>
        {subtitle && <p className="text-[13px] text-ink-dim">{subtitle}</p>}
      </div>
      {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
    </div>
  )
}

/** Settings section heading (Paper G2: 16px semibold, then a 16px gap). */
export function SectionHeading({ title, description, actions }: { title: ReactNode; description?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-4">
      <div className="flex flex-col gap-1">
        <h2 className="text-[16px] leading-5 font-semibold text-ink">{title}</h2>
        {description && <p className="text-[13px] text-ink-dim">{description}</p>}
      </div>
      {actions}
    </div>
  )
}

/** 1px rule between settings sections. */
export function Divider({ className }: { className?: string }) {
  return <div className={cx('h-px shrink-0 bg-border', className)} />
}
