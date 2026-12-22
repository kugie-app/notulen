import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Breadcrumb, Button, buttonClasses, Card, DateInput, PageContent, PageHeading, TextField, TopBar } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { JournalLinesEditor, lineTotals, newLine, type EditorLine } from '../../../../../components/JournalLinesEditor'
import { api, biz, isApiError } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { errorMessage } from '../../../../../lib/errors'
import { useAccountOptions } from '../../../../../lib/ledger'
import { useSave } from '../../../../../lib/mutation'
import { useBusiness } from '../../../../../lib/queries'
import { useUnsaved } from '../../../../../lib/unsaved'
import { SaveButton } from '../../../../../components/SaveButton'

export const Route = createFileRoute('/b/$businessId/accounting/journals/new')({ component: NewJournal })

function NewJournal() {
  const { businessId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate()
  const lockDate = useBusiness(businessId).data?.lock_date?.slice(0, 10)
  const { options } = useAccountOptions(businessId)
  const [date, setDate] = useState(today())
  const [memo, setMemo] = useState('')
  const [lines, setLines] = useState<EditorLine[]>([newLine(), newLine()])
  const unsaved = useUnsaved([date, memo, lines])
  const totals = lineTotals(lines)
  const locked = Boolean(lockDate && date <= lockDate)

  const save = useSave({
    mutationFn: (_: { another: boolean }, ctx) =>
      api.post<{ id: string }>(
        biz(businessId, '/journals'),
        {
          date,
          memo,
          lines: totals.used.map((l) => ({ account_id: l.account_id, debit: l.debit || '0', credit: l.credit || '0', description: l.description, contact_id: null })),
        },
        ctx,
      ),
    invalidate: () => [['biz', businessId, 'ledger']],
    success: 'journal.saved',
    quietCodes: ['period_locked'],
    onSuccess: (r, v) => {
      unsaved.markSaved()
      if (!v.another) return void navigate({ to: '/b/$businessId/accounting/journals/$journalId', params: { businessId, journalId: r.id } })
      setMemo('')
      setLines([newLine(), newLine()])
    },
  })
  const serverError = isApiError(save.error) && (save.error.code === 'period_locked' || save.error.isInvalid) ? errorMessage(save.error, t) : null

  return (
    <>
      {unsaved.dialog}
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="j" to="/b/$businessId/accounting/journals" params={{ businessId }} className="hover:text-ink">
                {t('nav.journals')}
              </Link>,
              t('journal.new'),
            ]}
          />
        }
      />
      <PageContent>
        <PageHeading title={t('journal.new')} subtitle={t('journal.new.subtitle')} />
        <form
          className="flex flex-col gap-6"
          onSubmit={(e) => {
            e.preventDefault()
            if (totals.balanced && !locked) save.mutate({ another: false })
          }}
        >
          <div className="flex gap-3">
            <DateInput className="w-48" label={t('ledger.date')} value={date} onChange={setDate} error={locked ? t('error.period_locked') : save.fieldErrors.date} required />
            <TextField fieldClassName="flex-1" label={t('journal.memo')} value={memo} onChange={(e) => setMemo(e.target.value)} placeholder={t('journal.memo.placeholder')} />
          </div>
          <Card className="pb-4">
            <JournalLinesEditor lines={lines} onChange={setLines} accounts={options} errors={save.fieldErrors} />
          </Card>
          {serverError && <Notice tone="error">{serverError}</Notice>}
          <div className="flex justify-end gap-2">
            <Link to="/b/$businessId/accounting/journals" params={{ businessId }} className={buttonClasses({ variant: 'ghost' })}>
              {t('common.cancel')}
            </Link>
            <Button variant="secondary" label={t('form.saveAnother')} disabled={save.isPending || !totals.balanced || locked} onClick={() => save.mutate({ another: true })} />
            <SaveButton type="submit" label={t('journal.post')} loading={save.isPending} disabled={!totals.balanced || locked} />
          </div>
        </form>
      </PageContent>
    </>
  )
}
