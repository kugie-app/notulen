import type { InputHTMLAttributes, ReactNode } from 'react'
import { cx } from '../lib/cx'
import { NotulenMark } from './NotulenMark'

/**
 * Stroke paths for the 16px nav icons in Paper's AppSidebar. Keys follow the
 * Paper option names; persediaan, aset and pajak were added in the same style.
 */
export const navIconPaths = {
  ringkasan: 'M2.5 2.5h4.5v4.5H2.5zM9 2.5h4.5v4.5H9zM2.5 9h4.5v4.5H2.5zM9 9h4.5v4.5H9z',
  tindakan: 'M2.5 9.5h3l1 1.5h3l1-1.5h3M4 3h8l1.5 6.5v4h-11v-4z',
  kontak: 'M6 3a2.2 2.2 0 100 4.4A2.2 2.2 0 006 3zM2 13c.5-2.2 2-3.4 4-3.4s3.5 1.2 4 3.4M10.5 3.3a2.2 2.2 0 010 4M12 9.8c1 .5 1.7 1.6 2 3.2',
  penawaran: 'M4 2.5h6l2.5 2.5v8.5H4zM6 7.5h4.5M6 10h2.5',
  faktur: 'M4 2.5h6l2.5 2.5v8.5H4zM6 8h4.5M6 10.5h3',
  tagihan: 'M3.5 2.5h9v11l-2-1.2-1.5 1.2-1.5-1.2-1.5 1.2-1.5-1.2-1 1.2z',
  kas: 'M2.5 6.5L8 3l5.5 3.5M3.5 13h9M4.5 7.5v4M8 7.5v4M11.5 7.5v4',
  rekonsiliasi: 'M3 5.5h8.5l-2-2M13 10.5H4.5l2 2',
  ppn: 'M8 2.5a5.5 5.5 0 100 11 5.5 5.5 0 000-11zM6 10l4-4',
  coretax: 'M8 2.5v7M5 6.5l3 3 3-3M3 12.5h10',
  laporan: 'M3 13V8M6.5 13V4M10 13V9.5M13.5 13V6',
  jurnal: 'M3 4h10M3 8h10M3 12h6',
  akun: 'M3 3.5h3v3H3zM3 9.5h3v3H3zM8.5 5h4.5M8.5 11h4.5',
  pengaturan: 'M8 6a2 2 0 100 4 2 2 0 000-4zM8 2v2M8 12v2M2 8h2M12 8h2M3.8 3.8l1.4 1.4M10.8 10.8l1.4 1.4M3.8 12.2l1.4-1.4M10.8 5.2l1.4-1.4',
  persediaan: 'M2.5 5L8 2.5 13.5 5v6L8 13.5 2.5 11zM2.5 5L8 7.5 13.5 5M8 7.5v6',
  aset: 'M3 13.5V6l5-3 5 3v7.5M2 13.5h12M6 13.5v-3.5h4v3.5',
  pajak: 'M8 2.5a5.5 5.5 0 100 11 5.5 5.5 0 000-11zM6 10l4-4',
  reimburse: 'M3 6V4h10v8.5M3 8.5v4h4M9.5 8.5H5M7 6.5L5 8.5l2 2',
  persetujuan: 'M8 2.5a5.5 5.5 0 100 11 5.5 5.5 0 000-11zM5.7 8.1l1.6 1.6 3-3.3',
  admin: 'M8 2.5l4.5 2v3.5c0 2.8-2 4.8-4.5 5.5-2.5-.7-4.5-2.7-4.5-5.5V4.5z',
} as const

export type NavIconName = keyof typeof navIconPaths

export function NavIcon({ name, active }: { name: NavIconName; active?: boolean }) {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
      <path d={navIconPaths[name]} stroke={active ? '#191E27' : '#5A606B'} strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  )
}

/** Paper NavItem. Presentational: wrap it in a router link. */
export function NavItem({ label, active = false, count, dot = false, icon, className }: { label: ReactNode; active?: boolean; count?: ReactNode; dot?: boolean; icon?: ReactNode; className?: string }) {
  return (
    <div className={cx('flex h-[30px] items-center gap-2.5 rounded-[6px] px-2 transition-colors', active ? 'bg-raised' : 'hover:bg-raised/60', className)}>
      <span className={cx('flex size-4 shrink-0', active ? 'opacity-100' : 'opacity-90')}>{icon}</span>
      <span className={cx('flex-1 truncate font-sans text-[14px]', active ? 'font-medium text-ink' : 'text-ink-dim')}>{label}</span>
      {count !== undefined && count !== '' && <span className="font-mono text-[12px] text-ink-faint">{count}</span>}
      {dot && <span className="size-1.5 rounded-[3px] bg-carbon" />}
    </div>
  )
}

/** Section label between nav groups. */
export function NavSection({ children }: { children: ReactNode }) {
  return <p className="px-2 pt-3.5 pb-1 font-sans text-[11px] font-medium tracking-[0.04em] text-ink-faint uppercase">{children}</p>
}

