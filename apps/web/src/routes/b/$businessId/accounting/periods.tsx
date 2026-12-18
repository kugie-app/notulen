import { createFileRoute } from '@tanstack/react-router'
import { useEffect, useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Breadcrumb, Button, Card, DateInput, Dialog, Divider, PageContent, PageHeading, SectionHeading, Select, TopBar } from '@notulen/ui'
import { AccountingTabs } from '../../../../components/AccountingTabs'
import { api, biz } from '../../../../lib/api'
import { dateOnly, isoDate } from '../../../../lib/dates'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { qk, useBusiness, useYearCloses } from '../../../../lib/queries'
import type { BusinessProfile } from '../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/accounting/periods')({ component: Periods })

/** The last few fiscal year ends up to today, newest first. */
function fiscalYearEnds(startMonth: number, count = 5): string[] {
  const now = new Date()
  const out: string[] = []
  // A fiscal year starting in month m (1-12) ends on the last day of month m-1 of the next year.
  let end = new Date(now.getFullYear(), startMonth - 1, 0)
  if (end > now) end = new Date(now.getFullYear() - 1, startMonth - 1, 0)
  for (let i = 0; i < count; i++) {
    out.push(isoDate(end))
    end = new Date(end.getFullYear() - 1, end.getMonth() + 1, 0)
  }
  return out
}

function Periods() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const business = useBusiness(businessId).data
  const editable = can(business?.grants, 'ledger', 'edit')
  const closes = useYearCloses(businessId)
  const [lockDate, setLockDate] = useState('')
  useEffect(() => setLockDate(dateOnly(business?.lock_date)), [business?.lock_date])

  const saveLock = useSave({
    mutationFn: (d: string) => api.put<BusinessProfile>(biz(businessId, '/lock-date'), { lock_date: d || null }),
    optimistic: { queryKey: () => qk.business(businessId), update: (old, d) => (old ? { ...(old as BusinessProfile), lock_date: d || null } : old) },
    invalidate: () => [qk.business(businessId)],
    success: 'periods.lock.saved',
  })

  const ends = useMemo(() => fiscalYearEnds(business?.fiscal_year_start ?? 1), [business?.fiscal_year_start])
  const closed = new Set((closes.data ?? []).map((c) => dateOnly(c.year_end)))
  const [yearEnd, setYearEnd] = useState<string | null>(null)
  const [confirm, setConfirm] = useState(false)
  const close = useSave({
    mutationFn: (ye: string, ctx) => api.post(biz(businessId, '/year-close'), { year_end: ye }, ctx),
    invalidate: () => [['biz', businessId, 'ledger'], qk.business(businessId)],
    success: 'periods.close.done',
    onSuccess: () => setConfirm(false),
  })

  return (
    <>
      <TopBar title={<Breadcrumb items={[t('nav.section.accounting'), t('accounting.periods')]} />} />
      <PageContent width="form">
        <AccountingTabs businessId={businessId} />
        <PageHeading title={t('accounting.periods')} subtitle={t('periods.subtitle')} />

        <section className="flex flex-col gap-4">
          <SectionHeading title={t('periods.lock.title')} description={t('periods.lock.body')} />
          <div className="flex items-end gap-3">
            <DateInput className="w-56" label={t('periods.lock.date')} value={lockDate} onChange={setLockDate} disabled={!editable} />
            {editable && (
              <>
                <Button variant="inverse" label={t('periods.lock.save')} loading={saveLock.isPending} onClick={() => saveLock.mutate(lockDate)} />
                {business?.lock_date && <Button variant="ghost" label={t('periods.lock.clear')} onClick={() => (setLockDate(''), saveLock.mutate(''))} />}
              </>
            )}
          </div>
          <p className="text-[12px] text-ink-faint">
            {business?.lock_date ? t('periods.lock.current', { date: formatDate(business.lock_date, locale, 'long') }) : t('periods.lock.none')}
          </p>
        </section>

        <Divider />

        <section className="flex flex-col gap-4">
          <SectionHeading title={t('periods.close.title')} description={t('periods.close.body')} />
          {editable && (
            <div className="flex items-end gap-3">
              <Select
                className="w-64"
                label={t('periods.close.yearEnd')}
                value={yearEnd}
                onChange={setYearEnd}
                placeholder={t('periods.close.pick')}
                options={ends.map((e) => ({ value: e, label: formatDate(e, locale, 'long'), disabled: closed.has(e) }))}
              />
              <Button variant="inverse" label={t('periods.close.submit')} disabled={!yearEnd} onClick={() => setConfirm(true)} />
            </div>
          )}
          <Card title={t('periods.close.history')}>
            {(closes.data ?? []).length === 0 ? (
              <p className="px-5 py-4 text-[13px] text-ink-faint">{t('periods.close.noneYet')}</p>
            ) : (
              closes.data!.map((c, i, xs) => (
                <div key={c.year_end} className={`flex items-center justify-between px-5 py-3 text-[14px] ${i < xs.length - 1 ? 'border-b border-border' : ''}`}>
                  <span>{t('periods.close.row', { date: formatDate(c.year_end, locale, 'long') })}</span>
                  <span className="text-[12px] text-ink-faint">{formatDate(c.closed_at, locale, 'dateTime')}</span>
                </div>
              ))
            )}
          </Card>
        </section>
      </PageContent>
      <Dialog
        open={confirm}
        onClose={() => setConfirm(false)}
        size="sm"
        title={t('periods.close.confirm.title')}
        description={yearEnd ? t('periods.close.confirm.body', { date: formatDate(yearEnd, locale, 'long') }) : undefined}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setConfirm(false)} />
            <Button variant="inverse" label={t('periods.close.submit')} loading={close.isPending} onClick={() => yearEnd && close.mutate(yearEnd)} />
          </>
        }
      />
    </>
  )
}
