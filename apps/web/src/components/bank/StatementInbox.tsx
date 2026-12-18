import { useEffect, useMemo, useState } from 'react'
import { formatDate, useLocale, useT, type TFunction } from '@notulen/i18n'
import { Amount, Button, cx, Dialog, EmptyState, formatIDR, Kbd, PageSpinner, StatementLine, Checkbox, toCents, fromCents } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import {
  absAmount,
  isMoneyIn,
  lineState,
  newestFirst,
  pageRange,
  STATEMENT_PAGE,
  suggestionKind,
  useBookLines,
  useStatementPage,
  type Candidate,
  type LineView,
  type Suggestion,
} from '../../lib/bank'
import { errorMessage } from '../../lib/errors'
import { can } from '../../lib/grants'
import { useSave } from '../../lib/mutation'
import { useBusiness } from '../../lib/queries'
import { Notice } from '../AuthLayout'
import { SourceLabel, useAccountLabel } from './BankCommon'
import { CreateFromLineDialog } from './BankDialogs'

const ledgerKey = (businessId: string) => ['biz', businessId, 'ledger']

/** One-line text of a suggestion for the list on the left. */
function suggestionText(s: Suggestion | undefined, accountLabel: (id: string) => string, t: TFunction): string {
  if (!s) return ''
  if (s.kind === 'rule' && s.rule) return `${s.rule.name} → ${accountLabel(s.rule.target_account_id)}`
  const c = s.candidate
  if (!c) return ''
  const who = c.contact_name || c.memo || c.description
  return [c.source_number || c.number, who].filter(Boolean).join(' · ') || t('bank.inbox.bookLine')
}

/**
 * The statement inbox of one account (Paper R1): bank lines on the left,
 * the selected line with Notulen's suggestions on the right. Match, skip or
 * record a new transaction; ↑/↓ move between lines.
 */
export function StatementInbox({ businessId, accountId, accountName, lineId, onSelect }: { businessId: string; accountId: string; accountName: string; lineId?: string; onSelect: (id: string | undefined) => void }) {
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const canEdit = can(grants, 'bank', 'edit')
  const [offset, setOffset] = useState(0)
  useEffect(() => setOffset(0), [accountId])
  const q = useStatementPage(businessId, accountId, offset)
  const accountLabel = useAccountLabel(businessId)
  const rows = useMemo(() => newestFirst(q.data?.items ?? []), [q.data])
  const total = q.data?.total ?? 0
  const page = pageRange(offset, rows.length, total)
  const withSuggestion = rows.filter((r) => r.status === 'unmatched' && (r.suggestions?.length ?? 0) > 0).length
  const selected = rows.find((r) => r.id === lineId) ?? rows.find((r) => r.status === 'unmatched') ?? rows[0]

  const nextOpen = (afterId: string) => {
    const i = rows.findIndex((r) => r.id === afterId)
    const after = [...rows.slice(i + 1), ...rows.slice(0, Math.max(i, 0))].find((r) => r.status === 'unmatched' && r.id !== afterId)
    onSelect(after?.id)
  }
  const move = (dir: 1 | -1) => {
    if (!selected) return
    const i = rows.findIndex((r) => r.id === selected.id)
    const n = rows[i + dir]
    if (n) onSelect(n.id)
  }

  if (q.isPending) return <PageSpinner />
  if (q.error) return <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
  if (rows.length === 0 && offset === 0) return <EmptyState title={t('bank.inbox.empty')} description={t('bank.inbox.emptyBody')} />

  return (
    <div className="flex min-h-[560px] overflow-hidden rounded-[10px] border border-border">
      <div className="flex w-[360px] shrink-0 flex-col border-r border-border xl:w-[420px]">
        <div className="flex h-9 shrink-0 items-center justify-between border-b border-border px-4 text-[12px] text-ink-faint">
          <span>{t('bank.inbox.listHead')}</span>
          <span>{t('bank.inbox.withSuggestion', { n: withSuggestion })}</span>
        </div>
        {(page.prev || page.next) && (
          <div className="flex h-9 shrink-0 items-center justify-between gap-2 border-b border-border px-4 text-[12px] text-ink-faint">
            <span>{t('bank.inbox.range', { from: page.from, to: page.to, total })}</span>
            <span className="flex gap-1">
              <Button size="sm" variant="ghost" label={t('bank.inbox.newer')} disabled={!page.prev || q.isFetching} onClick={() => setOffset(Math.max(0, offset - STATEMENT_PAGE))} />
              <Button size="sm" variant="ghost" label={t('bank.inbox.older')} disabled={!page.next || q.isFetching} onClick={() => setOffset(offset + STATEMENT_PAGE)} />
            </span>
          </div>
        )}
        <div className="max-h-[70vh] overflow-y-auto">
          {rows.map((r) => {
            const best = r.suggestions?.[0]
            const matchedText = r.matches?.length ? r.matches.map((m) => m.source_number || m.number).join(', ') : undefined
            return (
              <StatementLine
                key={r.id}
                date={formatDate(r.date, locale, 'short')}
                description={r.description}
                amount={formatIDR(absAmount(r.amount), { symbol: false })}
                direction={isMoneyIn(r.amount) ? 'in' : 'out'}
                kind={suggestionKind(best)}
                suggestion={r.status === 'unmatched' ? suggestionText(best, accountLabel, t) : matchedText}
                state={lineState(r.status)}
                selected={r.id === selected?.id}
                onClick={() => onSelect(r.id)}
              />
            )
          })}
        </div>
      </div>
      <div className="min-w-0 flex-1">
        {selected && (
          <LinePane
            key={selected.id + selected.status}
            businessId={businessId}
            line={selected}
            accountName={accountName}
            canEdit={canEdit}
            canCreate={can(grants, 'bank', 'create')}
            onDone={() => nextOpen(selected.id)}
            onMove={move}
          />
        )}
      </div>
    </div>
  )
}

