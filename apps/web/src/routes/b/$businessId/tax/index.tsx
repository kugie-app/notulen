import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Badge, Button, Checkbox, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR, Tabs } from '@notulen/ui'
import { TaxCalculator } from '../../../../components/TaxCalculator'
import { TaxDialog } from '../../../../components/TaxDialog'
import { TaxGroupDialog } from '../../../../components/TaxGroupDialog'
import { can } from '../../../../lib/grants'
import { useBusiness } from '../../../../lib/queries'
import { formatRate, useTaxes, useTaxGroups, type Tax, type TaxGroup } from '../../../../lib/tax'

type TaxTab = 'taxes' | 'groups' | 'calculator'
const TABS: TaxTab[] = ['taxes', 'groups', 'calculator']

export const Route = createFileRoute('/b/$businessId/tax/')({
  validateSearch: (s: Record<string, unknown>): { tab?: TaxTab } => ({
    tab: typeof s.tab === 'string' && (TABS as string[]).includes(s.tab) ? (s.tab as TaxTab) : undefined,
  }),
  component: TaxPage,
})

function TaxPage() {
  const { businessId } = Route.useParams()
  const tab = Route.useSearch().tab ?? 'taxes'
  const t = useT()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const [editingTax, setEditingTax] = useState<Tax | 'new' | null>(null)
  const [editingGroup, setEditingGroup] = useState<TaxGroup | 'new' | null>(null)

  const action =
    tab === 'taxes' && can(grants, 'tax', 'create') ? (
      <Button size="sm" label={t('tax.new')} onClick={() => setEditingTax('new')} />
    ) : tab === 'groups' && can(grants, 'tax', 'create') ? (
      <Button size="sm" label={t('tax.group.new')} onClick={() => setEditingGroup('new')} />
    ) : undefined

  return (
    <>
      <TopBar title={t('nav.tax')} actions={action} />
      <PageContent>
        <Tabs<TaxTab> value={tab} onChange={(v) => void navigate({ search: { tab: v === 'taxes' ? undefined : v } })} options={TABS.map((k) => ({ value: k, label: t(`tax.tab.${k}`) }))} />
        {tab === 'taxes' && <TaxList businessId={businessId} onOpen={can(grants, 'tax', 'edit') ? setEditingTax : undefined} />}
        {tab === 'groups' && <GroupList businessId={businessId} onOpen={can(grants, 'tax', 'edit') ? setEditingGroup : undefined} />}
        {tab === 'calculator' && <TaxCalculator businessId={businessId} />}
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
          <HubCard to="/b/$businessId/tax/vat" businessId={businessId} title={t('taxhub.vat.title')} body={t('taxhub.vat.body')} />
          <HubCard to="/b/$businessId/tax/pph" businessId={businessId} title={t('taxhub.pph.title')} body={t('taxhub.pph.body')} />
        </div>
      </PageContent>
      <TaxDialog businessId={businessId} open={editingTax !== null} onClose={() => setEditingTax(null)} tax={editingTax === 'new' ? null : editingTax} canDelete={can(grants, 'tax', 'delete')} />
      <TaxGroupDialog
        businessId={businessId}
        open={editingGroup !== null}
        onClose={() => setEditingGroup(null)}
        group={editingGroup === 'new' ? null : editingGroup}
        canDelete={can(grants, 'tax', 'delete')}
      />
    </>
  )
}

function HubCard({ to, businessId, title, body }: { to: '/b/$businessId/tax/vat' | '/b/$businessId/tax/pph'; businessId: string; title: string; body: string }) {
  const t = useT()
  return (
    <Link to={to} params={{ businessId }} className="group flex items-start justify-between gap-6 rounded-[10px] border border-border bg-surface px-5 py-4 hover:border-border-strong">
      <div className="flex flex-col gap-1">
        <p className="text-[14px] font-semibold text-ink">{title}</p>
        <p className="max-w-[560px] text-[13px] leading-5 text-ink-dim">{body}</p>
      </div>
      <span className="text-[13px] font-medium whitespace-nowrap text-ink-dim group-hover:text-ink">{t('taxhub.open')} →</span>
    </Link>
  )
}

function Period({ from, to }: { from: string | null; to: string | null }) {
  const t = useT()
  const { locale } = useLocale()
  if (!from && !to) return <span className="text-ink-faint">{t('tax.always')}</span>
  return (
    <>
      {from ? formatDate(from, locale, 'short') : '…'} – {to ? formatDate(to, locale, 'short') : t('tax.open')}
    </>
  )
}

