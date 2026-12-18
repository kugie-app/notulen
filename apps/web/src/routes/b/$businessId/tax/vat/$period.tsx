import { createFileRoute, Link } from '@tanstack/react-router'
import { useMemo, useState, type ReactNode } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Breadcrumb, Button, Card, cx, EmptyState, formatIDR, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { DocLink, PeriodName, ReportDownloads, useCodeMessage, useFieldLabel, VatFlow, VatStatusBadge } from '../../../../../components/TaxOutputs'
import { ExportDialog, PeriodActionDialog, UploadNumbersDialog } from '../../../../../components/VatDialogs'
import { VatReconciliation } from '../../../../../components/VatReconciliation'
import { biz } from '../../../../../lib/api'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'
import { addMonths, countIssues, isPeriod, periodOf, resultTone, sortIssues, useWorksheet, type VatDoc, type VatIssue, type VatSide, type Worksheet } from '../../../../../lib/vat'

export const Route = createFileRoute('/b/$businessId/tax/vat/$period')({ component: WorksheetPage })

type Open = null | 'export' | 'close' | 'reopen' | 'upload'

function WorksheetPage() {
  const { businessId, period } = Route.useParams()
  const t = useT()
  const valid = isPeriod(period)
  const q = useWorksheet(businessId, period, valid)
  const business = useBusiness(businessId).data
  const grants = business?.grants
  const canEdit = can(grants, 'tax', 'edit')
  const canReopen = canEdit && (business?.role === 'owner' || business?.role === 'admin')
  const [open, setOpen] = useState<Open>(null)
  const ws = q.data
  const issues = useMemo(() => countIssues(ws?.issues ?? []), [ws])
  const reported = ws?.status === 'reported'
  const invoices = useMemo(() => (ws?.output_documents ?? []).filter((d) => d.type === 'sales_invoice'), [ws])
  const current = periodOf(new Date())

  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="v" to="/b/$businessId/tax/vat" params={{ businessId }} className="hover:text-ink">
                {t('nav.vat')}
              </Link>,
              valid ? <PeriodName key="p" period={period} /> : period,
            ]}
          />
        }
        actions={
          ws && (
            <div className="flex flex-wrap justify-end gap-2">
              <ReportDownloads path={biz(businessId, `/vat/periods/${period}/report`)} query={{}} label="vat.action.download" fileName={`PPN_${period}`} />
              {canEdit && <Button variant="secondary" size="sm" label={t('vat.action.uploadNumbers')} onClick={() => setOpen('upload')} />}
              {reported
                ? canReopen && <Button variant="secondary" size="sm" label={t('vat.action.reopen')} onClick={() => setOpen('reopen')} />
                : canEdit && period <= current && <Button variant="secondary" size="sm" label={t('vat.action.close')} onClick={() => setOpen('close')} />}
              <Button size="sm" label={t('vat.action.export')} onClick={() => setOpen('export')} disabled={invoices.length === 0} />
            </div>
          )
        }
      />
      <PageContent>
        {!valid ? (
          <EmptyState title={t('error.invalid_period')} />
        ) : q.isPending ? (
          <PageSpinner />
        ) : q.error || !ws ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : (
          <>
            <Heading businessId={businessId} ws={ws} current={current} />
            {reported && ws.reported_at && <Locked at={ws.reported_at} />}
            {reported && !canReopen && canEdit && <p className="-mt-3 text-[12px] text-ink-faint">{t('vat.reopen.ownerOnly')}</p>}
            <Summary ws={ws} />
            <Issues businessId={businessId} issues={ws.issues} />
            <VatFlow compact />
            <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
              <ByCode title={t('vat.ws.output')} side={ws.output} output />
              <ByCode title={t('vat.ws.input')} side={ws.input} />
            </div>
            <Documents businessId={businessId} title={t('vat.docs.output')} docs={ws.output_documents} />
            <Documents businessId={businessId} title={t('vat.docs.input')} docs={ws.input_documents} input />
            <VatReconciliation businessId={businessId} period={period} />
            <ExportDialog businessId={businessId} period={period} open={open === 'export'} onClose={() => setOpen(null)} invoices={invoices} errorCount={issues.errors} />
            <PeriodActionDialog businessId={businessId} period={period} action="close" open={open === 'close'} onClose={() => setOpen(null)} errorCount={issues.errors} />
            <PeriodActionDialog businessId={businessId} period={period} action="reopen" open={open === 'reopen'} onClose={() => setOpen(null)} errorCount={issues.errors} />
            <UploadNumbersDialog businessId={businessId} period={period} open={open === 'upload'} onClose={() => setOpen(null)} />
          </>
        )}
      </PageContent>
    </>
  )
}