function reasonChecks(s: Suggestion, t: TFunction): string[] {
  const out = [t('bank.reason.amount')]
  if (s.reason === 'reference') out.push(t('bank.reason.reference'))
  if (s.days_apart !== undefined) out.push(s.days_apart === 0 ? t('bank.reason.sameDay') : t('bank.reason.daysApart', { n: s.days_apart }))
  else if (s.reason === 'amount_date') out.push(t('bank.reason.date'))
  return out
}

function LinePane({
  businessId,
  line,
  accountName,
  canEdit,
  canCreate,
  onDone,
  onMove,
}: {
  businessId: string
  line: LineView
  accountName: string
  canEdit: boolean
  canCreate: boolean
  onDone: () => void
  onMove: (dir: 1 | -1) => void
}) {
  const t = useT()
  const { locale } = useLocale()
  const accountLabel = useAccountLabel(businessId)
  const suggestions = line.suggestions ?? []
  const [pick, setPick] = useState(0)
  const [creating, setCreating] = useState(false)
  const [searching, setSearching] = useState(false)
  const chosen = suggestions[pick]
  const inflow = isMoneyIn(line.amount)

  const match = useSave({
    mutationFn: (ids: string[], ctx) => api.post(biz(businessId, '/bank-statement-lines/match'), { statement_line_ids: [line.id], journal_line_ids: ids }, ctx),
    invalidate: () => [ledgerKey(businessId)],
    success: 'bank.line.matched',
    quietCodes: ['amount_mismatch', 'already_matched', 'already_reconciled'],
    onSuccess: onDone,
  })
  const applyRule = useSave({
    mutationFn: (ruleId: string, ctx) => api.post(biz(businessId, `/bank-statement-lines/${line.id}/create`), { kind: 'transaction', rule_id: ruleId }, ctx),
    invalidate: () => [ledgerKey(businessId)],
    success: 'bank.line.created',
    quietCodes: ['period_locked'],
    onSuccess: onDone,
  })
  const ignore = useSave({
    mutationFn: (on: boolean, ctx) => api.post(biz(businessId, `/bank-statement-lines/${line.id}/${on ? 'ignore' : 'unignore'}`), undefined, ctx),
    invalidate: () => [ledgerKey(businessId)],
    onSuccess: (_d, on) => {
      if (on) onDone()
    },
  })
  const unmatch = useSave({
    mutationFn: (_: void, ctx) => api.post(biz(businessId, `/bank-statement-lines/${line.id}/unmatch`), undefined, ctx),
    invalidate: () => [ledgerKey(businessId)],
    success: 'bank.line.unmatched',
    quietCodes: ['already_reconciled', 'reconciled'],
  })
  const busy = match.isPending || applyRule.isPending || ignore.isPending
  const doMatch = () => {
    if (!chosen || !canEdit || busy) return
    if (chosen.kind === 'rule' && chosen.rule && canCreate) applyRule.mutate(chosen.rule.id)
    else if (chosen.candidate) match.mutate([chosen.candidate.journal_line_id])
  }
  const err = [match.error, applyRule.error, unmatch.error].find(Boolean)

  // Keyboard: ↑/↓ move, Enter match, S skip, C create. Not while typing or in a dialog.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null
      if (creating || searching || e.metaKey || e.ctrlKey || e.altKey) return
      if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable || el.closest('[role="dialog"]'))) return
      if (e.key === 'ArrowDown') onMove(1)
      else if (e.key === 'ArrowUp') onMove(-1)
      else if (line.status !== 'unmatched') return
      else if (e.key === 'Enter') doMatch()
      else if ((e.key === 's' || e.key === 'S') && canEdit) ignore.mutate(true)
      else if ((e.key === 'c' || e.key === 'C') && canCreate) setCreating(true)
      else return
      e.preventDefault()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  return (
    <div className="mx-auto flex w-full max-w-[760px] flex-col gap-5 px-6 pt-8 pb-6 xl:px-10">
      <div className="flex flex-col gap-2">
        <p className="text-[12px] text-ink-faint">{t('bank.inbox.onStatement', { account: accountName, date: formatDate(line.date, locale, 'long') })}</p>
        <p className={cx('text-[32px] leading-10 font-semibold tracking-[-0.02em]', inflow ? 'text-positive' : 'text-ink')}>
          {inflow ? '+ ' : '− '}
          {formatIDR(absAmount(line.amount))}
        </p>
        <p className="font-mono text-[13px] text-ink-dim">
          {line.description}
          {line.reference ? ` · ref ${line.reference}` : ''}
        </p>
      </div>

      {line.status === 'unmatched' ? (
        <>
          <div className="flex items-center gap-2.5">
            <div className="h-px flex-1 bg-border" />
            <p className="text-[12px] text-ink-faint">{t('bank.inbox.suggestions')}</p>
            <div className="h-px flex-1 bg-border" />
          </div>
          {suggestions.length === 0 ? (
            <div className="rounded-[8px] border border-dashed border-border-strong px-[18px] py-4 text-[13px] text-ink-dim">{t('bank.inbox.noSuggestion')}</div>
          ) : (
            <div className="flex flex-col gap-2">
              {suggestions.slice(0, 4).map((s, i) => (
                <SuggestionCard key={i} s={s} active={i === pick} onClick={() => setPick(i)} businessId={businessId} />
              ))}
            </div>
          )}
          {chosen && <JournalPreview businessId={businessId} line={line} s={chosen} />}
          {canEdit && (
            <div className="flex flex-wrap items-center gap-2">
              <span className="pr-1 text-[13px] text-ink-dim">{t('bank.inbox.notThis')}</span>
              <Button
                variant="secondary"
                size="sm"
                label={t('bank.inbox.searchBook')}
                onClick={() => setSearching(true)}
                icon={
                  <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden>
                    <circle cx="7" cy="7" r="4.5" stroke="#0C0A08" strokeWidth="1.4" />
                    <path d="M10.5 10.5L13.5 13.5" stroke="#0C0A08" strokeWidth="1.4" strokeLinecap="round" />
                  </svg>
                }
              />
            </div>
          )}
          {err ? <Notice tone="error">{errorMessage(err, t)}</Notice> : null}
          {canEdit && (
            <div className="flex flex-wrap items-center gap-2.5 pt-1">
              <Button label={t('bank.inbox.match')} shortcut="⏎" disabled={!chosen} loading={match.isPending || applyRule.isPending} onClick={doMatch} />
              <Button variant="secondary" label={t('bank.inbox.skip')} shortcut="S" loading={ignore.isPending} onClick={() => ignore.mutate(true)} />
              {canCreate && <Button variant="ghost" label={t('bank.inbox.create')} shortcut="C" onClick={() => setCreating(true)} />}
              <div className="flex-1" />
              <div className="hidden items-center gap-3 xl:flex">
                <Kbd keyLabel="↑" />
                <Kbd keyLabel="↓" label={t('bank.inbox.moveRows')} />
              </div>
            </div>
          )}
        </>
      ) : line.status === 'ignored' ? (
        <div className="flex flex-col gap-3">
          <Notice>{t('bank.inbox.skipped')}</Notice>
          {canEdit && <Button variant="secondary" className="self-start" label={t('bank.inbox.unskip')} loading={ignore.isPending} onClick={() => ignore.mutate(false)} />}
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          <p className="text-[13px] font-medium text-positive">✓ {line.status === 'created' ? t('bank.inbox.createdHere') : t('bank.inbox.matchedTo')}</p>
          <div className="overflow-hidden rounded-[8px] border border-border">
            {(line.matches ?? []).map((m) => (
              <div key={m.journal_line_id} className="flex items-center gap-3 border-b border-border px-4 py-3 last:border-b-0">
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <p className="truncate text-[14px] text-ink">{[m.source_number || m.number, m.contact_name].filter(Boolean).join(' · ')}</p>
                  <p className="text-[12px] text-ink-dim">
                    <SourceLabel source={m.source_type} /> · {formatDate(m.date, locale)} · <span className="font-mono">{m.number}</span>
                  </p>
                </div>
                <Amount value={m.amount} signed className="text-[13px]" />
              </div>
            ))}
          </div>
          {canEdit && <Button variant="secondary" className="self-start" label={t('bank.inbox.unmatch')} loading={unmatch.isPending} onClick={() => unmatch.mutate()} />}
          {err ? <Notice tone="error">{errorMessage(err, t)}</Notice> : null}
          <p className="text-[12px] text-ink-faint">{t('bank.inbox.accountLine', { account: accountLabel(line.account_id) })}</p>
        </div>
      )}
      {creating && <CreateFromLineDialog businessId={businessId} line={line} open={creating} onClose={() => setCreating(false)} onDone={onDone} />}
      {searching && (
        <BookPicker
          businessId={businessId}
          line={line}
          open={searching}
          onClose={() => setSearching(false)}
          loading={match.isPending}
          onPick={(ids) => match.mutate(ids)}
        />
      )}
    </div>
  )
}

