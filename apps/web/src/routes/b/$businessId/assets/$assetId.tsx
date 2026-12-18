import { Fragment, useMemo, useState, type ReactNode } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Breadcrumb, Button, buttonClasses, Card, cx, DateInput, Dialog, EmptyState, PageContent, PageHeading, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { AssetDisposeDialog } from '../../../../components/AssetDisposeDialog'
import { AssetStatusBadge } from '../../../../components/AssetTabs'
import { api, biz } from '../../../../lib/api'
import { assetKeys, fiscalYearLabel, mergeSchedules, uiModeOf, useAsset, useAssetCategories, useAssetSchedule, useFiscalGroups, type Asset } from '../../../../lib/assets'
import { useContactOptions } from '../../../../lib/contacts'
import { can } from '../../../../lib/grants'
import { accountName, useAccountOptions } from '../../../../lib/ledger'
import { useSave } from '../../../../lib/mutation'
import { useBusiness } from '../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/assets/$assetId')({ component: AssetPage })

type Open = null | 'dispose' | 'undo' | 'reset' | 'delete'

function AssetPage() {
  const { businessId, assetId } = Route.useParams()
  const t = useT()
  const asset = useAsset(businessId, assetId)
  const grants = useBusiness(businessId).data?.grants
  const [open, setOpen] = useState<Open>(null)
  const a = asset.data
  const canEdit = can(grants, 'assets', 'edit')
  const disposed = a?.status === 'disposed'

  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="a" to="/b/$businessId/assets" params={{ businessId }} className="hover:text-ink">
                {t('nav.assets')}
              </Link>,
              a ? `${a.number} ${a.name}` : '…',
            ]}
          />
        }
        actions={
          a && (
            <div className="flex flex-wrap justify-end gap-2">
              {canEdit && !disposed && (
                <Button variant="ghost" size="sm" label={t('assets.action.reset')} onClick={() => setOpen('reset')} />
              )}
              {can(grants, 'assets', 'delete') && <Button variant="ghost" size="sm" className="!text-negative" label={t('assets.action.delete')} onClick={() => setOpen('delete')} />}
              {canEdit && (disposed ? <Button variant="secondary" size="sm" label={t('assets.action.undoDispose')} onClick={() => setOpen('undo')} /> : <Button variant="secondary" size="sm" label={t('assets.action.dispose')} onClick={() => setOpen('dispose')} />)}
              {canEdit && !disposed && (
                <Link to="/b/$businessId/assets/$assetId/edit" params={{ businessId, assetId }} className={buttonClasses({ size: 'sm' })}>
                  {t('common.edit')}
                </Link>
              )}
            </div>
          )
        }
      />
      <PageContent>
        {asset.isPending ? (
          <PageSpinner />
        ) : asset.error || !a ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : (
          <>
            <PageHeading
              title={
                <span className="flex items-center gap-3">
                  {a.name}
                  <AssetStatusBadge status={a.status} />
                </span>
              }
              subtitle={a.number}
              actions={
                <div className="flex flex-col items-end">
                  <p className="text-[12px] text-ink-faint">{t('assets.col.bookValue')}</p>
                  <Amount value={a.book_value} className="text-[20px] font-semibold" />
                </div>
              }
            />
            <Figures businessId={businessId} asset={a} />
            <Schedule businessId={businessId} assetId={assetId} />
            <AssetDisposeDialog businessId={businessId} asset={a} open={open === 'dispose'} onClose={() => setOpen(null)} />
            <UndoDialog businessId={businessId} asset={a} open={open === 'undo'} onClose={() => setOpen(null)} />
            <ResetDialog businessId={businessId} asset={a} open={open === 'reset'} onClose={() => setOpen(null)} />
            <DeleteDialog businessId={businessId} asset={a} open={open === 'delete'} onClose={() => setOpen(null)} />
          </>
        )}
      </PageContent>
    </>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <dt className="text-[12px] text-ink-faint">{label}</dt>
      <dd className="text-[14px] text-ink">{children}</dd>
    </div>
  )
}

