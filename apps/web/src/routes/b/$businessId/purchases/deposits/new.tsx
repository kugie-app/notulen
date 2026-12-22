import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, DateInput, MoneyInput, PageContent, Select, Textarea, TextField, TopBar, toCents } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { CrumbLink, PurchasesCrumb, SupplierPicker, usePayFromOptions } from '../../../../../components/purchases/common'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { useSave } from '../../../../../lib/mutation'
import { purKeys, type Deposit } from '../../../../../lib/purchases'
import { errorMessage } from '../../../../../lib/errors'
import { SaveButton } from '../../../../../components/SaveButton'

export const Route = createFileRoute('/b/$businessId/purchases/deposits/new')({
  validateSearch: (s: Record<string, unknown>): { supplier_id?: string } => ({ supplier_id: typeof s.supplier_id === 'string' && s.supplier_id ? s.supplier_id : undefined }),
  component: NewDeposit,
})

function NewDeposit() {
  const { businessId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate()
  const payFrom = usePayFromOptions(businessId)
  const [supplier, setSupplier] = useState<string | null>(Route.useSearch().supplier_id ?? null)
  const [date, setDate] = useState(today())
  const [accountId, setAccountId] = useState('')
  const [amount, setAmount] = useState('')
  const [reference, setReference] = useState('')
  const [memo, setMemo] = useState('')
  const account = accountId || payFrom.options[0]?.value || ''
  const save = useSave<void, Deposit>({
    mutationFn: (_: void, ctx) => api.post<Deposit>(biz(businessId, '/purchase-deposits'), { date, supplier_id: supplier, account_id: account, amount: amount || '0', reference, memo }, ctx),
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'purchases.deposit.created',
    onSuccess: (d) => void navigate({ to: '/b/$businessId/purchases/deposits/$depositId', params: { businessId, depositId: d.id } }),
  })
  const fe = save.fieldErrors
  return (
    <>
      <TopBar
        title={<PurchasesCrumb items={[<CrumbLink key="d" to="/b/$businessId/purchases/deposits" businessId={businessId} label={t('nav.purchases.deposits')} />, t('purchases.deposits.new')]} />}
        actions={
          <>
            <Button variant="ghost" size="sm" label={t('common.cancel')} onClick={() => window.history.back()} />
            <SaveButton size="sm" label={t('purchases.deposit.save')} loading={save.isPending} disabled={!supplier || !account || !toCents(amount)} onClick={() => save.mutate()} />
          </>
        }
      />
      <PageContent width="form">
        <p className="text-[13px] text-ink-dim">{t('purchases.deposit.intro')}</p>
        <SupplierPicker businessId={businessId} value={supplier} onChange={setSupplier} error={fe.supplier_id} />
        <div className="flex gap-4">
          <DateInput className="w-[180px]" label={t('purchases.f.date')} value={date} onChange={setDate} error={fe.date} />
          <Select className="flex-1" label={t('purchases.pay.from')} value={account} onChange={setAccountId} options={payFrom.options} error={fe.account_id} />
        </div>
        <div className="flex gap-4">
          <MoneyInput className="flex-1" label={t('purchases.pay.amount')} value={amount} onChange={setAmount} error={fe.amount} />
          <TextField fieldClassName="flex-1" label={t('purchases.f.reference')} value={reference} onChange={(e) => setReference(e.target.value)} />
        </div>
        <Textarea label={t('purchases.f.memo')} value={memo} onChange={(e) => setMemo(e.target.value)} rows={2} />
        {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
      </PageContent>
    </>
  )
}