function SuggestionCard({ s, active, onClick, businessId }: { s: Suggestion; active: boolean; onClick: () => void; businessId: string }) {
  const t = useT()
  const { locale } = useLocale()
  const accountLabel = useAccountLabel(businessId)
  const c = s.candidate
  return (
    <button
      type="button"
      onClick={onClick}
      className={cx('flex flex-col overflow-hidden rounded-[8px] text-left', active ? 'border-[1.5px] border-carbon' : 'border border-border hover:border-border-strong')}
    >
      <div className="flex items-center gap-3.5 px-[18px] py-4">
        <div className={cx('flex size-8 shrink-0 items-center justify-center rounded-[6px]', active ? 'bg-carbon-tint' : 'bg-raised')}>
          {s.kind === 'rule' ? (
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
              <path d="M3 4h10M3 8h10M3 12h6" stroke="#1C1B18" strokeWidth="1.4" strokeLinecap="round" />
            </svg>
          ) : (
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
              <path d="M4 2.5h6l2.5 2.5v8.5H4zM6 8h4.5M6 10.5h3" stroke="#1C1B18" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          )}
        </div>
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          {s.kind === 'rule' && s.rule ? (
            <>
              <p className="truncate text-[15px] leading-[18px] font-medium text-ink">{t('bank.reason.ruleTitle', { name: s.rule.name })}</p>
              <p className="truncate text-[13px] text-ink-dim">{t('bank.reason.ruleBody', { contains: s.rule.contains, account: accountLabel(s.rule.target_account_id) })}</p>
            </>
          ) : c ? (
            <>
              <p className="truncate text-[15px] leading-[18px] font-medium text-ink">{[c.source_number || c.number, c.contact_name].filter(Boolean).join(' · ')}</p>
              <p className="truncate text-[13px] text-ink-dim">
                <SourceLabel source={c.source_type} /> · {formatDate(c.date, locale)}
                {c.memo ? ` · ${c.memo}` : ''}
              </p>
            </>
          ) : null}
        </div>
        {c && <Amount value={absAmount(c.amount)} className="text-[14px] font-medium text-ink" />}
      </div>
      {s.kind === 'match' && (
        <div className="flex flex-wrap gap-x-[18px] gap-y-1 border-t border-border bg-canvas px-[18px] py-2.5">
          {reasonChecks(s, t).map((r) => (
            <p key={r} className="text-[12px] text-ink-dim">
              ✓ {r}
            </p>
          ))}
        </div>
      )}
    </button>
  )
}

