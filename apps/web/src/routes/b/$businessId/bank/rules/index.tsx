import { createFileRoute } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Badge, Button, Combobox, Dialog, EmptyState, PageContent, PageSpinner, Select, Switch, Table, TBody, TD, TextField, TH, THead, TopBar, TR } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { BankCrumb, BankTabs, useAccountLabel, useCashBankOptions, useCounterAccountOptions } from '../../../../../components/bank/BankCommon'
import { ConfirmDialog } from '../../../../../components/bank/BankDialogs'
import { api, biz } from '../../../../../lib/api'
import { accountText, bankKeys, useBankRules, type BankRule, type RuleInput } from '../../../../../lib/bank'
import { useContactOptions } from '../../../../../lib/contacts'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/bank/rules/')({ component: Rules })

function Rules() {
  const { businessId } = Route.useParams()
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const q = useBankRules(businessId)
  const accountLabel = useAccountLabel(businessId)
  const [editing, setEditing] = useState<BankRule | 'new' | null>(null)
  const [deleting, setDeleting] = useState<BankRule | null>(null)
  const del = useSave({
    mutationFn: (id: string) => api.delete(biz(businessId, `/bank-rules/${id}`)),
    invalidate: () => [bankKeys.all(businessId)],
    success: 'bank.rule.deleted',
    onSuccess: () => setDeleting(null),
  })
  const toggle = useSave({
    mutationFn: (r: BankRule) => api.put(biz(businessId, `/bank-rules/${r.id}`), { ...toInput(r), active: !r.active }),
    invalidate: () => [bankKeys.all(businessId)],
  })
  const rows = [...(q.data ?? [])].sort((a, b) => a.priority - b.priority || a.name.localeCompare(b.name))
  const canEdit = can(grants, 'bank', 'edit')
  return (
    <>
      <TopBar
        title={<BankCrumb businessId={businessId} items={[t('bank.tab.rules')]} />}
        actions={can(grants, 'bank', 'create') ? <Button size="sm" label={t('bank.rule.new')} onClick={() => setEditing('new')} /> : undefined}
      />
      <PageContent>
        <BankTabs businessId={businessId} />
        <p className="text-[13px] text-ink-dim">{t('bank.rule.help')}</p>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {q.isPending ? (
            <PageSpinner />
          ) : q.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('bank.rule.empty')} description={t('bank.rule.emptyBody')} />
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[860px]">
                <THead>
                  <tr>
                    <TH>{t('bank.rule.name')}</TH>
                    <TH>{t('bank.rule.contains')}</TH>
                    <TH>{t('bank.rule.direction')}</TH>
                    <TH>{t('bank.rule.target')}</TH>
                    <TH>{t('bank.rule.bankAccount')}</TH>
                    <TH>{t('bank.rule.active')}</TH>
                    <TH />
                  </tr>
                </THead>
                <TBody>
                  {rows.map((r) => (
                    <TR key={r.id}>
                      <TD>
                        <div className="flex flex-col py-1.5">
                          <span className="text-[14px] text-ink">{r.name}</span>
                          {r.contact_name && <span className="text-[12px] text-ink-faint">{r.contact_name}</span>}
                        </div>
                      </TD>
                      <TD mono>“{r.contains}”</TD>
                      <TD>
                        <Badge tone={r.direction === 'in' ? 'positive' : r.direction === 'out' ? 'neutral' : 'faint'}>{t(`bank.rule.dir.${r.direction}`)}</Badge>
                      </TD>
                      <TD className="max-w-[220px] truncate">{accountText(r.target_account_code, r.target_account_name) || accountLabel(r.target_account_id)}</TD>
                      <TD muted className="max-w-[180px] truncate">
                        {r.bank_account_id ? accountText(r.bank_account_code, r.bank_account_name) || accountLabel(r.bank_account_id) : t('bank.rule.allAccounts')}
                      </TD>
                      <TD>
                        <Switch checked={r.active} disabled={!canEdit || toggle.isPending} onChange={() => toggle.mutate(r)} label={t('bank.rule.active')} />
                      </TD>
                      <TD align="right">
                        <div className="flex justify-end gap-1">
                          {canEdit && <Button size="sm" variant="ghost" label={t('common.edit')} onClick={() => setEditing(r)} />}
                          {can(grants, 'bank', 'delete') && <Button size="sm" variant="ghost" label={t('common.delete')} onClick={() => setDeleting(r)} />}
                        </div>
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
          )}
        </div>
      </PageContent>
      {editing && <RuleDialog businessId={businessId} rule={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
      <ConfirmDialog
        open={deleting !== null}
        onClose={() => setDeleting(null)}
        title={t('bank.rule.deleteTitle', { name: deleting?.name ?? '' })}
        body={t('bank.rule.deleteBody')}
        confirm={t('common.delete')}
        loading={del.isPending}
        error={del.error ? errorMessage(del.error, t) : null}
        onConfirm={() => deleting && del.mutate(deleting.id)}
      />
    </>
  )
}

function toInput(r: BankRule): RuleInput {
  return { name: r.name, bank_account_id: r.bank_account_id, contains: r.contains, direction: r.direction, target_account_id: r.target_account_id, contact_id: r.contact_id, priority: r.priority, active: r.active }
}

function RuleDialog({ businessId, rule, onClose }: { businessId: string; rule: BankRule | null; onClose: () => void }) {
  const t = useT()
  const banks = useCashBankOptions(businessId)
  const counter = useCounterAccountOptions(businessId)
  const contacts = useContactOptions(businessId)
  const [v, setV] = useState<RuleInput>(
    rule ? toInput(rule) : { name: '', bank_account_id: null, contains: '', direction: 'any', target_account_id: '', contact_id: null, priority: 100, active: true },
  )
  const set = <K extends keyof RuleInput>(k: K, x: RuleInput[K]) => setV((o) => ({ ...o, [k]: x }))
  const save = useSave({
    mutationFn: (body: RuleInput, ctx) => (rule ? api.put<BankRule>(biz(businessId, `/bank-rules/${rule.id}`), body) : api.post<BankRule>(biz(businessId, '/bank-rules'), body, ctx)),
    invalidate: () => [bankKeys.all(businessId)],
    success: 'bank.rule.saved',
    onSuccess: onClose,
  })
  const err = save.error && Object.keys(save.fieldErrors).length === 0 ? errorMessage(save.error, t) : null
  return (
    <Dialog
      open
      onClose={onClose}
      title={rule ? t('bank.rule.edit') : t('bank.rule.new')}
      description={t('bank.rule.dialogHelp')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} disabled={!v.contains || !v.target_account_id} onClick={() => save.mutate({ ...v, name: v.name || v.contains })} />
        </>
      }
    >
      <TextField label={t('bank.rule.name')} value={v.name} placeholder={v.contains} onChange={(e) => set('name', e.target.value)} error={save.fieldErrors.name} />
      <TextField label={t('bank.rule.contains')} value={v.contains} onChange={(e) => set('contains', e.target.value)} helper={t('bank.rule.containsHelp')} error={save.fieldErrors.contains} />
      <div className="grid grid-cols-2 gap-3">
        <Select<RuleInput['direction']>
          label={t('bank.rule.direction')}
          value={v.direction}
          onChange={(x) => set('direction', x)}
          options={(['any', 'in', 'out'] as const).map((d) => ({ value: d, label: t(`bank.rule.dir.${d}`) }))}
        />
        <Combobox
          label={t('bank.rule.bankAccount')}
          value={v.bank_account_id}
          onChange={(x) => set('bank_account_id', x)}
          options={banks.options}
          placeholder={t('bank.rule.allAccounts')}
          error={save.fieldErrors.bank_account_id}
        />
      </div>
      <Combobox label={t('bank.rule.target')} value={v.target_account_id || null} onChange={(x) => set('target_account_id', x ?? '')} options={counter.options} error={save.fieldErrors.target_account_id} />
      <div className="grid grid-cols-2 gap-3">
        <Combobox label={t('bank.contact')} value={v.contact_id} onChange={(x) => set('contact_id', x)} options={contacts.options} placeholder={t('bank.optional')} />
        <TextField
          label={t('bank.rule.priority')}
          inputMode="numeric"
          value={String(v.priority)}
          onChange={(e) => set('priority', Number(e.target.value.replace(/\D/g, '') || 0))}
          helper={t('bank.rule.priorityHelp')}
        />
      </div>
      <Switch checked={v.active} onChange={(x) => set('active', x)} label={t('bank.rule.active')} />
      {err && <Notice tone="error">{err}</Notice>}
    </Dialog>
  )
}
