import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/react'
import type { ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { Button, Checkbox } from '@notulen/ui'

export interface RowAction {
  label: string
  go: () => void
}

/** Keeps a control inside a clickable row from opening the row. */
export function RowControl({ children, className, onMouseEnter }: { children?: ReactNode; className?: string; onMouseEnter?: () => void }) {
  return (
    <div className={className} onClick={(e) => e.stopPropagation()} onMouseEnter={onMouseEnter}>
      {children}
    </div>
  )
}

/** The "⋯" menu at the end of a list row. */
export function RowMenu({ name, actions }: { name: string; actions: RowAction[] }) {
  const t = useT()
  if (actions.length === 0) return null
  return (
    <Menu>
      <MenuButton aria-label={t('bulk.menu', { name })} className="flex size-7 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink focus-visible:outline-2 focus-visible:outline-ink data-[open]:bg-raised data-[open]:text-ink">
        <svg width="14" height="14" viewBox="0 0 16 16" fill="currentColor" aria-hidden>
          <circle cx="3" cy="8" r="1.4" />
          <circle cx="8" cy="8" r="1.4" />
          <circle cx="13" cy="8" r="1.4" />
        </svg>
      </MenuButton>
      <MenuItems anchor="bottom end" className="z-50 flex w-56 flex-col rounded-[10px] border border-border bg-surface p-1.5 font-sans shadow-[var(--shadow-pop)] outline-none [--anchor-gap:4px]">
        {actions.map((a) => (
          <MenuItem key={a.label}>
            <button type="button" onClick={a.go} className="rounded-[6px] px-2.5 py-2 text-left text-[13px] text-ink data-[focus]:bg-raised">
              {a.label}
            </button>
          </MenuItem>
        ))}
      </MenuItems>
    </Menu>
  )
}

/** A row's or the header's checkbox, with a name for screen readers. */
export function RowCheck({ name, checked, onChange }: { name: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <span role="group" aria-label={name} className="flex size-4">
      <Checkbox checked={checked} onChange={onChange} />
    </span>
  )
}

export interface BulkAction extends RowAction {
  disabled?: boolean
  /** Why it is disabled, or a note */
  note?: string
}

/** What can be done with the ticked rows. Stays in view at the bottom of the list. */
export function SelectionBar({ count, total, actions, onClear }: { count: number; total: ReactNode; actions: BulkAction[]; onClear: () => void }) {
  const t = useT()
  if (count === 0) return null
  const note = actions.find((a) => a.note)?.note
  return (
    <div role="region" aria-label={t('bulk.selection')} className="sticky bottom-4 z-20 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-[10px] border border-border-strong bg-surface px-4 py-2.5 shadow-[var(--shadow-pop)]">
      <p className="text-[13px] font-medium text-ink">
        {t('bulk.selected', { n: count })} <span className="font-mono font-normal text-ink-dim">· {total}</span>
      </p>
      {note && <p className="min-w-0 text-[12px] text-ink-faint">{note}</p>}
      <div className="ml-auto flex flex-wrap gap-2">
        <Button size="sm" variant="ghost" label={t('bulk.clear')} onClick={onClear} />
        {actions.map((a) => (
          <Button key={a.label} size="sm" variant="secondary" label={a.label} disabled={a.disabled} onClick={a.go} />
        ))}
      </div>
    </div>
  )
}