function Heading({ businessId, ws, current }: { businessId: string; ws: Worksheet; current: string }) {
  const t = useT()
  const step = (n: number) => addMonths(ws.period, n)
  const arrow = (n: -1 | 1, label: string) => {
    const target = step(n)
    const disabled = target > current
    const cls = cx('flex size-8 items-center justify-center rounded-[8px] border border-border text-ink-dim', disabled ? 'opacity-40' : 'hover:bg-raised hover:text-ink')
    const icon = (
      <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden>
        <path d={n < 0 ? 'M10 4L6 8l4 4' : 'M6 4l4 4-4 4'} stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    )
    return disabled ? (
      <span className={cls} aria-hidden>
        {icon}
      </span>
    ) : (
      <Link to="/b/$businessId/tax/vat/$period" params={{ businessId, period: target }} className={cls} aria-label={label} title={label}>
        {icon}
      </Link>
    )
  }
  return (
    <div className="flex items-end justify-between gap-6">
      <div className="flex items-center gap-3">
        {arrow(-1, t('vat.prev'))}
        <div className="flex flex-col gap-0.5">
          <h1 className="flex items-center gap-3 text-[24px] font-semibold tracking-[-0.02em] text-ink">
            <PeriodName period={ws.period} />
            <VatStatusBadge status={ws.status} />
          </h1>
          <p className="text-[13px] text-ink-faint">{ws.number ? <span className="font-mono">{ws.number}</span> : t('vat.title')}</p>
        </div>
        {arrow(1, t('vat.next'))}
      </div>
    </div>
  )
}

function Locked({ at }: { at: string }) {
  const t = useT()
  const { locale } = useLocale()
  return (
    <div className="flex items-start gap-3 rounded-[10px] border border-border bg-raised px-4 py-3">
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden className="mt-0.5 shrink-0 text-ink-dim">
        <path d="M4.5 7V5.5a3.5 3.5 0 017 0V7M3.5 7h9v6.5h-9z" stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round" />
      </svg>
      <p className="text-[13px] leading-[18px] text-ink">{t('vat.locked', { date: formatDate(at, locale, 'long') })}</p>
    </div>
  )
}

function Figure({ label, value, children, emphasis }: { label: string; value: ReactNode; children?: ReactNode; emphasis?: boolean }) {
  return (
    <div className={cx('flex min-w-0 flex-1 flex-col gap-2 rounded-[12px] border p-5', emphasis ? 'border-carbon bg-surface' : 'border-border bg-surface')}>
      <p className="text-[13px] font-medium text-ink-dim">{label}</p>
      <div className="text-[24px] font-medium tracking-[-0.02em] text-ink">{value}</div>
      {children && <div className="flex flex-col gap-0.5 text-[12px] leading-4 text-ink-faint">{children}</div>}
    </div>
  )
}