function Figures({ businessId, asset: a }: { businessId: string; asset: Asset }) {
  const t = useT()
  const { locale } = useLocale()
  const categories = useAssetCategories(businessId)
  const groups = useFiscalGroups(businessId)
  const accounts = useAccountOptions(businessId)
  const contacts = useContactOptions(businessId, 'all', Boolean(a.contact_id || a.disposal_contact_id))
  const category = categories.data?.find((c) => c.id === a.category_id)
  const group = groups.data?.find((g) => g.key === a.fiscal_group)
  const acct = (id: string | null) => {
    const r = id ? accounts.byId.get(id) : undefined
    return r ? `${r.code} ${accountName(r, locale)}` : '—'
  }
  const life = (m: DepLife) => (m.method === 'none' ? t('assets.method.none') : `${t(`assets.method.${m.method}`)} · ${t('assets.months', { n: m.months })}`)
  const mode = uiModeOf(a)

  return (
    <Card padded>
      <dl className="grid grid-cols-2 gap-x-6 gap-y-4 pt-5 lg:grid-cols-4">
        <Fact label={t('assets.col.cost')}>
          <Amount value={a.cost} />
        </Fact>
        <Fact label={t('assets.detail.residual')}>
          <Amount value={a.residual_value} />
        </Fact>
        <Fact label={t('assets.col.accumulated')}>
          <Amount value={a.accumulated_depreciation} />
        </Fact>
        <Fact label={t('assets.col.bookValue')}>
          <Amount value={a.book_value} />
        </Fact>
        <Fact label={t('assets.col.category')}>{category?.name ?? t('assets.noCategory')}</Fact>
        <Fact label={t('assets.col.acquired')}>
          {formatDate(a.acquisition_date, locale)}
          {a.contact_id && <span className="block text-[12px] text-ink-faint">{contacts.byId.get(a.contact_id)?.name}</span>}
        </Fact>
        <Fact label={t('assets.detail.life')}>{life({ method: a.method, months: a.useful_life_months })}</Fact>
        <Fact label={t('assets.detail.fiscal')}>
          {group ? (locale === 'en' ? group.label_en : group.label) : a.fiscal_group}
          <span className="block text-[12px] text-ink-faint">{t(`assets.method.${a.fiscal_method}`)}</span>
        </Fact>
        <Fact label={t('assets.f.assetAccount')}>{acct(a.asset_account_id)}</Fact>
        <Fact label={t('assets.f.accumAccount')}>{acct(a.accumulated_account_id)}</Fact>
        <Fact label={t('assets.f.expenseAccount')}>{acct(a.expense_account_id)}</Fact>
        <Fact label={t('assets.detail.acquisition')}>
          {t(`assets.mode.${mode}`)}
          {mode !== 'paid' && <span className="block text-[12px] text-ink-faint">{acct(a.credit_account_id)}</span>}
        </Fact>
        {(a.location || Number(a.quantity) !== 1) && (
          <Fact label={t('assets.detail.location')}>
            {a.location || '—'}
            {Number(a.quantity) !== 1 && <span className="block text-[12px] text-ink-faint">{`${t('assets.f.quantity')}: ${a.quantity}`}</span>}
          </Fact>
        )}
        {a.disposal_date && (
          <>
            <Fact label={t(`assets.dispose.type.${a.disposal_type ?? 'write_off'}`)}>{formatDate(a.disposal_date, locale)}</Fact>
            <Fact label={t('assets.detail.proceeds')}>
              <Amount value={a.disposal_proceeds} />
              {a.disposal_contact_id && <span className="block text-[12px] text-ink-faint">{contacts.byId.get(a.disposal_contact_id)?.name}</span>}
            </Fact>
            <Fact label={t('assets.detail.gainLoss')}>
              <Amount value={a.disposal_gain_loss} colorNegative />
            </Fact>
          </>
        )}
      </dl>
      {a.description && <p className="border-t border-border pt-3 text-[13px] whitespace-pre-line text-ink-dim">{a.description}</p>}
    </Card>
  )
}

interface DepLife {
  method: Asset['method']
  months: number
}

