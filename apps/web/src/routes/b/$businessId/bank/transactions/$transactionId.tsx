import { createFileRoute } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Button, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { BankCrumb, Facts, useAccountLabel, VoidBadge } from '../../../../../components/bank/BankCommon'
import { ConfirmDialog } from '../../../../../components/bank/BankDialogs'
import { api, biz } from '../../../../../lib/api'
import { useBankTransaction } from '../../../../../lib/bank'
import { useContactOptions } from '../../../../../lib/contacts'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/bank/transactions/$transactionId')({ component: TransactionPage })

function TransactionPage() {
  const { businessId, transactionId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const q = useBankTransaction(businessId, transactionId)
  const accountLabel = useAccountLabel(businessId)
  const contacts = useContactOptions(businessId)
  const [voiding, setVoiding] = useState(false)
  const voidIt = useSave({
    mutationFn: (_: void, ctx) => api.post(biz(businessId, `/bank-transactions/${transactionId}/void`), undefined, ctx),
    invalidate: () => [['biz', businessId, 'ledger']],
    success: 'bank.voided',
    quietCodes: ['period_locked', 'already_reconciled'],
    onSuccess: () => setVoiding(false),
  })

  const crumb = (label: string) => <BankCrumb businessId={businessId} items={[t('bank.tab.transactions'), label]} />
  if (q.isPending) return <PageSpinner />
  if (q.error || !q.data) {
    return (
      <>
        <TopBar title={crumb('…')} />
        <PageContent>
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        </PageContent>
      </>
    )
  }
  const tx = q.data
  return (
    <>
      <TopBar
        title={crumb(tx.number)}
        actions={!tx.voided_at && can(grants, 'bank', 'delete') ? <Button size="sm" variant="secondary" label={t('bank.void.action')} onClick={() => setVoiding(true)} /> : undefined}
      />
      <PageContent>
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="font-mono text-[22px] font-medium text-ink">{tx.number}</h1>
          <Badge tone={tx.kind === 'receive' ? 'positive' : 'neutral'}>{t(`bank.tx.kind.${tx.kind}`)}</Badge>
          {tx.voided_at && <VoidBadge />}
        </div>
        <Facts
          items={[
            [t('bank.date'), formatDate(tx.date, locale, 'long')],
            [t(tx.kind === 'receive' ? 'bank.tx.depositTo' : 'bank.tx.payFrom'), accountLabel(tx.account_id)],
            [t('bank.contact'), tx.contact_id ? (contacts.byId.get(tx.contact_id)?.name ?? '…') : '–'],
            [t('bank.total'), <Amount key="t" value={tx.total} className="font-medium" />],
          ]}
        />
        {tx.memo && <p className="text-[14px] text-ink-dim">{tx.memo}</p>}
        <div className="overflow-hidden rounded-[10px] border border-border">
          <Table>
            <THead>
              <tr>
                <TH>{t('bank.account')}</TH>
                <TH>{t('bank.description')}</TH>
                <TH align="right">{t('bank.amount')}</TH>
              </tr>
            </THead>
            <TBody>
              {(tx.lines ?? []).map((l) => (
                <TR key={l.id}>
                  <TD>{accountLabel(l.account_id)}</TD>
                  <TD muted>{l.description || '–'}</TD>
                  <TD align="right" mono>
                    <Amount value={l.amount} />
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </div>
      </PageContent>
      <ConfirmDialog
        open={voiding}
        onClose={() => setVoiding(false)}
        title={t('bank.void.title', { number: tx.number })}
        body={t('bank.void.body')}
        confirm={t('bank.void.action')}
        loading={voidIt.isPending}
        error={voidIt.error ? errorMessage(voidIt.error, t) : null}
        onConfirm={() => voidIt.mutate()}
      />
    </>
  )
}