function Summary({ ws }: { ws: Worksheet }) {
  const t = useT()
  const netLabel = ws.result === 'kurang_bayar' ? t('vat.ws.net') : ws.result === 'lebih_bayar' ? t('vat.ws.netOver') : t('vat.ws.netNil')
  const abs = ws.net_ppn.startsWith('-') ? ws.net_ppn.slice(1) : ws.net_ppn
  return (
    <div className="flex flex-col gap-3 lg:flex-row">
      <Figure label={`${t('vat.ws.output')} · ${t('vat.ws.outputPayable')}`} value={<Amount value={ws.output.net_ppn} />}>
        <span>{t('vat.ws.docCount', { n: ws.output_documents.length })}</span>
        {Number(ws.output.return_ppn) !== 0 && <span>{t('vat.ws.returns', { amount: formatIDR(ws.output.return_ppn) })}</span>}
      </Figure>
      <Figure label={`${t('vat.ws.input')} · ${t('vat.ws.inputCreditable')}`} value={<Amount value={ws.input.net_ppn} />}>
        <span>{t('vat.ws.docCount', { n: ws.input_documents.length })}</span>
        {Number(ws.input.non_creditable_ppn) !== 0 && <span>{t('vat.ws.inputNonCreditable', { amount: formatIDR(ws.input.non_creditable_ppn) })}</span>}
      </Figure>
      <Figure
        emphasis
        label={netLabel}
        value={
          <span className="flex items-center gap-3">
            <Amount value={abs} />
            <Badge tone={resultTone[ws.result]}>{t(`vat.result.${ws.result}`)}</Badge>
          </span>
        }
      >
        {ws.result === 'kurang_bayar' && <span>{t('vat.ws.dueHint')}</span>}
      </Figure>
    </div>
  )
}

