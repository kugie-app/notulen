import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/react'
import type { ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { cx } from '../lib/cx'
import { Button } from './Button'

function initials(name: string): string {
  return name.replace(/^(PT|CV|UD)\s+/, '').slice(0, 2).toUpperCase()
}

/** Paper InvoiceTableHeader. Column widths match InvoiceRow. */
export function InvoiceTableHeader({ lead, number, customer, due, status, amount, trail }: { lead?: ReactNode; number: ReactNode; customer: ReactNode; due: ReactNode; status: ReactNode; amount: ReactNode; trail?: ReactNode }) {
  const cell = 'font-sans text-[12px] text-ink-faint'
  return (
    <div className="flex h-8 items-center gap-4 border-y border-border bg-canvas px-5">
      {lead}
      <p className={cx(cell, 'w-[160px] shrink-0')}>{number}</p>
      <p className={cx(cell, 'min-w-0 flex-1')}>{customer}</p>
      <p className={cx(cell, 'w-[100px] shrink-0')}>{due}</p>
      <p className={cx(cell, 'w-[120px] shrink-0')}>{status}</p>
      <p className={cx(cell, 'w-[130px] shrink-0 text-right')}>{amount}</p>
      {trail}
    </div>
  )
}

/** Paper InvoiceRow. lead and trail hold a checkbox and a menu; give the header the same widths. */
export function InvoiceRow({
  lead,
  trail,
  selected = false,
  number,
  customer,
  due,
  overdue = false,
  amount,
  status,
  last = false,
  onClick,
}: {
  lead?: ReactNode
  trail?: ReactNode
  selected?: boolean
  number: ReactNode
  customer: ReactNode
  due: ReactNode
  overdue?: boolean
  amount: ReactNode
  status?: ReactNode
  last?: boolean
  onClick?: () => void
}) {
  return (
    <div
      onClick={onClick}
      className={cx('flex h-[42px] items-center gap-4 px-5 font-sans', selected ? 'bg-carbon-tint' : 'bg-surface', !last && 'border-b border-border', onClick && 'cursor-pointer', onClick && !selected && 'hover:bg-canvas')}
    >
      {lead}
      <p className="w-[160px] shrink-0 truncate font-mono text-[13px] whitespace-nowrap text-ink-dim">{number}</p>
      <p className="min-w-0 flex-1 truncate text-[14px] text-ink">{customer}</p>
      <p className={cx('w-[100px] shrink-0 text-[13px]', overdue ? 'text-negative' : 'text-ink-dim')}>{due}</p>
      <div className="flex w-[120px] shrink-0">{status}</div>
      <p className="w-[130px] shrink-0 text-right font-mono text-[13px] font-medium text-ink">{amount}</p>
      {trail}
    </div>
  )
}

/** Paper LineItemRow: drag handle, item and description, qty with unit, price, total. */
export function LineItemRow({ item, description, qty, unit, price, total, last = false }: { item: ReactNode; description?: ReactNode; qty: ReactNode; unit?: ReactNode; price: ReactNode; total: ReactNode; last?: boolean }) {
  return (
    <div className={cx('flex min-h-[52px] items-center gap-3 px-4 py-2 font-sans', !last && 'border-b border-border')}>
      <div className="flex w-3 shrink-0 flex-col gap-0.5 opacity-50" aria-hidden>
        <div className="h-[1.5px] bg-ink-faint" />
        <div className="h-[1.5px] bg-ink-faint" />
        <div className="h-[1.5px] bg-ink-faint" />
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="text-[14px] text-ink">{item}</p>
        {description && <p className="text-[12px] text-ink-faint">{description}</p>}
      </div>
      <p className="w-20 shrink-0 text-right font-mono text-[13px] text-ink">
        {qty} {unit && <span className="font-sans text-ink-faint">{unit}</span>}
      </p>
      <p className="w-[130px] shrink-0 text-right font-mono text-[13px] text-ink">{price}</p>
      <p className="w-[140px] shrink-0 text-right font-mono text-[13px] font-medium text-ink">{total}</p>
    </div>
  )
}

/** Paper TotalRow. emphasis = the grand total, bigger with a rule above. */
export function TotalRow({ label, value, hint, emphasis = false, className }: { label: ReactNode; value: ReactNode; hint?: ReactNode; emphasis?: boolean; className?: string }) {
  return (
    <div className={cx('flex items-baseline justify-between gap-4 font-sans', emphasis && 'border-t border-border pt-3', className)}>
      <p className={cx('whitespace-nowrap', emphasis ? 'text-[14px] font-semibold text-ink' : 'text-[13px] text-ink-dim')}>
        {label}
        {hint && <span className="font-normal text-ink-faint">{'  '}{hint}</span>}
      </p>
      <p className={cx('font-mono whitespace-nowrap text-ink', emphasis ? 'text-[18px] font-semibold' : 'text-[13px]')}>{value}</p>
    </div>
  )
}

export type ContactKind = 'client' | 'supplier' | 'both' | 'foreign' | 'employee'

function ContactTag({ type, size }: { type: ContactKind; size: 'sm' | 'md' }) {
  const t = useT()
  return (
    <p
      className={cx(
        'rounded-[6px] whitespace-nowrap',
        size === 'sm' ? 'px-1.5 py-0.5 text-[11px]' : 'px-2 py-0.5 text-[12px]',
        type === 'foreign' ? 'bg-warning-tint text-warning' : 'bg-raised text-ink-dim',
      )}
    >
      {t(`ui.contact.${type}`)}
    </p>
  )
}

function Initials({ name }: { name: string }) {
  return (
    <div className="flex size-7 shrink-0 items-center justify-center rounded-[6px] border border-border bg-canvas">
      <p className="text-[11px] font-semibold text-ink-dim">{initials(name)}</p>
    </div>
  )
}

/** Paper ContactRow, and its header when header is set. */
export function ContactRow({
  name = '',
  type = 'client',
  taxId,
  receivable,
  payable,
  lastActivity,
  late = false,
  header = false,
  last = false,
  onClick,
}: {
  name?: string
  type?: ContactKind
  taxId?: ReactNode
  receivable?: ReactNode
  payable?: ReactNode
  lastActivity?: ReactNode
  late?: boolean
  header?: boolean
  last?: boolean
  onClick?: () => void
}) {
  const t = useT()
  if (header) {
    return (
      <div className="flex h-8 items-center gap-4 border-b border-border bg-canvas px-4 font-sans text-[12px] text-ink-faint">
        <p className="flex-1 basis-0">{t('ui.contactRow.name')}</p>
        <p className="w-[170px]">{t('ui.contactRow.type')}</p>
        <p className="w-[130px] text-right">{t('ui.contactRow.receivable')}</p>
        <p className="w-[130px] text-right">{t('ui.contactRow.payable')}</p>
        <p className="w-[140px]">{t('ui.contactRow.last')}</p>
      </div>
    )
  }
  return (
    <div onClick={onClick} className={cx('flex h-[52px] items-center gap-4 px-4 font-sans', !last && 'border-b border-border', onClick && 'cursor-pointer hover:bg-canvas')}>
      <div className="flex min-w-0 flex-1 basis-0 items-center gap-2.5">
        <Initials name={name} />
        <div className="flex min-w-0 flex-col gap-px">
          <p className="truncate text-[14px] text-ink">{name}</p>
          {taxId && <p className="truncate text-[12px] text-ink-faint">{taxId}</p>}
        </div>
      </div>
      <div className="flex w-[170px]">
        <ContactTag type={type} size="md" />
      </div>
      <p className={cx('w-[130px] text-right font-mono text-[13px]', !receivable ? 'text-ink-faint' : late ? 'text-negative' : 'text-ink')}>{receivable || '–'}</p>
      <p className={cx('w-[130px] text-right font-mono text-[13px]', !payable ? 'text-ink-faint' : 'text-ink')}>{payable || '–'}</p>
      <p className="w-[140px] truncate text-[12px] text-ink-dim">{lastActivity}</p>
    </div>
  )
}

/** Paper ContactOption: a contact in a picker list. */
export function ContactOption({ name, type = 'client', taxId, selected = false }: { name: string; type?: ContactKind; taxId?: ReactNode; selected?: boolean }) {
  return (
    <div className={cx('flex items-center gap-2.5 rounded-[6px] px-2.5 py-2 font-sans', selected && 'bg-raised')}>
      <Initials name={name} />
      <div className="flex min-w-0 flex-1 flex-col gap-px">
        <p className={cx('truncate text-[13px] text-ink', selected && 'font-medium')}>{name}</p>
        {taxId && <p className="truncate text-[11px] text-ink-faint">{taxId}</p>}
      </div>
      <ContactTag type={type} size="sm" />
    </div>
  )
}

/** Paper PreviewRow: one line in a HoverPreview. */
export function PreviewRow({ name, reference, amount, late = false }: { name: ReactNode; reference?: ReactNode; amount: ReactNode; late?: boolean }) {
  return (
    <div className="flex items-center gap-3 py-2 font-sans">
      <div className="flex flex-1 flex-col gap-0.5">
        <p className="text-[13px] whitespace-nowrap text-ink">{name}</p>
        {reference && <p className={cx('text-[12px] whitespace-nowrap', late ? 'text-negative' : 'text-ink-faint')}>{reference}</p>}
      </div>
      <p className="font-mono text-[13px] font-medium whitespace-nowrap text-ink">{amount}</p>
    </div>
  )
}

/** Paper HoverPreview: the popover a StatCard shows on hover. */
export function HoverPreview({ title, summary, link, caret = 'top', children, className }: { title: ReactNode; summary?: ReactNode; link?: ReactNode; caret?: 'top' | 'bottom' | 'none'; children: ReactNode; className?: string }) {
  return (
    <div className={cx('relative flex w-80 flex-col rounded-[12px] border border-border bg-surface px-4 py-3.5 font-sans shadow-[var(--shadow-pop)]', className)}>
      {caret === 'top' && <div className="absolute -top-1.5 left-7 size-2.5 rotate-45 border-t border-l border-border bg-surface" />}
      {caret === 'bottom' && <div className="absolute -bottom-1.5 left-7 size-2.5 rotate-45 border-r border-b border-border bg-surface" />}
      <div className="flex flex-col gap-0.5 border-b border-border pb-1.5">
        <p className="text-[13px] font-semibold text-ink">{title}</p>
        {summary && <p className="pb-1 text-[12px] text-ink-faint">{summary}</p>}
      </div>
      <div className="flex flex-col">{children}</div>
      {link && <div className="border-t border-border pt-2 text-[12px] font-medium text-ink-dim">{link} →</div>}
    </div>
  )
}

/** Paper ActionTask: an item on the "Perlu tindakan" page. */
export function ActionTask({
  title,
  reason,
  area,
  age,
  rule,
  tone = 'negative',
  doLabel,
  onDo,
  snoozeMenu,
  state = 'open',
  snoozedUntil,
  onUnsnooze,
  highlighted = false,
  last = false,
  icon,
}: {
  title: ReactNode
  reason?: ReactNode
  area?: ReactNode
  age?: ReactNode
  rule?: ReactNode
  tone?: 'negative' | 'warning' | 'neutral'
  doLabel: ReactNode
  onDo?: () => void
  /** The snooze control, usually a SnoozeMenu */
  snoozeMenu?: ReactNode
  state?: 'open' | 'snoozed' | 'done'
  snoozedUntil?: ReactNode
  onUnsnooze?: () => void
  highlighted?: boolean
  last?: boolean
  icon?: ReactNode
}) {
  const t = useT()
  const ageCls = { negative: 'text-negative bg-negative-tint', warning: 'text-warning bg-warning-tint', neutral: 'text-ink-faint bg-raised' }[tone]
  return (
    <div className={cx('flex items-center gap-3.5 px-5 py-4 font-sans', highlighted && 'bg-canvas', !last && 'border-b border-border', state === 'done' && 'opacity-55')}>
      <div className="flex size-8 shrink-0 items-center justify-center rounded-[8px] bg-raised">{icon}</div>
      <div className="flex min-w-0 flex-1 basis-0 flex-col gap-[3px]">
        <p className={cx('text-[14px] font-medium text-ink', state === 'done' && 'line-through')}>{title}</p>
        {reason && <p className="text-[13px] leading-[18px] text-ink-dim">{reason}</p>}
        <div className="flex items-center gap-2 pt-[3px]">
          {age && <p className={cx('rounded-[4px] px-1.5 py-px font-mono text-[11px] font-medium whitespace-nowrap', ageCls)}>{age}</p>}
          {area && <p className="text-[12px] whitespace-nowrap text-ink-faint">{area}</p>}
          {rule && <p className="text-[12px] whitespace-nowrap text-ink-faint">· {rule}</p>}
        </div>
      </div>
      {state === 'open' && (
        <div className="flex shrink-0 items-center gap-2">
          {snoozeMenu}
          <Button
            label={doLabel}
            variant={highlighted ? 'primary' : 'inverse'}
            size="sm"
            onClick={onDo}
            icon={
              <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden>
                <path d="M2.5 6h7M6.5 3l3 3-3 3" stroke={highlighted ? '#0C0A08' : '#FFFFFF'} strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
              </svg>
            }
          />
        </div>
      )}
      {state === 'snoozed' && (
        <div className="flex shrink-0 items-center gap-2.5">
          <p className="text-[12px] whitespace-nowrap text-ink-dim">{t('ui.action.snoozedUntil', { date: String(snoozedUntil ?? '') })}</p>
          <Button label={t('ui.action.showAgain')} variant="ghost" size="sm" onClick={onUnsnooze} />
        </div>
      )}
      {state === 'done' && <p className="shrink-0 text-[12px] whitespace-nowrap text-positive">{t('ui.action.done')}</p>}
    </div>
  )
}

export interface SnoozeOption {
  key: string
  label: ReactNode
  date: ReactNode
}

/** Paper SnoozeMenu as a Headless UI menu behind a "Tunda" button. */
export function SnoozeMenu({ options, onSnooze, onPickDate, onTurnOff }: { options: SnoozeOption[]; onSnooze: (key: string) => void; onPickDate?: () => void; onTurnOff?: () => void }) {
  const t = useT()
  const clock = (
    <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden>
      <path d="M8 2.5a5.5 5.5 0 100 11 5.5 5.5 0 000-11zM8 5v3.2l2 1.3" stroke="#0C0A08" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  )
  const row = 'flex h-[34px] items-center gap-2.5 rounded-[6px] px-2.5 data-[focus]:bg-raised'
  return (
    <Menu>
      <MenuButton as={Button} variant="secondary" size="sm" icon={clock} label={t('ui.snooze.button')} />
      <MenuItems anchor="bottom end" className="z-50 flex w-[280px] flex-col rounded-[10px] border border-border bg-surface p-1.5 font-sans shadow-[var(--shadow-pop)] outline-none [--anchor-gap:4px]">
        <p className="px-2.5 pt-1.5 pb-2 text-[11px] font-medium tracking-[0.04em] text-ink-faint uppercase">{t('ui.snooze.title')}</p>
        {options.map((o, i) => (
          <MenuItem key={o.key} as="button" type="button" onClick={() => onSnooze(o.key)} className={row}>
            <span className="flex-1 text-left text-[13px] text-ink">{o.label}</span>
            <span className="text-[12px] text-ink-faint">{o.date}</span>
            <span className="flex size-[18px] items-center justify-center rounded-[4px] border border-border font-mono text-[11px] text-ink-faint">{i + 1}</span>
          </MenuItem>
        ))}
        <div className="mx-1 my-1.5 h-px bg-border" />
        {onPickDate && (
          <MenuItem as="button" type="button" onClick={onPickDate} className={row}>
            <span className="flex-1 text-left text-[13px] text-ink">{t('ui.snooze.pickDate')}</span>
          </MenuItem>
        )}
        {onTurnOff && (
          <MenuItem as="button" type="button" onClick={onTurnOff} className={row}>
            <span className="flex-1 text-left text-[13px] text-ink-dim">{t('ui.snooze.turnOff')}</span>
          </MenuItem>
        )}
      </MenuItems>
    </Menu>
  )
}

/** Paper StatementLine: one bank statement line in reconciliation. */
export function StatementLine({
  date,
  description,
  amount,
  direction = 'in',
  suggestion,
  kind = 'match',
  state = 'open',
  selected = false,
  onClick,
}: {
  date: ReactNode
  description: ReactNode
  amount: ReactNode
  direction?: 'in' | 'out'
  suggestion?: ReactNode
  kind?: 'match' | 'rule' | 'none'
  state?: 'open' | 'matched' | 'skipped'
  selected?: boolean
  onClick?: () => void
}) {
  const t = useT()
  const sugColor = kind === 'match' ? 'text-carbon' : kind === 'rule' ? 'text-ink-dim' : 'text-warning'
  return (
    <div
      onClick={onClick}
      className={cx('flex gap-2.5 border-b border-border px-4 py-3 font-sans', selected && 'bg-carbon-tint shadow-[inset_2px_0_0_var(--color-carbon)]', state !== 'open' && 'opacity-50', onClick && 'cursor-pointer')}
    >
      <div className="flex min-w-0 flex-1 basis-0 flex-col gap-1">
        <div className="flex items-center gap-2">
          <p className="w-11 shrink-0 text-[12px] text-ink-faint">{date}</p>
          <p className="min-w-0 flex-1 basis-0 truncate font-mono text-[12px] text-ink">{description}</p>
          <p className={cx('shrink-0 font-mono text-[12px] font-medium', direction === 'in' ? 'text-positive' : 'text-ink')}>
            {direction === 'in' ? '+' : '−'}
            {amount}
          </p>
        </div>
        <div className="flex items-center gap-2 pl-[52px]">
          {state === 'matched' && <p className="text-[12px] text-positive">✓ {t('ui.statement.matched')}</p>}
          {state === 'skipped' && <p className="text-[12px] text-ink-faint">{t('ui.statement.skipped')}</p>}
          {state === 'open' && (
            <p className={cx('text-[12px] whitespace-nowrap', sugColor)}>
              {kind === 'rule' ? t('ui.statement.rule') + ' ' : ''}
              {kind === 'none' ? t('ui.statement.noSuggestion') : suggestion}
            </p>
          )}
        </div>
      </div>
    </div>
  )
}

/** Paper AuditRow: one entry of the audit trail. */
export function AuditRow({
  time,
  actor,
  actorKind = 'person',
  action,
  object,
  detail,
  result = 'ok',
  selected = false,
  last = false,
  onClick,
}: {
  time: ReactNode
  actor: string
  actorKind?: 'person' | 'agent' | 'system'
  action: ReactNode
  object: ReactNode
  detail?: ReactNode
  result?: 'ok' | 'denied'
  selected?: boolean
  last?: boolean
  onClick?: () => void
}) {
  const t = useT()
  return (
    <div
      onClick={onClick}
      className={cx('flex h-12 items-center gap-4 px-4 font-sans', !last && 'border-b border-border', selected && 'bg-carbon-tint', onClick && 'cursor-pointer hover:bg-canvas')}
    >
      <p className="w-[104px] shrink-0 font-mono text-[12px] whitespace-nowrap text-ink-faint">{time}</p>
      <div className="flex w-[170px] shrink-0 items-center gap-2">
        <p
          className={cx(
            'flex size-[22px] shrink-0 items-center justify-center text-[10px] font-semibold',
            actorKind === 'person' ? 'rounded-full' : 'rounded-[5px]',
            actorKind === 'agent' ? 'bg-ink text-white' : 'bg-raised text-ink-dim',
          )}
        >
          {actor.slice(0, 2).toUpperCase()}
        </p>
        <p className="truncate text-[13px] text-ink">{actor}</p>
        {actorKind === 'agent' && <p className="rounded-[4px] border border-ink px-[5px] py-px text-[10px] font-medium text-ink">{t('ui.audit.agent')}</p>}
      </div>
      <p className={cx('w-[150px] shrink-0 truncate text-[13px]', result === 'denied' ? 'text-negative' : 'text-ink-dim')}>{action}</p>
      <p className="w-[230px] shrink-0 truncate text-[13px] text-ink">{object}</p>
      <p className="min-w-0 flex-1 basis-0 truncate text-[12px] text-ink-faint">{detail}</p>
    </div>
  )
}