function TaxList({ businessId, onOpen }: { businessId: string; onOpen?: (x: Tax) => void }) {
  const t = useT()
  const { locale } = useLocale()
  const [archived, setArchived] = useState(false)
  const { data, isPending, error } = useTaxes(businessId, archived)
  return (
    <div className="flex flex-col gap-3">
      <div className="flex justify-end">
        <Checkbox checked={archived} onChange={setArchived} label={t('tax.showArchived')} />
      </div>
      <div className="overflow-hidden rounded-[10px] border border-border">
        {isPending ? (
          <PageSpinner />
        ) : error ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : data.length === 0 ? (
          <EmptyState title={t('tax.empty')} />
        ) : (
          <Table>
            <THead>
              <tr>
                <TH className="w-36">{t('tax.code')}</TH>
                <TH>{t('tax.name')}</TH>
                <TH className="w-40">{t('tax.kind')}</TH>
                <TH align="right" className="w-24">
                  {t('tax.rate')}
                </TH>
                <TH className="w-32">{t('tax.withholding.short')}</TH>
                <TH className="w-56">{t('tax.effective')}</TH>
              </tr>
            </THead>
            <TBody>
              {data.map((x) => (
                <TR key={x.id} onClick={onOpen ? () => onOpen(x) : undefined} className={x.is_archived ? 'opacity-60' : undefined}>
                  <TD mono>{x.code}</TD>
                  <TD>
                    <span className="flex items-center gap-2">
                      {x.name}
                      {x.is_archived && <Badge tone="faint">{t('tax.archived')}</Badge>}
                    </span>
                    {x.pph_object_code && <span className="block text-[12px] text-ink-faint">{x.pph_object_code}</span>}
                  </TD>
                  <TD muted>{t(`tax.kind.${x.kind}`)}</TD>
                  <TD align="right" mono>
                    {formatRate(x.rate, locale)}
                    {x.kind === 'PPN' && x.other_base_num > 0 && x.other_base_den > 0 && x.other_base_num !== x.other_base_den && (
                      <span className="block text-[11px] text-ink-faint">
                        DPP {x.other_base_num}/{x.other_base_den}
                      </span>
                    )}
                  </TD>
                  <TD>{x.is_withholding ? <Badge tone="warning">{t('tax.withheld')}</Badge> : <span className="text-ink-faint">–</span>}</TD>
                  <TD muted className="text-[13px]">
                    <Period from={x.effective_from} to={x.effective_to} />
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        )}
      </div>
    </div>
  )
}

function GroupList({ businessId, onOpen }: { businessId: string; onOpen?: (g: TaxGroup) => void }) {
  const t = useT()
  const groups = useTaxGroups(businessId)
  const taxes = useTaxes(businessId, true)
  const byId = useMemo(() => new Map((taxes.data ?? []).map((x) => [x.id, x])), [taxes.data])
  return (
    <div className="overflow-hidden rounded-[10px] border border-border">
      {groups.isPending ? (
        <PageSpinner />
      ) : groups.error ? (
        <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
      ) : groups.data.length === 0 ? (
        <EmptyState title={t('tax.group.empty')} description={t('tax.group.empty.body')} />
      ) : (
        <Table>
          <THead>
            <tr>
              <TH className="w-44">{t('tax.code')}</TH>
              <TH>{t('tax.name')}</TH>
              <TH>{t('tax.group.taxes')}</TH>
            </tr>
          </THead>
          <TBody>
            {groups.data.map((g) => (
              <TR key={g.id} onClick={onOpen ? () => onOpen(g) : undefined} className={g.is_archived ? 'opacity-60' : undefined}>
                <TD mono>{g.code}</TD>
                <TD>
                  <span className="flex items-center gap-2">
                    {g.name}
                    {g.is_archived && <Badge tone="faint">{t('tax.archived')}</Badge>}
                  </span>
                </TD>
                <TD>
                  <span className="flex flex-wrap gap-1.5">
                    {g.tax_ids.map((id) => (
                      <Badge key={id} tone="neutral">
                        {byId.get(id)?.code ?? '…'}
                      </Badge>
                    ))}
                  </span>
                </TD>
              </TR>
            ))}
          </TBody>
        </Table>
      )}
    </div>
  )
}