function Schedule({ businessId, assetId }: { businessId: string; assetId: string }) {
  const t = useT()
  const { locale } = useLocale()
  const schedule = useAssetSchedule(businessId, assetId)
  const rows = useMemo(() => (schedule.data ? mergeSchedules(schedule.data) : []), [schedule.data])
  const fys = schedule.data?.fiscal_year_start ?? 1
  const money = (v: string | undefined) => (v === undefined ? '' : <Amount value={v} symbol={false} />)
  const sub = 'text-[11px] font-normal text-ink-faint'

  return (
    <section className="flex flex-col gap-3">
      <div>
        <h2 className="text-[15px] font-semibold text-ink">{t('assets.schedule.title')}</h2>
        <p className="text-[13px] text-ink-faint">{t('assets.schedule.subtitle')}</p>
      </div>
      <div className="overflow-x-auto rounded-[10px] border border-border">
        {schedule.isPending ? (
          <PageSpinner />
        ) : schedule.error ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : rows.length === 0 ? (
          <EmptyState title={t('assets.schedule.empty')} />
        ) : (
          <Table className="min-w-[960px]">
            <THead>
              <tr>
                <TH className="w-32" rowSpan={2}>
                  {t('assets.schedule.month')}
                </TH>
                <TH colSpan={3} align="center" className="border-l border-border">
                  {t('assets.schedule.commercial')}
                </TH>
                <TH colSpan={3} align="center" className="border-l border-border">
                  {t('assets.schedule.fiscal')}
                </TH>
              </tr>
              <tr>
                {[0, 1].map((i) => (
                  <Fragment key={i}>
                    <TH align="right" className={cx('border-l border-border', sub)}>
                      {t('assets.schedule.amount')}
                    </TH>
                    <TH align="right" className={sub}>
                      {t('assets.schedule.accumulated')}
                    </TH>
                    <TH align="right" className={sub}>
                      {t('assets.schedule.bookValue')}
                    </TH>
                  </Fragment>
                ))}
              </tr>
            </THead>
            <TBody>
              {rows.map((r, i) => {
                const newYear = i === 0 || rows[i - 1]!.fiscalYear !== r.fiscalYear
                const c = r.commercial
                const f = r.fiscal
                return (
                  <Fragment key={r.month}>
                    {newYear && (
                      <TR className="bg-canvas">
                        <TD colSpan={7} className="py-1.5 text-[12px] font-medium text-ink-dim">
                          {t('assets.schedule.fiscalYear', { year: fiscalYearLabel(r.fiscalYear, fys) })}
                        </TD>
                      </TR>
                    )}
                    <TR className={cx(r.fiscalYear % 2 === 1 && 'bg-canvas/40')}>
                      <TD className="text-[13px]">
                        <span className="flex items-center gap-2">
                          {formatDate(`${r.month}-01`, locale, 'monthYear')}
                          {c?.posted && (
                            <span className="rounded-[4px] bg-positive-tint px-1.5 text-[11px] font-medium text-positive" title={t('assets.schedule.posted')}>
                              {t('assets.schedule.posted')}
                            </span>
                          )}
                        </span>
                      </TD>
                      <TD align="right" mono className="border-l border-border">
                        {money(c?.amount)}
                      </TD>
                      <TD align="right" mono muted>
                        {money(c?.accumulated)}
                      </TD>
                      <TD align="right" mono>
                        {money(c?.book_value)}
                      </TD>
                      <TD align="right" mono className="border-l border-border">
                        {money(f?.amount)}
                      </TD>
                      <TD align="right" mono muted>
                        {money(f?.accumulated)}
                      </TD>
                      <TD align="right" mono>
                        {money(f?.book_value)}
                      </TD>
                    </TR>
                  </Fragment>
                )
              })}
            </TBody>
          </Table>
        )}
      </div>
    </section>
  )
}

interface ActionDialogProps {
  businessId: string
  asset: Asset
  open: boolean
  onClose: () => void
}

function UndoDialog({ businessId, asset, open, onClose }: ActionDialogProps) {
  const t = useT()
  const undo = useSave({
    mutationFn: (_: void, ctx) => api.post<Asset>(biz(businessId, `/assets/${asset.id}/undo-disposal`), undefined, ctx),
    invalidate: () => [assetKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'assets.undo.done',
    onSuccess: onClose,
  })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t('assets.undo.title')}
      description={t('assets.undo.body')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('assets.action.undoDispose')} loading={undo.isPending} onClick={() => undo.mutate()} />
        </>
      }
    />
  )
}

function ResetDialog({ businessId, asset, open, onClose }: ActionDialogProps) {
  const t = useT()
  const [after, setAfter] = useState('')
  const reset = useSave({
    mutationFn: (v: { after?: string }, ctx) => api.post<{ reversed: number }>(biz(businessId, `/assets/${asset.id}/reset-depreciation`), v, ctx),
    invalidate: () => [assetKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: (r) => t('assets.reset.done', { count: r.reversed }),
    onSuccess: () => {
      setAfter('')
      onClose()
    },
  })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t('assets.reset.title')}
      description={t('assets.reset.body')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button variant="danger" label={t('assets.reset.submit')} loading={reset.isPending} onClick={() => reset.mutate(after ? { after } : {})} />
        </>
      }
    >
      <DateInput label={t('assets.reset.after')} helper={t('assets.reset.after.help')} value={after} onChange={setAfter} error={reset.fieldErrors.after} />
    </Dialog>
  )
}

function DeleteDialog({ businessId, asset, open, onClose }: ActionDialogProps) {
  const t = useT()
  const navigate = useNavigate()
  const remove = useSave({
    mutationFn: () => api.delete(biz(businessId, `/assets/${asset.id}`)),
    invalidate: () => [assetKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'assets.deleted',
    onSuccess: () => void navigate({ to: '/b/$businessId/assets', params: { businessId } }),
  })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t('assets.delete.title')}
      description={t('assets.delete.body')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button variant="danger" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate()} />
        </>
      }
    />
  )
}
