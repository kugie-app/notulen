import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import {
  Amount,
  Badge,
  Button,
  buttonClasses,
  Checkbox,
  DateInput,
  Dialog,
  EmptyState,
  fromCents,
  Input,
  PageContent,
  PageHeading,
  PageSpinner,
  Select,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TopBar,
  TR,
  Tabs,
  toCents,
  useToast,
} from '@notulen/ui'
import { DocLink, ExportErrorList, exportErrorGroups, usePeriodName } from '../../../../components/TaxOutputs'
import { api, biz } from '../../../../lib/api'
import { dateOnly } from '../../../../lib/dates'
import { errorMessage } from '../../../../lib/errors'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { useBusiness } from '../../../../lib/queries'
import { formatRate, TAX_KINDS } from '../../../../lib/tax'
import { downloadFile, isPeriod, periodOf, periodRange, recentPeriods, useWithholdings, vatKeys, type FieldErrorGroup, type PphFilter, type Withholding } from '../../../../lib/vat'

type PphTab = 'withheld' | 'prepaid'

interface PphSearch {
  tab?: PphTab
  month?: string
  kind?: string
  missing?: boolean
}

const PPH_KINDS = TAX_KINDS.filter((k) => k.startsWith('PPH'))

export const Route = createFileRoute('/b/$businessId/tax/pph')({
  validateSearch: (s: Record<string, unknown>): PphSearch => ({
    tab: s.tab === 'prepaid' ? 'prepaid' : undefined,
    month: isPeriod(s.month) ? s.month : undefined,
    kind: typeof s.kind === 'string' && (PPH_KINDS as string[]).includes(s.kind) ? s.kind : undefined,
    missing: s.missing === true || s.missing === '1' ? true : undefined,
  }),
  component: PphPage,
})

function PphPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const t = useT()
  const navigate = useNavigate({ from: Route.fullPath })
  const periodName = usePeriodName()
  const tab = search.tab ?? 'withheld'
  const current = periodOf(new Date())
  const month = search.month ?? current
  const filter: PphFilter = { month, kind: search.kind ?? '', missingSlip: tab === 'withheld' && Boolean(search.missing) }
  const list = useWithholdings(businessId, tab === 'withheld' ? 'withholdings' : 'prepaid', filter)
  const [bppuOpen, setBppuOpen] = useState(false)
  const set = (patch: Partial<PphSearch>) => void navigate({ search: (s) => ({ ...s, ...patch }), replace: true })

  const months = useMemo(() => recentPeriods(current, 24).map((p) => ({ value: p, label: periodName(p) })), [current, periodName])
  const kinds = [{ value: '', label: t('pph.kind.all') }, ...PPH_KINDS.map((k) => ({ value: k, label: t(`tax.kind.${k}`) }))]
  const range = periodRange(month)

  return (
    <>
      <TopBar
        title={t('nav.pph')}
        actions={
          <div className="flex gap-2">
            <Link to="/b/$businessId/reports/$reportKey" params={{ businessId, reportKey: 'pph-summary' }} search={{ from: range.from, to: range.to }} className={buttonClasses({ variant: 'secondary', size: 'sm' })}>
              {t('pph.action.summary')}
            </Link>
            <Button size="sm" label={t('pph.action.bppu')} onClick={() => setBppuOpen(true)} />
          </div>
        }
      />
      <PageContent>
        <PageHeading title={t('taxhub.pph.title')} subtitle={t(tab === 'withheld' ? 'pph.withheld.help' : 'pph.prepaid.help')} />
        <Tabs<PphTab>
          value={tab}
          onChange={(v) => set({ tab: v === 'withheld' ? undefined : v, missing: undefined })}
          options={[
            { value: 'withheld', label: t('pph.tab.withheld') },
            { value: 'prepaid', label: t('pph.tab.prepaid') },
          ]}
        />
        <div className="flex flex-wrap items-end gap-3">
          <Select className="w-48" label={t('pph.month')} value={month} options={months} onChange={(v) => set({ month: v === current ? undefined : v })} />
          <Select className="w-56" label={t('pph.kind')} value={search.kind ?? ''} options={kinds} onChange={(v) => set({ kind: v || undefined })} />
          {tab === 'withheld' && (
            <div className="pb-2.5">
              <Checkbox checked={Boolean(search.missing)} onChange={(v) => set({ missing: v || undefined })} label={t('pph.missingSlip')} />
            </div>
          )}
        </div>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {list.isPending ? (
            <PageSpinner />
          ) : list.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : list.data.length === 0 ? (
            <EmptyState title={t(tab === 'withheld' ? 'pph.empty' : 'pph.prepaid.empty')} />
          ) : (
            <WithholdingTable businessId={businessId} rows={list.data} filter={filter} editable={tab === 'withheld'} />
          )}
        </div>
      </PageContent>
      <BppuDialog businessId={businessId} month={month} open={bppuOpen} onClose={() => setBppuOpen(false)} />
    </>
  )
}

