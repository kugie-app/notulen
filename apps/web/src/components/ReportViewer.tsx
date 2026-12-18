import { Link, useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useLocale, useT, type Locale } from '@notulen/i18n'
import {
  Breadcrumb,
  Button,
  Checkbox,
  Combobox,
  cx,
  DateInput,
  DateRangePicker,
  EmptyState,
  PageContent,
  PageSpinner,
  Select,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TopBar,
  TR,
  useToast,
} from '@notulen/ui'
import { api, biz } from '../lib/api'
import { downloadReport, saveBlob } from '../lib/download'
import { errorMessage } from '../lib/errors'
import { useItemOptions, useWarehouseOptions } from '../lib/inventory'
import { useAccountOptions } from '../lib/ledger'
import { useBusiness } from '../lib/queries'
import { formatCell, indentPx, reportToCsv, rowClass, safeFileName, type Report, type ReportRow } from '../lib/report'
import { buildQuery, reportEndpoint, withDefaults, type ReportEntry, type ReportParams } from '../lib/reportRegistry'

const reportKey = (businessId: string, key: string, query: unknown) => ['biz', businessId, 'ledger', 'report', key, query] as const

/**
 * Renders any registered report: period and option controls, the table of
 * an export.Report (columns, rows with indent/bold/kind, totals) and
 * download buttons. Params live in the URL so a report can be linked.
 */
export function ReportViewer({ businessId, entry, params, onParams }: { businessId: string; entry: ReportEntry; params: ReportParams; onParams: (p: ReportParams) => void }) {
  const t = useT()
  const { locale } = useLocale()
  const business = useBusiness(businessId).data
  const p = useMemo(() => withDefaults(entry, params), [entry, params])
  const query = useMemo(() => buildQuery(entry, p, locale, { fiscalYearStart: business?.fiscal_year_start ?? 1 }), [entry, p, locale, business?.fiscal_year_start])
  const missing = entry.requires && !p[`${entry.requires}_id`]
  const q = useQuery({
    queryKey: reportKey(businessId, entry.key, query),
    queryFn: async ({ signal }) => {
      const json = await api.get<unknown>(biz(businessId, reportEndpoint(entry, p)), query, signal)
      return entry.adapt ? entry.adapt(json, { t, locale, business: business?.name ?? '', params: p }) : (json as Report)
    },
    enabled: !missing,
    placeholderData: (prev) => prev,
  })
  const set = (patch: Partial<ReportParams>) => onParams({ ...params, ...patch })

  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="r" to="/b/$businessId/reports" params={{ businessId }} className="hover:text-ink">
                {t('nav.reports')}
              </Link>,
              t(entry.label),
            ]}
          />
        }
        actions={<Downloads businessId={businessId} entry={entry} path={reportEndpoint(entry, p)} query={query} report={q.data} disabled={Boolean(missing) || !q.data} />}
      />
      <PageContent>
        <Controls businessId={businessId} entry={entry} p={p} set={set} />
        <div className="overflow-hidden rounded-[10px] border border-border">
          {missing ? (
            <EmptyState title={t(entry.requires === 'item' ? 'reports.pickItem' : 'reports.pickFilter')} />
          ) : q.isPending ? (
            <PageSpinner />
          ) : q.error ? (
            <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
          ) : (
            <ReportTable report={q.data} businessId={businessId} params={p} locale={locale} stale={q.isFetching} />
          )}
        </div>
      </PageContent>
    </>
  )
}

function Controls({ businessId, entry, p, set }: { businessId: string; entry: ReportEntry; p: ReportParams; set: (patch: Partial<ReportParams>) => void }) {
  const t = useT()
  const thisYear = new Date().getFullYear()
  const years = Array.from({ length: 8 }, (_, i) => String(thisYear + 1 - i))
  const monthly = p.columns === 'monthly'
  return (
    <div className="flex flex-wrap items-end gap-3">
      {entry.period === 'range' && <DateRangePicker value={{ from: p.from ?? '', to: p.to ?? '' }} onChange={(r) => set({ from: r.from, to: r.to })} />}
      {entry.period === 'asOf' && <DateInput className="w-44" aria-label={t('reports.asOf')} value={p.as_of} onChange={(v) => v && set({ as_of: v })} />}
      {entry.period === 'year' && (
        <Select className="w-32" value={p.year ?? String(thisYear)} onChange={(v) => set({ year: v })} options={years.map((y) => ({ value: y, label: y }))} />
      )}
      {entry.compare && (
        <Select<NonNullable<ReportParams['compare']>>
          className="w-56"
          disabled={monthly}
          value={p.compare ?? ''}
          onChange={(v) => set({ compare: v || undefined, compare_count: v ? (p.compare_count ?? '1') : undefined })}
          options={[
            { value: '', label: t('reports.compare.none') },
            { value: 'previous_period', label: t('reports.compare.previousPeriod') },
            { value: 'previous_year', label: t('reports.compare.previousYear') },
          ]}
        />
      )}
      {entry.compare && p.compare && !monthly && (
        <Select
          className="w-36"
          value={p.compare_count ?? '1'}
          onChange={(v) => set({ compare_count: v })}
          options={['1', '2', '3', '4'].map((n) => ({ value: n, label: t('reports.compare.count', { n }) }))}
        />
      )}
      {entry.filters?.includes('account') && <AccountFilter businessId={businessId} value={p.account_id} onChange={(v) => set({ account_id: v ?? undefined })} />}
      {entry.filters?.includes('item') && <ItemFilter businessId={businessId} value={p.item_id} onChange={(v) => set({ item_id: v ?? undefined })} />}
      {entry.filters?.includes('warehouse') && <WarehouseFilter businessId={businessId} value={p.warehouse_id} onChange={(v) => set({ warehouse_id: v || undefined })} />}
      <div className="flex h-9 items-center gap-4">
        {entry.monthly && <Checkbox checked={monthly} onChange={(v) => set({ columns: v ? 'monthly' : undefined, compare: v ? undefined : p.compare })} label={t('reports.monthly')} />}
        {entry.showZero && <Checkbox checked={p.show_zero === '1'} onChange={(v) => set({ show_zero: v ? '1' : undefined })} label={t('reports.showZero')} />}
      </div>
    </div>
  )
}

