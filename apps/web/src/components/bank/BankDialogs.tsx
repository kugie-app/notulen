import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, Combobox, DateInput, Dialog, formatIDR, MoneyInput, SegmentedControl, TextField } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { absAmount, bankKeys, isMoneyIn, type LineView, type ReconcileView, type Transfer, type TransferInput } from '../../lib/bank'
import { useContactOptions } from '../../lib/contacts'
import { today } from '../../lib/dates'
import { errorMessage } from '../../lib/errors'
import { useAccountOptions } from '../../lib/ledger'
import { useSave } from '../../lib/mutation'
import { Notice } from '../AuthLayout'
import { useCashBankOptions, useCounterAccountOptions } from './BankCommon'

const ledgerKey = (businessId: string) => ['biz', businessId, 'ledger']

/** New transfer between two cash/bank accounts, with an optional fee. */
export function TransferDialog({ businessId, open, onClose, fromAccountId }: { businessId: string; open: boolean; onClose: () => void; fromAccountId?: string }) {
  const t = useT()
  const banks = useCashBankOptions(businessId)
  const { options: accounts } = useAccountOptions(businessId)
  const blank = (): TransferInput => ({ date: today(), from_account_id: fromAccountId ?? '', to_account_id: '', amount: '', fee: '', fee_account_id: null, memo: '' })
  const [v, setV] = useState<TransferInput>(blank)
  const set = <K extends keyof TransferInput>(k: K, x: TransferInput[K]) => setV((o) => ({ ...o, [k]: x }))
  const save = useSave({
    mutationFn: (body: TransferInput, ctx) => api.post<Transfer>(biz(businessId, '/bank-transfers'), { ...body, fee: body.fee || '0' }, ctx),
    invalidate: () => [ledgerKey(businessId)],
    success: 'bank.transfer.saved',
    quietCodes: ['period_locked', 'same_account'],
    onSuccess: () => {
      setV(blank())
      onClose()
    },
  })
  const err = save.error && !save.fieldErrors.amount ? errorMessage(save.error, t) : null
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('bank.transfer.new')}
      description={t('bank.transfer.help')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('bank.transfer.save')} loading={save.isPending} disabled={!v.from_account_id || !v.to_account_id || !v.amount} onClick={() => save.mutate(v)} />
        </>
      }
    >
      <DateInput label={t('bank.date')} value={v.date} onChange={(x) => set('date', x)} error={save.fieldErrors.date} />
      <div className="grid grid-cols-2 gap-3">
        <Combobox label={t('bank.transfer.from')} value={v.from_account_id || null} onChange={(x) => set('from_account_id', x ?? '')} options={banks.options} error={save.fieldErrors.from_account_id} />
        <Combobox label={t('bank.transfer.to')} value={v.to_account_id || null} onChange={(x) => set('to_account_id', x ?? '')} options={banks.options.filter((o) => o.value !== v.from_account_id)} error={save.fieldErrors.to_account_id} />
      </div>
      <MoneyInput label={t('bank.amount')} value={v.amount} onChange={(x) => set('amount', x)} error={save.fieldErrors.amount} />
      <div className="grid grid-cols-2 gap-3">
        <MoneyInput label={t('bank.transfer.fee')} value={v.fee} onChange={(x) => set('fee', x)} error={save.fieldErrors.fee} />
        <Combobox
          label={t('bank.transfer.feeAccount')}
          value={v.fee_account_id}
          onChange={(x) => set('fee_account_id', x)}
          options={accounts}
          placeholder={t('bank.transfer.feeAccount.default')}
          error={save.fieldErrors.fee_account_id}
        />
      </div>
      <TextField label={t('bank.memo')} value={v.memo} onChange={(e) => set('memo', e.target.value)} />
      {err && <Notice tone="error">{err}</Notice>}
    </Dialog>
  )
}

interface CreateForm {
  kind: 'transaction' | 'transfer'
  account_id: string | null
  contact_id: string | null
  description: string
}

