import type { ReactNode } from 'react'
import { hasKey, useT, type MessageKey } from '@notulen/i18n'
import { Badge, cx, Table, TBody, TD, TH, THead, TR, type BadgeTone } from '@notulen/ui'
import { orderedEntities, type ImportPreset, type ImportStatus, type ImportSummary } from '../../lib/imports'

/** Translated name of an import entity, or the raw key for one the web app doesn't know yet. */
export function useEntityLabel() {
  const t = useT()
  return (e: string) => {
    const k = `imp.entity.${e}`
    return hasKey(k) ? t(k) : e
  }
}

/** Translated label of a mapping field ("name", "line.qty"). */
export function useFieldLabel() {
  const t = useT()
  return (f: string) => {
    const [scope, name] = f.includes('.') ? (f.split('.', 2) as [string, string]) : ['', f]
    const k = `imp.field.${name}`
    const base = hasKey(k) ? t(k) : name.replace(/_/g, ' ')
    if (scope === 'line') return t('imp.field.linePrefix', { field: base })
    if (scope === 'expense') return t('imp.field.expensePrefix', { field: base })
    return base
  }
}

/** Preset name and description in the UI language (descriptions fall back to the API's Indonesian text). */
export function usePresetText() {
  const t = useT()
  return (p: ImportPreset | undefined, locale: 'id' | 'en') => {
    if (!p) return { label: t('imp.preset.auto'), description: t('imp.preset.auto.desc') }
    const dk = `imp.preset.${p.id}.desc`
    return { label: locale === 'en' ? p.label_en : p.label, description: hasKey(dk) ? t(dk) : p.description }
  }
}

const STATUS_TONE: Record<ImportStatus, BadgeTone> = {
  uploaded: 'neutral',
  queued: 'warning',
  running: 'warning',
  committed: 'positive',
  failed: 'negative',
  undone: 'faint',
}

export function ImportStatusBadge({ status }: { status: ImportStatus }) {
  const t = useT()
  return <Badge tone={STATUS_TONE[status] ?? 'neutral'}>{t(`imp.status.${status}` as MessageKey)}</Badge>
}

/** Step header in the A2 import layout: a check when done, the number when current or ahead. */
export function StepHeader({ n, title, state, aside }: { n: number; title: ReactNode; state: 'done' | 'current' | 'todo'; aside?: ReactNode }) {
  return (
    <div className="flex items-center gap-2.5">
      <span
        className={cx(
          'flex size-5 shrink-0 items-center justify-center rounded-full text-[11px] font-semibold',
          state === 'done' ? 'bg-positive-tint text-positive' : state === 'current' ? 'bg-ink text-surface' : 'border border-border-strong text-ink-faint',
        )}
      >
        {state === 'done' ? (
          <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden>
            <path d="M2.5 6.2l2.3 2.3 4.7-5" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        ) : (
          n
        )}
      </span>
      <p className={cx('flex-1 text-[14px] font-medium', state === 'todo' ? 'text-ink-faint' : 'text-ink')}>{title}</p>
      {aside && <div className="text-[12px] text-ink-faint">{aside}</div>}
    </div>
  )
}

/** Per-entity counts of a preview or a finished import. */
export function SummaryTable({ summary, order, created = 'imp.col.toCreate' }: { summary: ImportSummary | null | undefined; order?: string[]; created?: MessageKey }) {
  const t = useT()
  const label = useEntityLabel()
  const rows = orderedEntities(summary, order)
  if (rows.length === 0) return <p className="text-[13px] text-ink-dim">{t('imp.summary.empty')}</p>
  return (
    <div className="overflow-hidden rounded-[8px] border border-border">
      <Table>
        <THead>
          <tr>
            <TH>{t('imp.col.entity')}</TH>
            <TH align="right">{t('imp.col.rows')}</TH>
            <TH align="right">{t(created)}</TH>
            <TH align="right">{t('imp.col.existing')}</TH>
            <TH align="right">{t('imp.col.skipped')}</TH>
            <TH align="right">{t('imp.col.failed')}</TH>
          </tr>
        </THead>
        <TBody>
          {rows.map(([e, c]) => (
            <TR key={e}>
              <TD>{label(e)}</TD>
              <TD align="right" mono>
                {c.rows}
              </TD>
              <TD align="right" mono className={c.created > 0 ? 'text-positive' : undefined}>
                {c.created}
              </TD>
              <TD align="right" mono muted>
                {c.existing}
              </TD>
              <TD align="right" mono muted>
                {c.skipped}
              </TD>
              <TD align="right" mono className={c.failed > 0 ? 'text-negative' : 'text-ink-dim'}>
                {c.failed}
              </TD>
            </TR>
          ))}
        </TBody>
      </Table>
    </div>
  )
}

