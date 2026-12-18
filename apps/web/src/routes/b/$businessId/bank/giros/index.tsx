import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Combobox, DateInput, Dialog, EmptyState, MoneyInput, PageContent, PageSpinner, SegmentedControl, Table, TBody, TD, TextField, TH, THead, TopBar, TR } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { BankCrumb, BankTabs, GiroBadge, useCashBankOptions, useCounterAccountOptions } from '../../../../../components/bank/BankCommon'
import { ConfirmDialog } from '../../../../../components/bank/BankDialogs'
import { api, biz } from '../../../../../lib/api'
import { useGiros, type Giro, type GiroInput, type GiroStatus } from '../../../../../lib/bank'
import { useContactOptions } from '../../../../../lib/contacts'
import { today } from '../../../../../lib/dates'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'

type StatusFilter = 'all' | GiroStatus
const statuses: GiroStatus[] = ['held', 'cleared', 'bounced', 'void']

export const Route = createFileRoute('/b/$businessId/bank/giros/')({
  validateSearch: (s: Record<string, unknown>): { status?: GiroStatus } => ({
    status: statuses.includes(s.status as GiroStatus) ? (s.status as GiroStatus) : undefined,
  }),
  component: Giros,
})

type Act = { giro: Giro; kind: 'clear' | 'unclear' | 'bounce' | 'void' }

function Giros() {
  const { businessId } = Route.useParams()
  const { status } = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const q = useGiros(businessId, status)
  const contacts = useContactOptions(businessId)
  const [creating, setCreating] = useState(false)
  const [act, setAct] = useState<Act | null>(null)
  const rows = q.data ?? []
  const todayStr = today()
  const canEdit = can(grants, 'bank', 'edit')

  return (
    <>
      <TopBar
        title={<BankCrumb businessId={businessId} items={[t('bank.tab.giros')]} />}
        actions={can(grants, 'bank', 'create') ? <Button size="sm" label={t('bank.giro.new')} onClick={() => setCreating(true)} /> : undefined}
      />
      <PageContent>
        <BankTabs businessId={businessId} />
        <div className="flex flex-wrap items-center justify-between gap-3">
          <SegmentedControl<StatusFilter>
            size="sm"
            value={status ?? 'all'}
            onChange={(s) => void navigate({ search: { status: s === 'all' ? undefined : s } })}
            options={[{ value: 'all', label: t('bank.filter.all') }, ...statuses.map((s) => ({ value: s, label: t(`bank.giro.status.${s}`) }))]}
          />
          <p className="text-[12px] text-ink-faint">{t('bank.giro.help')}</p>
        </div>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {q.isPending ? (
            <PageSpinner />
          ) : q.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('bank.giro.empty')} description={t('bank.giro.emptyBody')} />
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[940px]">
                <THead>
                  <tr>
                    <TH>{t('bank.giro.number')}</TH>
                    <TH>{t('bank.contact')}</TH>
                    <TH>{t('bank.giro.received')}</TH>
                    <TH>{t('bank.giro.due')}</TH>
                    <TH align="right">{t('bank.amount')}</TH>
                    <TH>{t('bank.status')}</TH>
                    <TH />
                  </tr>
                </THead>
                <TBody>
                  {rows.map((g) => {
                    const overdue = g.status === 'held' && g.due_date <= todayStr
                    return (
                      <TR key={g.id}>
                        <TD>
                          <div className="flex flex-col py-1.5">
                            <span className="font-mono text-[13px] text-ink">{g.giro_number}</span>
                            <span className="text-[12px] text-ink-faint">{g.bank_name}</span>
                          </div>
                        </TD>
                        <TD className="max-w-[200px] truncate">{g.contact_id ? (contacts.byId.get(g.contact_id)?.name ?? '…') : '–'}</TD>
                        <TD muted>{formatDate(g.received_date, locale)}</TD>
                        <TD className={overdue ? 'font-medium text-warning' : 'text-ink-dim'}>{formatDate(g.due_date, locale)}</TD>
                        <TD align="right" mono>
                          <Amount value={g.amount} />
                        </TD>
                        <TD>
                          <div className="flex flex-col gap-0.5">
                            <GiroBadge status={g.status} />
                            {g.cleared_date && <span className="text-[12px] text-ink-faint">{formatDate(g.cleared_date, locale)}</span>}
                          </div>
                        </TD>
                        <TD align="right">
                          {canEdit && (
                            <div className="flex justify-end gap-1">
                              {g.status === 'held' && (
                                <>
                                  <Button size="sm" variant="secondary" label={t('bank.giro.clear')} onClick={() => setAct({ giro: g, kind: 'clear' })} />
                                  <Button size="sm" variant="ghost" label={t('bank.giro.bounce')} onClick={() => setAct({ giro: g, kind: 'bounce' })} />
                                  <Button size="sm" variant="ghost" label={t('bank.void.action')} onClick={() => setAct({ giro: g, kind: 'void' })} />
                                </>
                              )}
                              {g.status === 'cleared' && <Button size="sm" variant="ghost" label={t('bank.giro.unclear')} onClick={() => setAct({ giro: g, kind: 'unclear' })} />}
                            </div>
                          )}
                        </TD>
                      </TR>
                    )
                  })}
                </TBody>
              </Table>
            </div>
          )}
        </div>
      </PageContent>
      {creating && <NewGiroDialog businessId={businessId} onClose={() => setCreating(false)} />}
      {act?.kind === 'clear' && <ClearDialog businessId={businessId} giro={act.giro} onClose={() => setAct(null)} />}
      {act && act.kind !== 'clear' && <GiroActionDialog businessId={businessId} giro={act.giro} kind={act.kind} onClose={() => setAct(null)} />}
    </>
  )
}

