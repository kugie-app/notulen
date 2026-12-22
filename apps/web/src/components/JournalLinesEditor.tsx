import { useT } from '@notulen/i18n'
import { Combobox, cx, formatIDR, fromCents, MoneyInput, toCents, TotalRow } from '@notulen/ui'
import type { SelectOption } from '@notulen/ui'
import { LINE, useNextLine } from '../lib/keys'

export interface EditorLine {
  key: string
  account_id: string | null
  description: string
  debit: string
  credit: string
}

export function newLine(): EditorLine {
  return { key: crypto.randomUUID(), account_id: null, description: '', debit: '', credit: '' }
}

/** Debit and credit totals in cents, and whether the lines balance. */
export function lineTotals(lines: EditorLine[]) {
  let debit = 0n
  let credit = 0n
  for (const l of lines) {
    debit += toCents(l.debit) ?? 0n
    credit += toCents(l.credit) ?? 0n
  }
  const used = lines.filter((l) => l.account_id && ((toCents(l.debit) ?? 0n) !== 0n || (toCents(l.credit) ?? 0n) !== 0n))
  return { debit, credit, diff: debit - credit, balanced: debit === credit && debit > 0n && used.length >= 2, used }
}

/**
 * Balanced line editor for manual journals: account, description, debit,
 * credit, with live totals. One side per line: typing a debit clears the
 * credit and the other way round.
 */
export function JournalLinesEditor({
  lines,
  onChange,
  accounts,
  errors,
  showDescription = true,
}: {
  lines: EditorLine[]
  onChange: (lines: EditorLine[]) => void
  accounts: SelectOption[]
  /** "lines.0.account_id" style keys from the API */
  errors?: Record<string, string>
  showDescription?: boolean
}) {
  const t = useT()
  const totals = lineTotals(lines)
  const set = (i: number, patch: Partial<EditorLine>) => onChange(lines.map((l, j) => (j === i ? { ...l, ...patch } : l)))
  const add = () => onChange([...lines, newLine()])
  const onKeyDown = useNextLine(lines.length, add)
  return (
    <div className="flex flex-col" onKeyDown={onKeyDown}>
      <div className="flex h-8 items-center gap-3 border-y border-border bg-canvas px-4 font-sans text-[12px] text-ink-faint">
        <p className="w-[280px] shrink-0">{t('journal.account')}</p>
        {showDescription && <p className="flex-1">{t('journal.lineDescription')}</p>}
        <p className="w-40 shrink-0 text-right">{t('ledger.debit')}</p>
        <p className="w-40 shrink-0 text-right">{t('ledger.credit')}</p>
        <p className="w-8 shrink-0" />
      </div>
      {lines.map((l, i) => {
        const err = errors?.[`lines.${i}.account_id`]
        return (
          <div key={l.key} {...LINE} className={cx('flex items-start gap-3 border-b border-border px-4 py-1.5', err && 'bg-negative-tint/40')}>
            <div className="w-[280px] shrink-0">
              <Combobox compact value={l.account_id} onChange={(v) => set(i, { account_id: v })} options={accounts} placeholder={t('journal.pickAccount')} error={err} />
            </div>
            {showDescription && (
              <input
                className="h-8 min-w-0 flex-1 rounded-[8px] border border-transparent bg-transparent px-2 font-sans text-[14px] text-ink outline-none placeholder:text-ink-faint hover:border-border focus:border-carbon"
                value={l.description}
                placeholder={t('journal.lineDescription.placeholder')}
                aria-label={t('journal.lineDescription')}
                onChange={(e) => set(i, { description: e.target.value })}
              />
            )}
            <MoneyInput bare className="w-40 shrink-0" aria-label={t('ledger.debit')} value={l.debit} onChange={(v) => set(i, { debit: v, credit: v ? '' : l.credit })} />
            <MoneyInput bare className="w-40 shrink-0" aria-label={t('ledger.credit')} value={l.credit} onChange={(v) => set(i, { credit: v, debit: v ? '' : l.debit })} />
            <button
              type="button"
              aria-label={t('journal.removeLine')}
              disabled={lines.length <= 2}
              onClick={() => onChange(lines.filter((_, j) => j !== i))}
              className="mt-1 flex size-7 w-8 shrink-0 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink disabled:opacity-30"
            >
              <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden>
                <path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </button>
          </div>
        )
      })}
      <div className="flex items-start justify-between gap-6 px-4 pt-3">
        <button type="button" className="h-8 text-[13px] font-medium text-ink hover:underline" onClick={add}>
          + {t('journal.addLine')}
        </button>
        <div className="flex w-[360px] flex-col gap-2">
          <TotalRow label={t('ledger.debit')} value={formatIDR(fromCents(totals.debit))} />
          <TotalRow label={t('ledger.credit')} value={formatIDR(fromCents(totals.credit))} />
          <TotalRow
            emphasis
            label={totals.balanced ? t('journal.balanced') : t('journal.difference')}
            value={<span className={totals.balanced ? 'text-positive' : totals.diff === 0n ? 'text-ink-dim' : 'text-negative'}>{formatIDR(fromCents(totals.diff < 0n ? -totals.diff : totals.diff))}</span>}
          />
        </div>
      </div>
    </div>
  )
}
