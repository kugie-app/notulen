import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Breadcrumb, Button, Card, DateInput, Dialog, EmptyState, fromCents, PageContent, PageHeading, PageSpinner, Table, TBody, TD, TH, THead, toCents, TopBar, TR } from '@notulen/ui'
import { api, biz } from '../../../../../lib/api'
import { dateOnly } from '../../../../../lib/dates'
import { can } from '../../../../../lib/grants'
import { accountName, sourceKey } from '../../../../../lib/ledger'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness, useJournal } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/accounting/journals/$journalId')({ component: JournalDetail })

function JournalDetail() {
  const { businessId, journalId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const { data, isPending, error } = useJournal(businessId, journalId)
  const [reversing, setReversing] = useState(false)
  const [revDate, setRevDate] = useState('')
  const reverse = useSave({
    mutationFn: (date: string, ctx) => api.post<{ id: string }>(biz(businessId, `/journals/${journalId}/reverse`), { date }, ctx),
    invalidate: () => [['biz', businessId, 'ledger']],
    success: 'journal.reversedOk',
    onSuccess: (r) => {
      setReversing(false)
      void navigate({ to: '/b/$businessId/accounting/journals/$journalId', params: { businessId, journalId: r.id } })
    },
  })

  if (isPending) return <PageSpinner />
  if (error || !data) return <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
  const e = data.entry
  let debit = 0n
  let credit = 0n
  for (const l of data.lines) {
    debit += toCents(l.debit) ?? 0n
    credit += toCents(l.credit) ?? 0n
  }
  const canReverse = e.source_type === 'manual' && !e.reversed_by && !e.reversal_of && can(grants, 'ledger', 'edit')

  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="j" to="/b/$businessId/accounting/journals" params={{ businessId }} search={{}} className="hover:text-ink">
                {t('nav.journals')}
              </Link>,
              e.number,
            ]}
          />
        }
        actions={
          canReverse && (
            <Button
              size="sm"
              variant="secondary"
              label={t('journal.reverse')}
              onClick={() => {
                setRevDate(dateOnly(e.date))
                setReversing(true)
              }}
            />
          )
        }
      />
      <PageContent>
        <PageHeading
          title={e.memo || t(`source.${sourceKey(e.source_type)}`)}
          subtitle={`${e.number} · ${formatDate(e.date, locale, 'long')} · ${t(`source.${sourceKey(e.source_type)}`)}${e.source_number ? ' ' + e.source_number : ''}`}
          actions={
            <>
              {e.reversed_by && (
                <Link to="/b/$businessId/accounting/journals/$journalId" params={{ businessId, journalId: e.reversed_by }}>
                  <Badge tone="faint">{t('journal.reversed')} →</Badge>
                </Link>
              )}
              {e.reversal_of && (
                <Link to="/b/$businessId/accounting/journals/$journalId" params={{ businessId, journalId: e.reversal_of }}>
                  <Badge tone="neutral">{t('journal.reversalOf')} →</Badge>
                </Link>
              )}
            </>
          }
        />
        <Card>
          <Table>
            <THead>
              <tr>
                <TH className="w-28">{t('accounts.code')}</TH>
                <TH>{t('journal.account')}</TH>
                <TH>{t('journal.lineDescription')}</TH>
                <TH align="right" className="w-44">
                  {t('ledger.debit')}
                </TH>
                <TH align="right" className="w-44">
                  {t('ledger.credit')}
                </TH>
              </tr>
            </THead>
            <TBody>
              {data.lines.map((l) => (
                <TR key={l.id} onClick={() => void navigate({ to: '/b/$businessId/accounting/accounts/$accountId', params: { businessId, accountId: l.account_id } })}>
                  <TD mono muted>
                    {l.account_code}
                  </TD>
                  <TD>{accountName({ name: l.account_name, name_en: l.account_name_en }, locale)}</TD>
                  <TD muted className="text-[13px]">
                    {l.description}
                  </TD>
                  <TD align="right" mono>
                    {toCents(l.debit) ? <Amount value={l.debit} symbol={false} /> : ''}
                  </TD>
                  <TD align="right" mono>
                    {toCents(l.credit) ? <Amount value={l.credit} symbol={false} /> : ''}
                  </TD>
                </TR>
              ))}
              <TR className="bg-canvas/50">
                <TD />
                <TD className="text-[13px] font-medium">{t('ledger.totals')}</TD>
                <TD />
                <TD align="right" mono className="font-medium">
                  <Amount value={fromCents(debit)} />
                </TD>
                <TD align="right" mono className="font-medium">
                  <Amount value={fromCents(credit)} />
                </TD>
              </TR>
            </TBody>
          </Table>
        </Card>
      </PageContent>
      <Dialog
        open={reversing}
        onClose={() => setReversing(false)}
        size="sm"
        title={t('journal.reverse.title')}
        description={t('journal.reverse.body')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setReversing(false)} />
            <Button variant="inverse" label={t('journal.reverse')} loading={reverse.isPending} onClick={() => reverse.mutate(revDate)} />
          </>
        }
      >
        <DateInput label={t('journal.reverse.date')} value={revDate} onChange={setRevDate} />
      </Dialog>
    </>
  )
}
