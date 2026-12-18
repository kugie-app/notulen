import { useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useLocale, useT } from '@notulen/i18n'
import { Badge, Breadcrumb, Button, EmptyState, PageContent, PageHeading, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { AssetCategoryDialog } from '../../../../components/AssetCategoryDialog'
import { AssetTabs } from '../../../../components/AssetTabs'
import { useAssetCategories, useFiscalGroups, type AssetCategory } from '../../../../lib/assets'
import { can } from '../../../../lib/grants'
import { accountName, useAccountOptions } from '../../../../lib/ledger'
import { useBusiness } from '../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/assets/categories')({ component: AssetCategoriesPage })

function AssetCategoriesPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const categories = useAssetCategories(businessId)
  const groups = useFiscalGroups(businessId)
  const accounts = useAccountOptions(businessId)
  const [editing, setEditing] = useState<AssetCategory | null>(null)
  const [open, setOpen] = useState(false)
  const canEdit = can(grants, 'assets', 'edit')
  const rows = categories.data ?? []
  const acct = (id: string | null) => {
    const r = id ? accounts.byId.get(id) : undefined
    return r ? `${r.code} ${accountName(r, locale)}` : t('assets.f.accountDefault')
  }
  const groupLabel = (key: string) => {
    const g = groups.data?.find((x) => x.key === key)
    return g ? (locale === 'en' ? g.label_en : g.label) : key
  }
  const openDialog = (c: AssetCategory | null) => {
    setEditing(c)
    setOpen(true)
  }

  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="a" to="/b/$businessId/assets" params={{ businessId }} className="hover:text-ink">
                {t('nav.assets')}
              </Link>,
              t('assets.tab.categories'),
            ]}
          />
        }
        actions={can(grants, 'assets', 'create') && <Button size="sm" label={t('assets.cat.new')} onClick={() => openDialog(null)} />}
      />
      <PageContent>
        <PageHeading title={t('nav.assets')} subtitle={t('assets.subtitle')} />
        <AssetTabs businessId={businessId} />
        <div className="overflow-x-auto rounded-[10px] border border-border">
          {categories.isPending ? (
            <PageSpinner />
          ) : categories.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('assets.cat.empty')} description={t('assets.cat.emptyBody')} />
          ) : (
            <Table className="min-w-[900px]">
              <THead>
                <tr>
                  <TH>{t('assets.cat.name')}</TH>
                  <TH className="w-44">{t('assets.f.method')}</TH>
                  <TH className="w-24">{t('assets.cat.col.life')}</TH>
                  <TH className="w-48">{t('assets.f.fiscalGroup')}</TH>
                  <TH>{t('assets.section.accounts')}</TH>
                  <TH align="right" className="w-24">
                    {t('assets.cat.col.assets')}
                  </TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((c) => (
                  <TR key={c.id} onClick={canEdit ? () => openDialog(c) : undefined} className={c.is_archived ? 'opacity-60' : undefined}>
                    <TD className="text-[13px]">
                      <span className="flex items-center gap-2 text-ink">
                        {c.name}
                        {c.is_archived && <Badge tone="faint">{t('assets.cat.archived')}</Badge>}
                      </span>
                    </TD>
                    <TD muted className="text-[13px]">
                      {t(`assets.method.${c.method}`)}
                    </TD>
                    <TD mono muted>
                      {c.method === 'none' ? '—' : t('assets.months', { n: c.useful_life_months })}
                    </TD>
                    <TD className="text-[13px]">
                      {groupLabel(c.fiscal_group)}
                      <span className="block text-[12px] text-ink-faint">{t(`assets.method.${c.fiscal_method}`)}</span>
                    </TD>
                    <TD className="text-[12px] text-ink-dim">
                      <span className="block truncate">{acct(c.asset_account_id)}</span>
                      {c.method !== 'none' && <span className="block truncate text-ink-faint">{`${acct(c.accumulated_account_id)} · ${acct(c.expense_account_id)}`}</span>}
                    </TD>
                    <TD align="right" mono muted>
                      {c.usage_count}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </div>
      </PageContent>
      <AssetCategoryDialog businessId={businessId} open={open} onClose={() => setOpen(false)} category={editing} canDelete={can(grants, 'assets', 'delete')} />
    </>
  )
}