/** The "fix before export" checklist, errors first, each row a deep link to the document. */
function Issues({ businessId, issues }: { businessId: string; issues: VatIssue[] }) {
  const t = useT()
  const label = useFieldLabel()
  const message = useCodeMessage()
  const sorted = useMemo(() => sortIssues(issues), [issues])
  const c = countIssues(issues)
  return (
    <Card
      className={cx(c.errors > 0 && 'border-negative/40')}
      title={
        <span className="flex items-center gap-3">
          {t('vat.issues.title')}
          {c.errors > 0 && <Badge tone="negative">{t('vat.issues.errors', { n: c.errors })}</Badge>}
          {c.warnings > 0 && <Badge tone="warning">{t('vat.issues.warnings', { n: c.warnings })}</Badge>}
        </span>
      }
    >
      {sorted.length === 0 ? (
        <div className="flex items-center gap-3 px-5 py-4">
          <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden className="shrink-0 text-positive">
            <path d="M3.5 8.5l3 3 6-7" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
          <p className="text-[14px] text-ink">{t('vat.issues.none')}</p>
        </div>
      ) : (
        <>
          <p className="px-5 pt-3 pb-1 text-[13px] leading-[18px] text-ink-dim">{t('vat.issues.body')}</p>
          <ul className="flex flex-col">
            {sorted.map((i, n) => (
              <li key={`${i.document_id ?? i.document_type}-${i.field}-${n}`} className="flex items-center gap-3 border-b border-border px-5 py-3 last:border-b-0">
                <Badge tone={i.severity === 'error' ? 'negative' : 'warning'} className="w-[84px] justify-center">
                  {t(`vat.severity.${i.severity}`)}
                </Badge>
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <p className="text-[14px] text-ink">
                    <span className="text-ink-dim">{t(`vat.doc.${i.document_type}`)} </span>
                    <span className={i.document_type === 'business' ? '' : 'font-mono text-[13px]'}>{i.number}</span>
                    <span className="text-ink-dim"> · {label(i.field)}</span>
                  </p>
                  <p className={cx('text-[12px]', i.severity === 'error' ? 'text-negative' : 'text-warning')}>{message(i.code)}</p>
                </div>
                {i.path && (
                  <DocLink businessId={businessId} path={i.path} className="text-[13px] font-medium whitespace-nowrap">
                    {t('vat.issues.fix')} →
                  </DocLink>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
    </Card>
  )
}

function ByCode({ title, side, output = false }: { title: string; side: VatSide; output?: boolean }) {
  const t = useT()
  return (
    <Card title={title} meta={t('vat.ws.byCode')}>
      {side.by_code.length === 0 ? (
        <p className="px-5 py-4 text-[13px] text-ink-faint">{t('vat.docs.empty')}</p>
      ) : (
        <Table>
          <THead>
            <tr>
              <TH>{t('vat.col.code')}</TH>
              <TH align="right" className="w-16">
                {t('vat.ws.count')}
              </TH>
              <TH align="right">{t('vat.ws.dpp')}</TH>
              <TH align="right">{t('vat.ws.ppn')}</TH>
            </tr>
          </THead>
          <TBody>
            {side.by_code.map((c) => (
              <TR key={c.code}>
                <TD>
                  <span className="flex items-center gap-2">
                    <span className="font-mono text-[13px]">{c.code || '–'}</span>
                    {output && !c.payable && <Badge tone="faint">{t('vat.ws.notPayable')}</Badge>}
                  </span>
                  {c.label && <span className="block max-w-[260px] truncate text-[12px] text-ink-faint">{c.label}</span>}
                </TD>
                <TD align="right" mono muted>
                  {c.count}
                </TD>
                <TD align="right">
                  <Amount value={c.dpp} colorNegative />
                </TD>
                <TD align="right">
                  <Amount value={c.ppn} colorNegative />
                </TD>
              </TR>
            ))}
            <TR className="bg-canvas/40">
              <TD className="font-medium">{output ? t('vat.ws.outputPayable') : t('vat.ws.inputCreditable')}</TD>
              <TD />
              <TD />
              <TD align="right">
                <Amount value={side.net_ppn} className="font-medium" />
              </TD>
            </TR>
          </TBody>
        </Table>
      )}
    </Card>
  )
}

function Documents({ businessId, title, docs, input = false }: { businessId: string; title: string; docs: VatDoc[]; input?: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  return (
    <Card title={title} meta={t('vat.ws.docCount', { n: docs.length })}>
      {docs.length === 0 ? (
        <p className="px-5 py-4 text-[13px] text-ink-faint">{t('vat.docs.empty')}</p>
      ) : (
        <div className="overflow-x-auto">
          <Table>
            <THead>
              <tr>
                <TH className="w-24">{t('vat.col.date')}</TH>
                <TH>{t('vat.col.document')}</TH>
                <TH>{t('vat.col.contact')}</TH>
                <TH>{t('vat.col.nsfp')}</TH>
                <TH className="w-14">{t('vat.col.code')}</TH>
                <TH align="right">{t('vat.ws.dpp')}</TH>
                <TH align="right">{t('vat.ws.ppn')}</TH>
                {input && <TH align="right">{t('vat.col.creditable')}</TH>}
              </tr>
            </THead>
            <TBody>
              {docs.map((d) => {
                const neg = (v: string) => (d.sign < 0 && v !== '0' && !v.startsWith('-') ? `-${v}` : v)
                return (
                  <TR key={`${d.type}-${d.id}`}>
                    <TD muted className="text-[13px] whitespace-nowrap">
                      {formatDate(d.date, locale, 'short')}
                    </TD>
                    <TD>
                      <DocLink businessId={businessId} path={d.path} className="font-mono text-[13px]">
                        {d.number}
                      </DocLink>
                      <span className="block text-[12px] text-ink-faint">{t(`vat.doc.${d.type}`)}</span>
                    </TD>
                    <TD>
                      {d.contact_name || '–'}
                      {d.tax_id && <span className="block font-mono text-[12px] text-ink-faint">{d.tax_id}</span>}
                    </TD>
                    <TD mono muted>
                      {d.nsfp || <span className="font-sans text-[13px] text-ink-faint">{t('vat.nsfp.none')}</span>}
                    </TD>
                    <TD mono muted>
                      {d.code || '–'}
                    </TD>
                    <TD align="right">
                      <Amount value={neg(d.dpp)} colorNegative />
                    </TD>
                    <TD align="right">
                      <Amount value={neg(d.ppn)} colorNegative />
                    </TD>
                    {input && (
                      <TD align="right">
                        <Amount value={neg(d.creditable_ppn)} colorNegative />
                      </TD>
                    )}
                  </TR>
                )
              })}
            </TBody>
          </Table>
        </div>
      )}
    </Card>
  )
}
