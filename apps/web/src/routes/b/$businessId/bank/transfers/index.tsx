import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, DateRangePicker, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { BankCrumb, BankTabs, VoidBadge } from '../../../../../components/bank/BankCommon'
import { ConfirmDialog, TransferDialog } from '../../../../../components/bank/BankDialogs'
import { api, biz } from '../../../../../lib/api'
import { isZero, useTransfers, type TransferRow } from '../../../../../lib/bank'
import { rangeSearch, withMonthDefault } from '../../../../../lib/dates'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/bank/transfers/')({ validateSearch: rangeSearch, component: Transfers })

function Transfers() {
  const { businessId } = Route.useParams()
  const { from, to } = withMonthDefault(Route.useSearch())
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const q = useTransfers(businessId, from, to)
  const [creating, setCreating] = useState(false)
  const [voiding, setVoiding] = useState<TransferRow | null>(null)
  const voidIt = useSave({
    mutationFn: (id: string, ctx) => api.post(biz(businessId, `/bank-transfers/${id}/void`), undefined, ctx),
    invalidate: () => [['biz', businessId, 'ledger']],
    success: 'bank.voided',
    quietCodes: ['period_locked', 'already_reconciled'],
    onSuccess: () => setVoiding(null),
  })
  const rows = q.data ?? []
  return (
    <>
      <TopBar
        title={<BankCrumb businessId={businessId} items={[t('bank.tab.transfers')]} />}
        actions={
          <>
            <DateRangePicker value={{ from, to }} onChange={(r) => void navigate({ search: r })} />
            {can(grants, 'bank', 'create') && <Button size="sm" label={t('bank.transfer.new')} onClick={() => setCreating(true)} />}
          </>
        }
      />
      <PageContent>
        <BankTabs businessId={businessId} />
        <div className="overflow-hidden rounded-[10px] border border-border">
          {q.isPending ? (
            <PageSpinner />
          ) : q.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('bank.transfer.empty')} description={t('bank.transfer.emptyBody')} />
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[820px]">
                <THead>
                  <tr>
                    <TH>{t('bank.date')}</TH>
                    <TH>{t('bank.col.number')}</TH>
                    <TH>{t('bank.transfer.from')}</TH>
                    <TH>{t('bank.transfer.to')}</TH>
                    <TH align="right">{t('bank.amount')}</TH>
                    <TH align="right">{t('bank.transfer.fee')}</TH>
                    <TH />
                  </tr>
                </THead>
                <TBody>
                  {rows.map((r) => (
                    <TR key={r.id}>
                      <TD muted>{formatDate(r.date, locale)}</TD>
                      <TD mono>{r.number}</TD>
                      <TD>{r.from_account}</TD>
                      <TD>{r.to_account}</TD>
                      <TD align="right" mono>
                        <Amount value={r.amount} className={r.voided_at ? 'text-ink-faint line-through' : ''} />
                      </TD>
                      <TD align="right" mono muted>
                        {isZero(r.fee) ? '–' : <Amount value={r.fee} />}
                      </TD>
                      <TD align="right">
                        {r.voided_at ? (
                          <VoidBadge />
                        ) : can(grants, 'bank', 'delete') ? (
                          <Button size="sm" variant="ghost" label={t('bank.void.action')} onClick={() => setVoiding(r)} />
                        ) : null}
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
          )}
        </div>
        <p className="text-[12px] text-ink-faint">{t('bank.transfer.hint')}</p>
      </PageContent>
      <TransferDialog businessId={businessId} open={creating} onClose={() => setCreating(false)} />
      <ConfirmDialog
        open={voiding !== null}
        onClose={() => setVoiding(null)}
        title={t('bank.void.title', { number: voiding?.number ?? '' })}
        body={t('bank.void.body')}
        confirm={t('bank.void.action')}
        loading={voidIt.isPending}
        error={voidIt.error ? errorMessage(voidIt.error, t) : null}
        onConfirm={() => voiding && voidIt.mutate(voiding.id)}
      />
    </>
  )
}