/** Records the money of a statement line that is not in the books yet: receive/spend money, or a transfer. */
export function CreateFromLineDialog({ businessId, line, open, onClose, onDone }: { businessId: string; line: LineView; open: boolean; onClose: () => void; onDone: () => void }) {
  const t = useT()
  const counter = useCounterAccountOptions(businessId)
  const banks = useCashBankOptions(businessId)
  const contacts = useContactOptions(businessId, 'all', open)
  const [f, setF] = useState<CreateForm>({ kind: 'transaction', account_id: null, contact_id: null, description: line.description })
  const save = useSave({
    mutationFn: (body: CreateForm, ctx) => api.post<LineView>(biz(businessId, `/bank-statement-lines/${line.id}/create`), body, ctx),
    invalidate: () => [ledgerKey(businessId)],
    success: 'bank.line.created',
    quietCodes: ['period_locked', 'line_not_unmatched'],
    onSuccess: () => {
      onClose()
      onDone()
    },
  })
  const inflow = isMoneyIn(line.amount)
  const err = save.error && Object.keys(save.fieldErrors).length === 0 ? errorMessage(save.error, t) : null
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('bank.line.create')}
      description={t(inflow ? 'bank.line.create.helpIn' : 'bank.line.create.helpOut', { amount: formatIDR(absAmount(line.amount)) })}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('bank.line.create.save')} loading={save.isPending} disabled={!f.account_id} onClick={() => save.mutate(f)} />
        </>
      }
    >
      <SegmentedControl
        value={f.kind}
        onChange={(k) => setF((o) => ({ ...o, kind: k, account_id: null }))}
        options={[
          { value: 'transaction', label: t(inflow ? 'bank.tx.receive' : 'bank.tx.spend') },
          { value: 'transfer', label: t('bank.transfer') },
        ]}
      />
      {f.kind === 'transaction' ? (
        <>
          <Combobox
            label={t(inflow ? 'bank.line.create.accountIn' : 'bank.line.create.accountOut')}
            value={f.account_id}
            onChange={(x) => setF((o) => ({ ...o, account_id: x }))}
            options={counter.options}
            error={save.fieldErrors.account_id}
          />
          <Combobox label={t('bank.contact')} value={f.contact_id} onChange={(x) => setF((o) => ({ ...o, contact_id: x }))} options={contacts.options} placeholder={t('bank.optional')} />
        </>
      ) : (
        <Combobox
          label={t(inflow ? 'bank.transfer.from' : 'bank.transfer.to')}
          value={f.account_id}
          onChange={(x) => setF((o) => ({ ...o, account_id: x }))}
          options={banks.options.filter((o) => o.value !== line.account_id)}
          error={save.fieldErrors.account_id}
        />
      )}
      <TextField label={t('bank.description')} value={f.description} onChange={(e) => setF((o) => ({ ...o, description: e.target.value }))} />
      {err && <Notice tone="error">{err}</Notice>}
    </Dialog>
  )
}

/** Starts a reconciliation session for an account: statement end date and balance. */
export function StartReconciliationDialog({
  businessId,
  accountId,
  open,
  onClose,
  defaultBalance,
}: {
  businessId: string
  accountId: string
  open: boolean
  onClose: () => void
  defaultBalance?: string | null
}) {
  const t = useT()
  const navigate = useNavigate()
  const [date, setDate] = useState(today())
  const [balance, setBalance] = useState(defaultBalance ?? '')
  const save = useSave({
    mutationFn: (_: void, ctx) => api.post<ReconcileView>(biz(businessId, '/bank-reconciliations'), { account_id: accountId, statement_end_date: date, statement_end_balance: balance || '0' }, ctx),
    invalidate: () => [bankKeys.all(businessId)],
    quietCodes: ['reconciliation_open'],
    onSuccess: (r) => {
      onClose()
      void navigate({ to: '/b/$businessId/bank/reconciliations/$reconciliationId', params: { businessId, reconciliationId: r.id } })
    },
  })
  const err = save.error && Object.keys(save.fieldErrors).length === 0 ? errorMessage(save.error, t) : null
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t('bank.rec.start')}
      description={t('bank.rec.start.help')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('bank.rec.start')} loading={save.isPending} onClick={() => save.mutate()} />
        </>
      }
    >
      <DateInput label={t('bank.rec.endDate')} value={date} onChange={setDate} error={save.fieldErrors.statement_end_date} />
      <MoneyInput label={t('bank.rec.endBalance')} value={balance} onChange={setBalance} allowNegative error={save.fieldErrors.statement_end_balance} />
      {err && <Notice tone="error">{err}</Notice>}
    </Dialog>
  )
}

/** A confirm dialog for void/delete/undo actions. */
export function ConfirmDialog({
  open,
  onClose,
  title,
  body,
  confirm,
  danger = true,
  loading,
  onConfirm,
  error,
}: {
  open: boolean
  onClose: () => void
  title: string
  body?: string
  confirm: string
  danger?: boolean
  loading?: boolean
  onConfirm: () => void
  error?: string | null
}) {
  const t = useT()
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={title}
      description={body}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button variant={danger ? 'danger' : 'primary'} label={confirm} loading={loading} onClick={onConfirm} />
        </>
      }
    >
      {error ? <Notice tone="error">{error}</Notice> : null}
    </Dialog>
  )
}