function AccountFilter({ businessId, value, onChange }: { businessId: string; value?: string; onChange: (v: string | null) => void }) {
  const t = useT()
  const { options } = useAccountOptions(businessId)
  return <Combobox className="w-72" value={value ?? null} onChange={onChange} options={options} placeholder={t('reports.allAccounts')} />
}

function ItemFilter({ businessId, value, onChange }: { businessId: string; value?: string; onChange: (v: string | null) => void }) {
  const t = useT()
  const { options } = useItemOptions(businessId, true)
  return <Combobox className="w-72" value={value ?? null} onChange={onChange} options={options} placeholder={t('reports.pickItem')} />
}

function WarehouseFilter({ businessId, value, onChange }: { businessId: string; value?: string; onChange: (v: string) => void }) {
  const t = useT()
  const { options } = useWarehouseOptions(businessId)
  return <Select className="w-56" value={value ?? ''} onChange={onChange} options={[{ value: '', label: t('reports.allWarehouses') }, ...options]} />
}

function Downloads({ businessId, entry, path, query, report, disabled }: { businessId: string; entry: ReportEntry; path: string; query: Record<string, string | number | boolean | null | undefined>; report?: Report; disabled: boolean }) {
  const t = useT()
  const toast = useToast()
  const [busy, setBusy] = useState<string | null>(null)
  const formats = entry.adapt ? (['csv'] as const) : (['xlsx', 'csv', 'pdf'] as const)
  const run = async (f: 'xlsx' | 'csv' | 'pdf') => {
    setBusy(f)
    try {
      if (entry.adapt) {
        if (report) saveBlob(new Blob(['\uFEFF' + reportToCsv(report)], { type: 'text/csv;charset=utf-8' }), `${safeFileName(report.file_name)}.csv`)
      } else {
        await downloadReport(biz(businessId, path), query, f, report?.file_name)
      }
    } catch (e) {
      toast.show({ tone: 'error', title: t('reports.downloadFailed'), description: errorMessage(e, t) })
    } finally {
      setBusy(null)
    }
  }
  return (
    <div className="flex items-center gap-2">
      {formats.map((f) => (
        <Button key={f} size="sm" variant="secondary" label={t(`reports.download.${f}`)} loading={busy === f} disabled={disabled || (busy !== null && busy !== f)} onClick={() => void run(f)} />
      ))}
    </div>
  )
}

/** The rendered sheet: title block, columns, rows and totals. */
export function ReportTable({ report, businessId, params, locale, stale }: { report?: Report; businessId: string; params: ReportParams; locale: Locale; stale?: boolean }) {
  const t = useT()
  const navigate = useNavigate()
  if (!report) return null
  const rows = report.rows ?? []
  const totals = report.totals ?? []
  const subtitle = report.subtitle || [report.business, report.period].filter(Boolean).join(' · ')
  // Account rows open the account's ledger for the same period.
  const from = params.from ?? (params.as_of ? `${params.as_of.slice(0, 4)}-01-01` : undefined)
  const to = params.to ?? params.as_of
  const openAccount = (row: ReportRow) =>
    row.account_id && row.kind === 'account'
      ? () => void navigate({ to: '/b/$businessId/accounting/accounts/$accountId', params: { businessId, accountId: row.account_id! }, search: { from, to } })
      : undefined
  return (
    <div className={cx('flex flex-col transition-opacity', stale && 'opacity-60')}>
      <div className="flex flex-col gap-1 px-5 py-4">
        <p className="text-[16px] font-semibold text-ink">{report.title}</p>
        <p className="text-[13px] text-ink-dim">{subtitle}</p>
      </div>
      {rows.length === 0 && totals.length === 0 ? (
        <EmptyState className="border-t border-border" title={t('reports.empty')} description={t('reports.emptyBody')} />
      ) : (
        <Table>
          <THead>
            <tr>
              {report.columns.map((c, i) => (
                <TH key={c.key + i} align={c.type === 'money' || c.type === 'number' ? 'right' : 'left'}>
                  {c.label}
                </TH>
              ))}
            </tr>
          </THead>
          <TBody>
            {[...rows, ...totals].map((row, ri) => (
              <TR key={ri} className={rowClass(row)} onClick={openAccount(row)}>
                {row.kind === 'blank' ? (
                  <td colSpan={report.columns.length} />
                ) : (
                  report.columns.map((c, ci) => {
                    const cell = formatCell(c, row.values[ci] ?? null, locale)
                    const mono = c.type === 'money' || c.type === 'number'
                    return (
                      <TD
                        key={ci}
                        align={cell.align}
                        mono={mono}
                        className={cx('h-9 text-[13px] whitespace-nowrap', cell.negative && 'text-negative', row.kind === 'section' && 'h-8 text-[12px]')}
                        style={ci === 0 ? { paddingLeft: 20 + indentPx(row) } : undefined}
                      >
                        {cell.text}
                      </TD>
                    )
                  })
                )}
              </TR>
            ))}
          </TBody>
        </Table>
      )}
      {report.footer && <p className="border-t border-border px-5 py-3 text-[12px] text-ink-faint">{report.footer}</p>}
    </div>
  )
}
