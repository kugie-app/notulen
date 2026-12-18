import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Button, Card, DateRangePicker, EmptyState, PageSpinner, useToast } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { monthRange } from '../../lib/dates'
import { downloadReport } from '../../lib/download'
import { errorMessage } from '../../lib/errors'
import { purKeys } from '../../lib/purchases'
import type { Report } from '../../lib/report'
import { ReportTable } from '../ReportViewer'

/** Supplier statement (GET /suppliers/{id}/statement): bills, payments, returns and the running balance for a period. */
export function SupplierStatement({ businessId, supplierId }: { businessId: string; supplierId: string }) {
  const t = useT()
  const { locale } = useLocale()
  const toast = useToast()
  const [range, setRange] = useState(monthRange)
  const [busy, setBusy] = useState<string | null>(null)
  const path = biz(businessId, `/suppliers/${supplierId}/statement`)
  const q = useQuery({
    queryKey: purKeys.statement(businessId, supplierId, range.from, range.to, locale),
    queryFn: ({ signal }) => api.get<Report>(path, { from: range.from, to: range.to, lang: locale }, signal),
    placeholderData: (prev) => prev,
  })
  const download = async (format: 'pdf' | 'xlsx' | 'csv') => {
    setBusy(format)
    try {
      await downloadReport(path, { from: range.from, to: range.to, lang: locale }, format, q.data?.file_name)
    } catch (e) {
      toast.show({ tone: 'error', title: t('purchases.statement.downloadFailed'), description: errorMessage(e, t) })
    } finally {
      setBusy(null)
    }
  }
  return (
    <Card
      title={t('purchases.statement.title')}
      meta={
        <div className="flex items-center gap-2">
          <DateRangePicker value={range} onChange={setRange} />
          {(['pdf', 'xlsx', 'csv'] as const).map((f) => (
            <Button key={f} variant="ghost" size="sm" label={f.toUpperCase()} loading={busy === f} disabled={!q.data} onClick={() => void download(f)} />
          ))}
        </div>
      }
    >
      {q.isPending ? (
        <PageSpinner />
      ) : q.error ? (
        <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
      ) : (
        <div className="overflow-x-auto">
          <ReportTable report={q.data} businessId={businessId} params={range} locale={locale} stale={q.isPlaceholderData} />
        </div>
      )}
    </Card>
  )
}
