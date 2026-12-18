import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useT } from '@notulen/i18n'
import { Amount, Badge, Button, EmptyState, PageContent, PageHeading, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { PeriodName, VatFlow, VatStatusBadge } from '../../../../../components/TaxOutputs'
import { countIssues, periodList, periodOf, resultOf, resultTone, useVatPeriods, useWorksheet, type VatPeriodRow } from '../../../../../lib/vat'

export const Route = createFileRoute('/b/$businessId/tax/vat/')({ component: VatPeriodsPage })

function VatPeriodsPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const periods = useVatPeriods(businessId)
  const [months, setMonths] = useState(12)
  const current = periodOf(new Date())
  const rows = useMemo(() => periodList(periods.data ?? [], current, months), [periods.data, current, months])

  return (
    <>
      <TopBar title={t('nav.vat')} />
      <PageContent>
        <PageHeading title={t('vat.title')} subtitle={t('vat.subtitle')} />
        <VatFlow />
        <div className="overflow-hidden rounded-[10px] border border-border">
          {periods.isPending ? (
            <PageSpinner />
          ) : periods.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>{t('vat.col.period')}</TH>
                  <TH className="w-36">{t('vat.col.status')}</TH>
                  <TH align="right" className="w-40">
                    {t('vat.col.output')}
                  </TH>
                  <TH align="right" className="w-40">
                    {t('vat.col.input')}
                  </TH>
                  <TH align="right" className="w-44">
                    {t('vat.col.net')}
                  </TH>
                  <TH className="w-32">{t('vat.col.result')}</TH>
                  <TH className="w-32">{t('vat.col.issues')}</TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((r) => (
                  <PeriodRow key={r.period} businessId={businessId} period={r.period} stored={r.row} />
                ))}
              </TBody>
            </Table>
          )}
        </div>
        <Button variant="ghost" size="sm" className="self-start" label={t('vat.periods.showOlder')} onClick={() => setMonths((m) => m + 12)} />
      </PageContent>
    </>
  )
}

/** A reported period shows its stored totals; an open one is computed live. */
function PeriodRow({ businessId, period, stored }: { businessId: string; period: string; stored?: VatPeriodRow }) {
  const t = useT()
  const navigate = useNavigate()
  const reported = stored?.status === 'reported'
  const live = useWorksheet(businessId, period, !reported)
  const ws = live.data
  const output = reported ? stored.output_ppn : ws?.output.net_ppn
  const input = reported ? stored.input_ppn : ws?.input.net_ppn
  const net = reported ? stored.net_ppn : ws?.net_ppn
  const result = net !== undefined ? resultOf(net) : undefined
  const issues = ws ? countIssues(ws.issues) : undefined
  const pending = !reported && live.isPending
  return (
    <TR onClick={() => void navigate({ to: '/b/$businessId/tax/vat/$period', params: { businessId, period } })}>
      <TD>
        <PeriodName period={period} className="font-medium" />
        {stored?.number && <span className="block font-mono text-[12px] text-ink-faint">{stored.number}</span>}
      </TD>
      <TD>
        <VatStatusBadge status={stored?.status ?? 'open'} reopened={Boolean(stored?.reopened_at)} />
      </TD>
      <TD align="right">{pending ? <Dash /> : <Amount value={output} />}</TD>
      <TD align="right">{pending ? <Dash /> : <Amount value={input} />}</TD>
      <TD align="right">{pending ? <Dash /> : <Amount value={net} colorNegative className="font-medium" />}</TD>
      <TD>{result && !pending ? <Badge tone={resultTone[result]}>{t(`vat.result.${result}`)}</Badge> : <Dash />}</TD>
      <TD>
        {reported || !issues ? (
          <Dash />
        ) : issues.errors > 0 ? (
          <Badge tone="negative">{t('vat.issues.count', { n: issues.errors })}</Badge>
        ) : issues.warnings > 0 ? (
          <Badge tone="warning">{t('vat.issues.count', { n: issues.warnings })}</Badge>
        ) : (
          <span className="text-[13px] text-ink-faint">{t('vat.issues.none.short')}</span>
        )}
      </TD>
    </TR>
  )
}

const Dash = () => <span className="text-ink-faint">–</span>
