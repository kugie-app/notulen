import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Amount, Button, Combobox, DateInput, MoneyInput, PageContent, SegmentedControl, sumAmounts, TextField, TopBar } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { BankCrumb, useCashBankOptions, useCounterAccountOptions } from '../../../../../components/bank/BankCommon'
import { api, biz } from '../../../../../lib/api'
import { type TxInput, type TxKind, type TxView } from '../../../../../lib/bank'
import { today } from '../../../../../lib/dates'
import { errorMessage } from '../../../../../lib/errors'
import { useSave } from '../../../../../lib/mutation'
import { useUnsaved } from '../../../../../lib/unsaved'
import { ContactPicker } from '../../../../../components/create/ContactPicker'
import { LINE, useNextLine } from '../../../../../lib/keys'
import { SaveButton } from '../../../../../components/SaveButton'

export const Route = createFileRoute('/b/$businessId/bank/transactions/new')({
  validateSearch: (s: Record<string, unknown>): { kind?: TxKind; account?: string } => ({
    kind: s.kind === 'receive' || s.kind === 'spend' ? s.kind : undefined,
    account: typeof s.account === 'string' ? s.account : undefined,
  }),
  component: NewTransaction,
})

interface Line {
  key: number
  account_id: string | null
  description: string
  amount: string
}

let seq = 0
const blankLine = (): Line => ({ key: ++seq, account_id: null, description: '', amount: '' })