const ledgerKey = (businessId: string) => ['biz', businessId, 'ledger']

function NewGiroDialog({ businessId, onClose }: { businessId: string; onClose: () => void }) {
  const t = useT()
  const contacts = useContactOptions(businessId, 'customer')
  const counter = useCounterAccountOptions(businessId)
  const [v, setV] = useState<GiroInput>({ giro_number: '', bank_name: '', contact_id: null, amount: '', received_date: today(), due_date: today(), counter_account_id: null, memo: '' })
  const set = <K extends keyof GiroInput>(k: K, x: GiroInput[K]) => setV((o) => ({ ...o, [k]: x }))
  const save = useSave({
    mutationFn: (body: GiroInput, ctx) => api.post<Giro>(biz(businessId, '/giros'), body, ctx),
    invalidate: () => [ledgerKey(businessId), ['biz', businessId, 'actions']],
    success: 'bank.giro.saved',
    quietCodes: ['period_locked'],
    onSuccess: onClose,
  })
  const err = save.error && Object.keys(save.fieldErrors).length === 0 ? errorMessage(save.error, t) : null
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('bank.giro.new')}
      description={t('bank.giro.newHelp')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} disabled={!v.giro_number || !v.amount} onClick={() => save.mutate(v)} />
        </>
      }
    >
      <div className="grid grid-cols-2 gap-3">
        <TextField label={t('bank.giro.number')} value={v.giro_number} onChange={(e) => set('giro_number', e.target.value)} error={save.fieldErrors.giro_number} />
        <TextField label={t('bank.giro.bank')} value={v.bank_name} onChange={(e) => set('bank_name', e.target.value)} error={save.fieldErrors.bank_name} />
      </div>
      <Combobox label={t('bank.giro.from')} value={v.contact_id} onChange={(x) => set('contact_id', x)} options={contacts.options} error={save.fieldErrors.contact_id} />
      <MoneyInput label={t('bank.amount')} value={v.amount} onChange={(x) => set('amount', x)} error={save.fieldErrors.amount} />
      <div className="grid grid-cols-2 gap-3">
        <DateInput label={t('bank.giro.received')} value={v.received_date} onChange={(x) => set('received_date', x)} error={save.fieldErrors.received_date} />
        <DateInput label={t('bank.giro.due')} value={v.due_date} onChange={(x) => set('due_date', x)} min={v.received_date} error={save.fieldErrors.due_date} />
      </div>
      <Combobox
        label={t('bank.giro.counter')}
        value={v.counter_account_id}
        onChange={(x) => set('counter_account_id', x)}
        options={counter.options}
        placeholder={t('bank.giro.counterDefault')}
        error={save.fieldErrors.counter_account_id}
      />
      <TextField label={t('bank.memo')} value={v.memo} onChange={(e) => set('memo', e.target.value)} />
      {err && <Notice tone="error">{err}</Notice>}
    </Dialog>
  )
}

function ClearDialog({ businessId, giro, onClose }: { businessId: string; giro: Giro; onClose: () => void }) {
  const t = useT()
  const banks = useCashBankOptions(businessId)
  const [date, setDate] = useState(giro.due_date > today() ? today() : giro.due_date)
  const [accountId, setAccountId] = useState<string | null>(giro.deposit_account_id)
  const save = useSave({
    mutationFn: (_: void, ctx) => api.post(biz(businessId, `/giros/${giro.id}/clear`), { date, account_id: accountId }, ctx),
    invalidate: () => [ledgerKey(businessId), ['biz', businessId, 'actions']],
    success: 'bank.giro.cleared',
    quietCodes: ['period_locked', 'giro_not_held', 'before_received_date'],
    onSuccess: onClose,
  })
  const err = save.error && Object.keys(save.fieldErrors).length === 0 ? errorMessage(save.error, t) : null
  return (
    <Dialog
      open
      onClose={onClose}
      size="sm"
      title={t('bank.giro.clearTitle', { number: giro.giro_number })}
      description={t('bank.giro.clearHelp')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('bank.giro.clear')} loading={save.isPending} disabled={!accountId} onClick={() => save.mutate()} />
        </>
      }
    >
      <DateInput label={t('bank.giro.clearDate')} value={date} onChange={setDate} min={giro.received_date} error={save.fieldErrors.date} />
      <Combobox label={t('bank.giro.depositTo')} value={accountId} onChange={setAccountId} options={banks.options} error={save.fieldErrors.account_id} />
      {err && <Notice tone="error">{err}</Notice>}
    </Dialog>
  )
}

function GiroActionDialog({ businessId, giro, kind, onClose }: { businessId: string; giro: Giro; kind: 'unclear' | 'bounce' | 'void'; onClose: () => void }) {
  const t = useT()
  const save = useSave({
    mutationFn: (_: void, ctx) => api.post(biz(businessId, `/giros/${giro.id}/${kind}`), undefined, ctx),
    invalidate: () => [ledgerKey(businessId), ['biz', businessId, 'actions']],
    success: `bank.giro.done.${kind}`,
    quietCodes: ['period_locked', 'giro_not_held', 'already_reconciled'],
    onSuccess: onClose,
  })
  return (
    <ConfirmDialog
      open
      onClose={onClose}
      title={t(`bank.giro.${kind}Title`, { number: giro.giro_number })}
      body={t(`bank.giro.${kind}Body`)}
      confirm={t(kind === 'void' ? 'bank.void.action' : `bank.giro.${kind}`)}
      danger={kind !== 'unclear'}
      loading={save.isPending}
      error={save.error ? errorMessage(save.error, t) : null}
      onConfirm={() => save.mutate()}
    />
  )
}
