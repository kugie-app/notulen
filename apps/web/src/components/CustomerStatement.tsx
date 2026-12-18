import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useLocale, useT } from '@notulen/i18n'
import { Button, Card, DateRangePicker, EmptyState, Spinner } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { monthRange } from '../lib/dates'
import { downloadReport } from '../lib/download'
import { errorMessage } from '../lib/errors'
import type { Report } from '../lib/report'
import { salesKeys } from '../lib/sales'
import { ReportTable } from './ReportViewer'

/**
 * Customer statement (GET /contacts/{id}/statement): invoices, payments and
 * returns in a period with opening and closing balance, plus a PDF to send.
 */
export function CustomerStatement({ businessId, contactId, name }: { businessId: string; contactId: string; name: string }) {
  const t = useT()
  const { locale } = useLocale()
  const [range, setRange] = useState(() => {
    const m = monthRange()
    return { from: `${m.from.slice(0, 4)}-01-01`, to: m.to }
  })
  const path = biz(businessId, `/contacts/${contactId}/statement`)
  const q = useQuery({
    queryKey: salesKeys.statement(businessId, contactId, range.from, range.to),
    queryFn: ({ signal }) => api.get<Report>(path, { from: range.from, to: range.to, lang: locale }, signal),
    placeholderData: (p) => p,
  })
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)
  const pdf = () => {
    setBusy(true)
    setErr(null)
    downloadReport(path, { from: range.from, to: range.to, lang: locale }, 'pdf', `${t('sales.statement.file')}-${name.replace(/[^\w.-]+/g, '_')}-${range.to}.pdf`)
      .catch((e: unknown) => setErr(errorMessage(e, t)))
      .finally(() => setBusy(false))
  }
  return (
    <Card
      title={t('sales.statement')}
      meta={
        <span className="flex items-center gap-2">
          {err && <span className="text-[12px] text-negative">{err}</span>}
          <DateRangePicker value={range} onChange={setRange} />
          <Button size="sm" variant="secondary" label={t('sales.downloadPdf')} loading={busy} onClick={pdf} />
        </span>
      }
    >
      {q.isPending ? (
        <div className="flex justify-center py-8">
          <Spinner />
        </div>
      ) : q.error ? (
        <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
      ) : (
        <div className="px-5 pb-4">
          <ReportTable report={q.data} businessId={businessId} params={range} locale={locale} stale={q.isFetching} />
        </div>
      )}
    </Card>
  )
}