function NewTransaction() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const t = useT()
  const navigate = useNavigate()
  const banks = useCashBankOptions(businessId)
  const counter = useCounterAccountOptions(businessId)
  const [kind, setKind] = useState<TxKind>(search.kind ?? 'spend')
  const [date, setDate] = useState(today())
  const [accountId, setAccountId] = useState<string | null>(search.account ?? null)
  const [contactId, setContactId] = useState<string | null>(null)
  const [memo, setMemo] = useState('')
  const [lines, setLines] = useState<Line[]>([blankLine()])
  const unsaved = useUnsaved([kind, date, accountId, contactId, memo, lines])
  const setLine = (key: number, patch: Partial<Line>) => setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)))
  const total = sumAmounts(lines.map((l) => l.amount || '0'))
  const filled = lines.filter((l) => l.account_id && l.amount)

  const save = useSave({
    mutationFn: ({ body }: { body: TxInput; another: boolean }, ctx) => api.post<TxView>(biz(businessId, '/bank-transactions'), body, ctx),
    invalidate: () => [['biz', businessId, 'ledger']],
    success: kind === 'receive' ? 'bank.tx.savedReceive' : 'bank.tx.savedSpend',
    quietCodes: ['period_locked'],
    onSuccess: (tx, v) => {
      unsaved.markSaved()
      if (!v.another) return void navigate({ to: '/b/$businessId/bank/transactions/$transactionId', params: { businessId, transactionId: tx.id } })
      // Same account and date: usually the next row of the same statement.
      setContactId(null)
      setMemo('')
      setLines([blankLine()])
    },
  })
  const submit = (another: boolean) =>
    save.mutate({
      another,
      body: {
        kind,
        date,
        account_id: accountId ?? '',
        contact_id: contactId,
        memo,
        lines: filled.map((l) => ({ account_id: l.account_id ?? '', description: l.description, amount: l.amount })),
      },
    })
  const lineErr = Object.entries(save.fieldErrors).find(([k]) => k.startsWith('lines'))?.[1]
  const err = save.error && Object.keys(save.fieldErrors).length === 0 ? errorMessage(save.error, t) : null

  const add = () => setLines((ls) => [...ls, blankLine()])
  const onKeyDown = useNextLine(lines.length, add)
  return (
    <>
      {unsaved.dialog}
      <TopBar
        title={<BankCrumb businessId={businessId} items={[t(kind === 'receive' ? 'bank.tx.newReceive' : 'bank.tx.newSpend')]} />}
        actions={
          <>
            <Button size="sm" variant="ghost" label={t('common.cancel')} onClick={() => window.history.back()} />
            <Button size="sm" variant="secondary" label={t('form.saveAnother')} disabled={save.isPending || !accountId || filled.length === 0} onClick={() => submit(true)} />
            <SaveButton size="sm" label={t('common.save')} loading={save.isPending} disabled={!accountId || filled.length === 0} onClick={() => submit(false)} />
          </>
        }
      />
      <PageContent>
        <div className="flex max-w-[960px] flex-col gap-6">
          <SegmentedControl<TxKind>
            value={kind}
            onChange={setKind}
            options={[
              { value: 'receive', label: t('bank.tx.kind.receive') },
              { value: 'spend', label: t('bank.tx.kind.spend') },
            ]}
          />
          <p className="text-[13px] text-ink-dim">{t(kind === 'receive' ? 'bank.tx.helpReceive' : 'bank.tx.helpSpend')}</p>
          <div className="grid grid-cols-2 gap-4 lg:grid-cols-3">
            <Combobox
              label={t(kind === 'receive' ? 'bank.tx.depositTo' : 'bank.tx.payFrom')}
              value={accountId}
              onChange={setAccountId}
              options={banks.options}
              error={save.fieldErrors.account_id}
            />
            <DateInput label={t('bank.date')} value={date} onChange={setDate} error={save.fieldErrors.date} />
            <ContactPicker businessId={businessId} kind="all" label={t('bank.contact')} value={contactId} onChange={setContactId} placeholder={t('bank.optional')} />
          </div>
          <TextField label={t('bank.memo')} value={memo} onChange={(e) => setMemo(e.target.value)} />
          <div onKeyDown={onKeyDown} className="overflow-hidden rounded-[10px] border border-border">
            <div className="hidden grid-cols-[minmax(0,2fr)_minmax(0,2fr)_180px_40px] gap-3 border-b border-border bg-canvas px-4 py-2 text-[12px] text-ink-faint md:grid">
              <span>{t(kind === 'receive' ? 'bank.tx.lineAccountIn' : 'bank.tx.lineAccountOut')}</span>
              <span>{t('bank.description')}</span>
              <span className="text-right">{t('bank.amount')}</span>
              <span />
            </div>
            {lines.map((l) => (
              <div key={l.key} {...LINE} className="grid grid-cols-[minmax(0,2fr)_minmax(0,2fr)_180px_40px] items-center gap-3 border-b border-border px-4 py-2">
                <Combobox compact value={l.account_id} onChange={(v) => setLine(l.key, { account_id: v })} options={counter.options} placeholder={t('bank.tx.pickAccount')} />
                <input
                  className="h-9 rounded-[8px] border border-border bg-surface px-3 text-[13px] outline-none focus:border-ink"
                  value={l.description}
                  placeholder={t('bank.description')}
                  onChange={(e) => setLine(l.key, { description: e.target.value })}
                />
                <MoneyInput value={l.amount} onChange={(v) => setLine(l.key, { amount: v })} aria-label={t('bank.amount')} />
                <button
                  type="button"
                  aria-label={t('common.delete')}
                  className="flex size-8 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink disabled:opacity-40"
                  disabled={lines.length === 1}
                  onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}
                >
                  ×
                </button>
              </div>
            ))}
            <div className="flex items-center justify-between px-4 py-3">
              <Button size="sm" variant="ghost" label={t('bank.tx.addLine')} onClick={add} />
              <div className="flex items-center gap-3">
                <span className="text-[13px] text-ink-dim">{t('bank.total')}</span>
                <Amount value={total} className="text-[16px] font-medium" />
              </div>
            </div>
          </div>
          {lineErr && <Notice tone="error">{lineErr}</Notice>}
          {err && <Notice tone="error">{err}</Notice>}
        </div>
      </PageContent>
    </>
  )
}