interface SlipVars {
  row: Withholding
  slip_number: string
  slip_date: string
}

function WithholdingTable({ businessId, rows, filter, editable }: { businessId: string; rows: Withholding[]; filter: PphFilter; editable: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const [editing, setEditing] = useState<string | null>(null)
  const queryKey = vatKeys.withholdings(businessId, 'withholdings', filter)
  const save = useSave<SlipVars, unknown>({
    mutationFn: ({ row, slip_number, slip_date }) =>
      row.source_type === 'expense'
        ? api.put(biz(businessId, `/expense-withholdings/${row.id}/slip`), { slip_number, slip_date })
        : api.put(biz(businessId, `/purchase-withholdings/${row.id}`), { slip_number, slip_date }),
    optimistic: {
      queryKey: () => queryKey,
      update: (old, v) => (old as Withholding[] | undefined)?.map((w) => (w.id === v.row.id ? { ...w, slip_number: v.slip_number, slip_date: v.slip_date || null } : w)),
    },
    invalidate: () => [vatKeys.pph(businessId)],
    success: 'pph.slip.saved',
    onSuccess: () => setEditing(null),
  })
  const canEditRow = (w: Withholding) => editable && (w.source_type === 'expense' ? can(grants, 'expenses', 'edit') : w.source_type === 'purchase_bill' && can(grants, 'purchases', 'edit'))
  const total = fromCents(rows.reduce((s, w) => s + (toCents(w.amount) ?? 0n), 0n))
  const missing = rows.filter((w) => !w.slip_number).length

  return (
    <div className="overflow-x-auto">
      <Table>
        <THead>
          <tr>
            <TH className="w-24">{t('pph.col.date')}</TH>
            <TH>{t('pph.col.document')}</TH>
            <TH>{t('pph.col.contact')}</TH>
            <TH>{t('pph.col.kind')}</TH>
            <TH align="right">{t('pph.col.base')}</TH>
            <TH align="right" className="w-20">
              {t('pph.col.rate')}
            </TH>
            <TH align="right">{t('pph.col.amount')}</TH>
            <TH className="w-[300px]">{t('pph.col.slip')}</TH>
          </tr>
        </THead>
        <TBody>
          {rows.map((w) => (
            <TR key={w.id}>
              <TD muted className="text-[13px] whitespace-nowrap">
                {formatDate(w.date, locale, 'short')}
              </TD>
              <TD>
                <DocLink businessId={businessId} path={w.path} className="font-mono text-[13px]">
                  {w.document_number}
                </DocLink>
                <span className="block text-[12px] text-ink-faint">
                  {t(`pph.source.${w.source_type}`)}
                  {w.reference && w.reference !== w.document_number ? ` · ${w.reference}` : ''}
                </span>
              </TD>
              <TD>
                {w.contact_name || '–'}
                {w.contact_tin && <span className="block font-mono text-[12px] text-ink-faint">{w.contact_tin}</span>}
              </TD>
              <TD>
                {t(kindKey(w.kind))}
                {w.object_code && (
                  <span className="block max-w-[220px] truncate text-[12px] text-ink-faint" title={w.object_name}>
                    {w.object_code} {w.object_name}
                  </span>
                )}
              </TD>
              <TD align="right">
                <Amount value={w.base} />
              </TD>
              <TD align="right" mono muted>
                {formatRate(w.rate, locale)}
              </TD>
              <TD align="right">
                <Amount value={w.amount} className="font-medium" />
              </TD>
              <TD>
                {editing === w.id ? (
                  <SlipEditor row={w} saving={save.isPending} error={save.fieldErrors.slip_number ?? save.fieldErrors.slip_date} onCancel={() => setEditing(null)} onSave={(n, d) => save.mutate({ row: w, slip_number: n, slip_date: d })} />
                ) : (
                  <span className="flex items-center gap-2">
                    {w.slip_number ? (
                      <span className="flex flex-col">
                        <span className="font-mono text-[13px]">{w.slip_number}</span>
                        {w.slip_date && <span className="text-[12px] text-ink-faint">{formatDate(w.slip_date, locale, 'medium')}</span>}
                      </span>
                    ) : (
                      <Badge tone="warning">{t('pph.slip.none')}</Badge>
                    )}
                    {canEditRow(w) && (
                      <button type="button" onClick={() => setEditing(w.id)} className="ml-auto text-[13px] font-medium text-ink-dim hover:text-ink">
                        {w.slip_number ? t('common.edit') : t('pph.slip.add')}
                      </button>
                    )}
                  </span>
                )}
              </TD>
            </TR>
          ))}
          <TR className="bg-canvas/40">
            <TD className="font-medium">{t('pph.total')}</TD>
            <TD />
            <TD />
            <TD />
            <TD />
            <TD />
            <TD align="right">
              <Amount value={total} className="font-semibold" />
            </TD>
            <TD muted className="text-[12px]">
              {editable && missing > 0 ? t('pph.missingCount', { n: missing }) : ''}
            </TD>
          </TR>
        </TBody>
      </Table>
    </div>
  )
}

function kindKey(kind: string) {
  return (PPH_KINDS as string[]).includes(kind) ? (`tax.kind.${kind as (typeof PPH_KINDS)[number]}` as const) : ('pph.title' as const)
}

function SlipEditor({ row, saving, error, onSave, onCancel }: { row: Withholding; saving: boolean; error?: string; onSave: (number: string, date: string) => void; onCancel: () => void }) {
  const t = useT()
  const [num, setNum] = useState(row.slip_number)
  const [date, setDate] = useState(dateOnly(row.slip_date) || dateOnly(row.date))
  return (
    <form
      className="flex flex-col gap-1.5 py-1.5"
      onSubmit={(e) => {
        e.preventDefault()
        onSave(num.trim(), date)
      }}
    >
      <div className="flex gap-1.5">
        <Input aria-label={t('pph.slip.number')} placeholder={t('pph.slip.number')} value={num} onChange={(e) => setNum(e.target.value)} autoFocus className="font-mono text-[13px]" invalid={Boolean(error)} />
        <DateInput aria-label={t('pph.slip.date')} value={date} onChange={setDate} className="w-36 shrink-0" />
      </div>
      {error && <p className="text-[12px] text-negative">{error}</p>}
      <div className="flex gap-1.5">
        <Button type="submit" size="sm" label={t('common.save')} loading={saving} />
        <Button size="sm" variant="ghost" label={t('common.cancel')} onClick={onCancel} />
      </div>
    </form>
  )
}

/** BPPU XML for the month; a 422 lists the rejected withholdings per document. */
function BppuDialog({ businessId, month, open, onClose }: { businessId: string; month: string; open: boolean; onClose: () => void }) {
  const t = useT()
  const toast = useToast()
  const periodName = usePeriodName()
  const [busy, setBusy] = useState(false)
  const [groups, setGroups] = useState<FieldErrorGroup[] | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const close = () => {
    setGroups(null)
    setFailure(null)
    onClose()
  }
  const run = async () => {
    setBusy(true)
    setGroups(null)
    setFailure(null)
    try {
      const name = await downloadFile(biz(businessId, '/pph/bppu.xml'), { month }, () => `bppu_${month}.xml`)
      toast.show({ tone: 'success', title: t('pph.bppu.done', { name }) })
      close()
    } catch (e) {
      const g = exportErrorGroups(e)
      if (g) setGroups(g)
      else setFailure(errorMessage(e, t))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={open}
      onClose={close}
      size={groups ? 'lg' : 'md'}
      title={`${t('pph.action.bppu')} · ${periodName(month)}`}
      description={t('pph.bppu.help')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={close} />
          <Button label={t('vat.export.submit')} loading={busy} onClick={() => void run()} />
        </>
      }
    >
      {groups && (
        <div className="flex flex-col gap-3">
          <div className="flex flex-col gap-1 rounded-[10px] bg-negative-tint px-4 py-3">
            <p className="text-[14px] font-medium text-negative">{t('pph.bppu.errors.title')}</p>
            <p className="text-[13px] leading-[18px] text-ink-dim">{t('pph.bppu.errors.body')}</p>
          </div>
          <ExportErrorList groups={groups} />
        </div>
      )}
      {failure && <p className="text-[13px] text-negative">{failure}</p>}
    </Dialog>
  )
}