/** Paper SearchField. md sits on a page, sm in the sidebar. */
export function SearchField({ size = 'md', shortcut = '⌘K', className, ...rest }: { size?: 'md' | 'sm'; shortcut?: string } & Omit<InputHTMLAttributes<HTMLInputElement>, 'size'>) {
  const md = size === 'md'
  return (
    <label
      className={cx(
        'flex items-center gap-2 font-sans',
        md ? 'h-9 rounded-[8px] border border-transparent bg-raised px-3' : 'h-8 rounded-[6px] border border-border bg-surface px-2.5',
        'focus-within:border-carbon',
        className,
      )}
    >
      <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden>
        <circle cx="7" cy="7" r="4.5" stroke="#8B909A" strokeWidth="1.5" />
        <path d="M10.5 10.5L13 13" stroke="#8B909A" strokeWidth="1.5" strokeLinecap="round" />
      </svg>
      <input type="search" className={cx('min-w-0 flex-1 bg-transparent text-ink outline-none placeholder:text-ink-faint', md ? 'text-[14px]' : 'text-[13px]')} {...rest} />
      {shortcut !== '' && (
        <span className={cx('rounded-[4px] px-1.5 py-0.5 font-mono text-[11px] text-ink-dim', md && 'border border-border bg-surface')}>{shortcut}</span>
      )}
    </label>
  )
}

/** The sidebar's search: looks like SearchField, opens the command palette. */
export function SearchButton({ label, shortcut = '⌘K', onClick, className }: { label: ReactNode; shortcut?: string; onClick: () => void; className?: string }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cx(
        'flex h-8 w-full items-center gap-2 rounded-[6px] border border-border bg-surface px-2.5 text-left font-sans hover:border-border-strong focus-visible:border-carbon focus-visible:outline-none',
        className,
      )}
    >
      <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden>
        <circle cx="7" cy="7" r="4.5" stroke="#8B909A" strokeWidth="1.5" />
        <path d="M10.5 10.5L13 13" stroke="#8B909A" strokeWidth="1.5" strokeLinecap="round" />
      </svg>
      <span className="min-w-0 flex-1 truncate text-[13px] text-ink-faint">{label}</span>
      <span className="rounded-[4px] px-1.5 py-0.5 font-mono text-[11px] text-ink-dim">{shortcut}</span>
    </button>
  )
}

/** The workspace header at the top of the sidebar: mark, business name, plan and the switch chevron. */
export function WorkspaceHeader({ name, plan, logo, className }: { name: ReactNode; plan?: ReactNode; logo?: string; className?: string }) {
  return (
    <div className={cx('flex w-full items-center gap-2.5 rounded-[6px] px-2 py-1 text-left font-sans', className)}>
      {logo ? <img src={logo} alt="" className="size-[22px] shrink-0 rounded-[5px] object-contain" /> : <NotulenMark size={22} />}
      <div className="flex min-w-0 flex-1 flex-col">
        <p className="truncate text-[14px] font-semibold text-ink">{name}</p>
        {plan && <p className="truncate text-[12px] text-ink-faint">{plan}</p>}
      </div>
      <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden>
        <path d="M5 6l3-3 3 3M5 10l3 3 3-3" stroke="#948E83" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </div>
  )
}

/** Paper Sidebar: workspace, search, nav, footer. 240px, canvas background. */
export function Sidebar({ workspace, search, children, footer, className }: { workspace: ReactNode; search?: ReactNode; children: ReactNode; footer?: ReactNode; className?: string }) {
  return (
    <aside className={cx('flex w-60 shrink-0 flex-col gap-5 self-stretch border-r border-border bg-canvas px-3 py-4 font-sans', className)}>
      {workspace}
      {search}
      <nav className="flex flex-1 flex-col gap-px overflow-y-auto">{children}</nav>
      {footer && <div className="flex flex-col gap-3">{footer}</div>}
    </aside>
  )
}

/** The Free plan card above Pengaturan in Paper's AppSidebar. */
export function ProNudge({ title, body, action }: { title: ReactNode; body: ReactNode; action: ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5 rounded-[8px] border border-border bg-surface p-3 font-sans">
      <p className="text-[13px] font-medium text-ink">{title}</p>
      <p className="text-[12px] leading-4 text-ink-dim">{body}</p>
      <div className="text-[12px] font-medium text-carbon">{action}</div>
    </div>
  )
}

/**
 * Paper AppSidebar: the Sidebar with Notulen's nav. The app passes the nav
 * items (wrapped in router links), the workspace switcher and the footer.
 */
export function AppSidebar({ workspace, search, children, proNudge, settings, className }: { workspace: ReactNode; search?: ReactNode; children: ReactNode; proNudge?: ReactNode; settings?: ReactNode; className?: string }) {
  return (
    <Sidebar
      className={className}
      workspace={workspace}
      search={search}
      footer={
        proNudge || settings ? (
          <>
            {proNudge}
            {settings}
          </>
        ) : undefined
      }
    >
      {children}
    </Sidebar>
  )
}
