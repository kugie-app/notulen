import { useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Breadcrumb, Combobox, DateInput, MoneyInput, PageContent, Textarea, TopBar } from '@notulen/ui'
import { useBankOptions } from '../../../../../components/SalesShared'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { useSave } from '../../../../../lib/mutation'
import { useUnsaved } from '../../../../../lib/unsaved'
import { salesKeys, type Deposit } from '../../../../../lib/sales'
import { ContactPicker } from '../../../../../components/create/ContactPicker'
import { SaveButton } from '../../../../../components/SaveButton'

export const Route = createFileRoute('/b/$businessId/sales/deposits/new')({
  validateSearch: (s: Record<string, unknown>): { contact_id?: string } => ({ contact_id: typeof s.contact_id === 'string' && s.contact_id ? s.contact_id : undefined }),
  component: NewDeposit,
})

function NewDeposit() {
  const { businessId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate()
  const banks = useBankOptions(businessId)
  const [contactId, setContactId] = useState<string | null>(Route.useSearch().contact_id ?? null)
  const [date, setDate] = useState(today())
  const [accountId, setAccountId] = useState<string | null>(null)
  const [amount, setAmount] = useState('')
  const [notes, setNotes] = useState('')
  const unsaved = useUnsaved([contactId, date, accountId, amount, notes])
  const save = useSave({
    mutationFn: (_: void, ctx) => api.post<Deposit>(biz(businessId, '/sales/deposits'), { contact_id: contactId, date, account_id: accountId, amount: amount || '0', notes }, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'sales.deposit.saved',
    onSuccess: (d) => {
      unsaved.markSaved()
      void navigate({ to: '/b/$businessId/sales/deposits/$depositId', params: { businessId, depositId: d.id } })
    },
  })
  const fe = save.fieldErrors
  return (
    <>
      {unsaved.dialog}
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="l" to="/b/$businessId/sales/deposits" params={{ businessId }} className="hover:text-ink">
                {t('sales.deposits')}
              </Link>,
              t('sales.deposit.new'),
            ]}
          />
        }
        actions={<SaveButton size="sm" label={t('common.save')} loading={save.isPending} onClick={() => save.mutate()} />}
      />
      <PageContent width="form">
        <p className="text-[13px] leading-5 text-ink-dim">{t('sales.deposit.newHelp')}</p>
        <ContactPicker businessId={businessId} kind="customer" label={t('sales.field.customer')} value={contactId} onChange={setContactId} error={fe.contact_id} />
        <div className="grid grid-cols-2 gap-4">
          <DateInput label={t('sales.field.date')} value={date} onChange={setDate} error={fe.date} />
          <MoneyInput label={t('sales.field.amount')} value={amount} onChange={setAmount} error={fe.amount} />
        </div>
        <Combobox label={t('sales.field.bankAccount')} value={accountId} options={banks.options} onChange={setAccountId} placeholder={t('sales.field.bankDefault')} error={fe.account_id} />
        <Textarea label={t('sales.field.notes')} value={notes} rows={2} onChange={(e) => setNotes(e.target.value)} />
      </PageContent>
    </>
  )
}