/** Errors, warnings and notes with their sheet and cell. */
export function IssueTable({ issues, max = 200 }: { issues: Array<{ level: string; sheet: string; row: number; cell: string; code: string; message: string; file?: string }>; max?: number }) {
  const t = useT()
  if (issues.length === 0) return null
  const shown = issues.slice(0, max)
  return (
    <div className="flex flex-col gap-2">
      <div className="max-h-[360px] overflow-auto rounded-[8px] border border-border">
        <Table>
          <THead>
            <tr>
              <TH className="w-24">{t('imp.issue.level')}</TH>
              <TH className="w-56">{t('imp.issue.where')}</TH>
              <TH>{t('imp.issue.message')}</TH>
            </tr>
          </THead>
          <TBody>
            {shown.map((i, n) => (
              <TR key={n}>
                <TD>
                  <Badge tone={i.level === 'error' ? 'negative' : i.level === 'warning' ? 'warning' : 'faint'}>{t(`imp.level.${i.level === 'error' || i.level === 'warning' ? i.level : 'info'}`)}</Badge>
                </TD>
                <TD className="h-auto py-2 align-top">
                  <p className="truncate text-[13px] text-ink">{i.sheet || '–'}</p>
                  <p className="font-mono text-[12px] text-ink-dim">
                    {i.cell ? t('imp.issue.cell', { cell: i.cell }) : i.row > 0 ? t('imp.issue.row', { row: i.row }) : ''}
                  </p>
                </TD>
                <TD className="h-auto py-2 align-top">
                  <p className="text-[13px] text-ink">{i.message}</p>
                  {i.code && <p className="font-mono text-[11px] text-ink-faint">{i.code}</p>}
                </TD>
              </TR>
            ))}
          </TBody>
        </Table>
      </div>
      {issues.length > max && <p className="text-[12px] text-ink-faint">{t('imp.issue.more', { n: issues.length - max })}</p>}
    </div>
  )
}

/** File picker in the bank-import style: dashed box, file names in mono. */
export function FilePicker({ files, onChange, multiple = true, label, help }: { files: File[]; onChange: (f: File[]) => void; multiple?: boolean; label?: ReactNode; help?: ReactNode }) {
  const t = useT()
  return (
    <label className="flex cursor-pointer items-center gap-3 rounded-[8px] border border-dashed border-border-strong bg-canvas px-4 py-3.5 text-[13px] hover:border-ink">
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden className="shrink-0">
        <path d="M4 2.5h6l2.5 2.5v8.5H4zM6 8h4.5M6 10.5h3" stroke="#6D6C6B" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate font-mono text-ink">{files.length ? files.map((f) => f.name).join(', ') : (label ?? t('imp.files.pick'))}</span>
        <span className="text-[12px] text-ink-faint">{files.length ? t('imp.files.count', { n: files.length }) : (help ?? t('imp.files.help'))}</span>
      </span>
      <span className="text-ink-dim">{files.length ? t('imp.files.change') : t('imp.files.browse')}</span>
      <input
        type="file"
        multiple={multiple}
        accept=".csv,.txt,.xlsx,.xlsm"
        className="sr-only"
        onChange={(e) => {
          onChange(Array.from(e.target.files ?? []))
          e.target.value = ''
        }}
      />
    </label>
  )
}