/** What the chosen suggestion does to the books. */
function JournalPreview({ businessId, line, s }: { businessId: string; line: LineView; s: Suggestion }) {
  const t = useT()
  const accountLabel = useAccountLabel(businessId)
  const amt = formatIDR(absAmount(line.amount), { symbol: false })
  const inflow = isMoneyIn(line.amount)
  if (s.kind === 'match' && s.candidate) {
    return (
      <div className="flex flex-col gap-1.5 rounded-[6px] bg-canvas px-3.5 py-3">
        <p className="text-[12px] text-ink-faint">{t('bank.inbox.linksTo')}</p>
        <p className="font-mono text-[12px] text-ink-dim">
          {s.candidate.number} · {s.candidate.description || s.candidate.memo}
        </p>
      </div>
    )
  }
  if (!s.rule) return null
  const bank = accountLabel(line.account_id)
  const other = accountLabel(s.rule.target_account_id)
  const rows: Array<[string, string]> = inflow
    ? [
        [bank, `D ${amt}`],
        [other, `K ${amt}`],
      ]
    : [
        [other, `D ${amt}`],
        [bank, `K ${amt}`],
      ]
  return (
    <div className="flex flex-col gap-1.5 rounded-[6px] bg-canvas px-3.5 py-3">
      <p className="text-[12px] text-ink-faint">{t('bank.inbox.journal')}</p>
      {rows.map(([a, v]) => (
        <div key={a + v} className="flex justify-between gap-4">
          <p className="truncate font-mono text-[12px] text-ink-dim">{a}</p>
          <p className="font-mono text-[12px] text-ink-dim">{v}</p>
        </div>
      ))}
    </div>
  )
}

/** Pick one or more unmatched book lines whose total equals the statement line. */
function BookPicker({ businessId, line, open, onClose, onPick, loading }: { businessId: string; line: LineView; open: boolean; onClose: () => void; onPick: (ids: string[]) => void; loading: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const q = useBookLines(businessId, line.account_id, open)
  const [query, setQuery] = useState('')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const inflow = isMoneyIn(line.amount)
  const rows = (q.data ?? []).filter((c) => isMoneyIn(c.amount) === inflow)
  const shown = query
    ? rows.filter((c) => [c.number, c.source_number, c.contact_name, c.memo, c.description].join(' ').toLowerCase().includes(query.toLowerCase()))
    : rows
  const sum = rows.filter((c) => picked.has(c.journal_line_id)).reduce((s, c) => s + (toCents(c.amount) ?? 0n), 0n)
  const target = toCents(line.amount) ?? 0n
  const equal = picked.size > 0 && sum === target
  const toggle = (c: Candidate) =>
    setPicked((p) => {
      const n = new Set(p)
      if (n.has(c.journal_line_id)) n.delete(c.journal_line_id)
      else n.add(c.journal_line_id)
      return n
    })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={t('bank.inbox.searchBook')}
      description={t('bank.picker.help', { amount: formatIDR(absAmount(line.amount)) })}
      footer={
        <>
          <span className={cx('mr-auto self-center font-mono text-[13px]', equal ? 'text-positive' : 'text-ink-dim')}>
            {t('bank.picker.selected', { amount: formatIDR(fromCents(sum < 0n ? -sum : sum)) })}
          </span>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('bank.inbox.match')} disabled={!equal} loading={loading} onClick={() => onPick([...picked])} />
        </>
      }
    >
      <input
        className="h-9 rounded-[8px] border border-border bg-surface px-3 text-[13px] outline-none focus:border-ink"
        placeholder={t('bank.picker.search')}
        value={query}
        onChange={(e) => setQuery(e.target.value)}
      />
      <div className="max-h-[50vh] overflow-y-auto rounded-[8px] border border-border">
        {q.isPending ? (
          <PageSpinner />
        ) : shown.length === 0 ? (
          <EmptyState title={t('bank.picker.empty')} description={t('bank.picker.emptyBody')} />
        ) : (
          shown.map((c) => (
            <label key={c.journal_line_id} className="flex cursor-pointer items-center gap-3 border-b border-border px-4 py-2.5 last:border-b-0 hover:bg-canvas">
              <Checkbox checked={picked.has(c.journal_line_id)} onChange={() => toggle(c)} />
              <span className="w-16 shrink-0 text-[12px] text-ink-faint">{formatDate(c.date, locale, 'short')}</span>
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-[13px] text-ink">{[c.source_number || c.number, c.contact_name].filter(Boolean).join(' · ')}</span>
                <span className="truncate text-[12px] text-ink-faint">
                  <SourceLabel source={c.source_type} />
                  {c.memo ? ` · ${c.memo}` : ''}
                </span>
              </span>
              <Amount value={absAmount(c.amount)} className="text-[13px]" />
            </label>
          ))
        )}
      </div>
    </Dialog>
  )
}

/** Unmatched book lines of an account: in the books but not (yet) on a statement. */
export function BookLines({ businessId, accountId }: { businessId: string; accountId: string }) {
  const t = useT()
  const { locale } = useLocale()
  const q = useBookLines(businessId, accountId)
  const rows = q.data ?? []
  const total = rows.reduce((s, c) => s + (toCents(c.amount) ?? 0n), 0n)
  return (
    <div className="flex flex-col gap-3">
      <p className="text-[13px] text-ink-dim">{t('bank.book.help')}</p>
      <div className="overflow-hidden rounded-[10px] border border-border">
        {q.isPending ? (
          <PageSpinner />
        ) : q.error ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : rows.length === 0 ? (
          <EmptyState title={t('bank.book.empty')} description={t('bank.book.emptyBody')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[760px] font-sans">
              <thead>
                <tr className="border-b border-border bg-canvas text-left text-[12px] text-ink-faint">
                  <th className="h-9 px-3 pl-5 font-normal">{t('bank.date')}</th>
                  <th className="px-3 font-normal">{t('bank.col.number')}</th>
                  <th className="px-3 font-normal">{t('bank.col.source')}</th>
                  <th className="px-3 font-normal">{t('bank.description')}</th>
                  <th className="px-3 text-right font-normal">{t('bank.col.in')}</th>
                  <th className="px-3 pr-5 text-right font-normal">{t('bank.col.out')}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((c) => (
                  <tr key={c.journal_line_id} className="border-b border-border text-[13px] last:border-b-0">
                    <td className="h-10 px-3 pl-5 text-ink-dim">{formatDate(c.date, locale)}</td>
                    <td className="px-3 font-mono text-ink">{c.source_number || c.number}</td>
                    <td className="px-3 text-ink-dim">
                      <SourceLabel source={c.source_type} />
                    </td>
                    <td className="max-w-[320px] truncate px-3 text-ink">{[c.contact_name, c.memo || c.description].filter(Boolean).join(' · ')}</td>
                    <td className="px-3 text-right">{isMoneyIn(c.amount) ? <Amount value={c.amount} symbol={false} className="text-positive" /> : ''}</td>
                    <td className="px-3 pr-5 text-right">{isMoneyIn(c.amount) ? '' : <Amount value={absAmount(c.amount)} symbol={false} />}</td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr className="border-t border-border bg-canvas text-[13px]">
                  <td colSpan={4} className="h-10 px-3 pl-5 font-medium text-ink">
                    {t('bank.book.net', { n: rows.length })}
                  </td>
                  <td colSpan={2} className="px-3 pr-5 text-right">
                    <Amount value={fromCents(total)} signed className="font-medium" />
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
        )}
      </div>
    </div>
  )
}
