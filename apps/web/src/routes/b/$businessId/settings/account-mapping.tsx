import { createFileRoute } from '@tanstack/react-router'
import { useMemo } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Combobox, cx, EmptyState, PageHeading, PageSpinner } from '@notulen/ui'
import { SettingsPage, SettingsSection } from '../../../../components/Settings'
import { api, biz } from '../../../../lib/api'
import { can } from '../../../../lib/grants'
import { useAccountOptions } from '../../../../lib/ledger'
import { useSave } from '../../../../lib/mutation'
import { qk, useBusiness, useMappings } from '../../../../lib/queries'
import type { MappingKey, MappingsResponse } from '../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/settings/account-mapping')({ component: AccountMapping })

const GROUPS = ['bank', 'sales', 'purchases', 'inventory', 'tax', 'assets', 'equity', 'other'] as const
type Group = (typeof GROUPS)[number]

/** Which account each automatic posting uses (sales, VAT, inventory...). */
function AccountMapping() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const editable = can(useBusiness(businessId).data?.grants, 'ledger', 'edit')
  const { data, isPending } = useMappings(businessId)
  const { options, byId } = useAccountOptions(businessId)

  const save = useSave({
    mutationFn: (v: { key: string; account_id: string }) => api.put(biz(businessId, `/account-mappings/${v.key}`), { account_id: v.account_id }),
    optimistic: {
      queryKey: () => qk.mappings(businessId),
      update: (old, v) => {
        const o = old as MappingsResponse | undefined
        if (!o) return o
        const acct = byId.get(v.account_id)
        const rest = o.mappings.filter((m) => m.key !== v.key)
        return { ...o, mappings: [...rest, { key: v.key, account_id: v.account_id, used_at: null, code: acct?.code ?? '', name: acct?.name ?? '', name_en: acct?.name_en ?? '' }] }
      },
    },
    success: 'settings.saved',
  })

  const grouped = useMemo(() => {
    const out = new Map<Group, MappingKey[]>()
    for (const k of data?.keys ?? []) {
      const g = (GROUPS as readonly string[]).includes(k.Group) ? (k.Group as Group) : 'other'
      out.set(g, [...(out.get(g) ?? []), k])
    }
    return out
  }, [data])
  const byKey = new Map((data?.mappings ?? []).map((m) => [m.key, m]))

  return (
    <SettingsPage>
      <PageHeading title={t('settings.mapping')} subtitle={t('settings.mapping.subtitle')} />
      {isPending ? (
        <PageSpinner />
      ) : !data || data.keys.length === 0 ? (
        <EmptyState title={t('error.loadFailed')} />
      ) : (
        GROUPS.filter((g) => grouped.has(g)).map((g) => (
          <SettingsSection key={g} title={t(`mapping.group.${g}`)}>
            <div className="overflow-hidden rounded-[8px] border border-border">
              {grouped.get(g)!.map((k, i, xs) => {
                const m = byKey.get(k.Key)
                return (
                  <div key={k.Key} className={cx('flex items-center gap-4 px-4 py-2', i < xs.length - 1 && 'border-b border-border', !m && 'bg-warning-tint/40')}>
                    <div className="flex min-w-0 flex-1 flex-col">
                      <p className="text-[14px] text-ink">{locale === 'en' ? k.LabelEn : k.Label}</p>
                      <p className="text-[12px] text-ink-faint">
                        {m ? (m.used_at ? t('mapping.usedAt', { date: formatDate(m.used_at, locale) }) : t('mapping.unused')) : t('error.mapping_missing')}
                      </p>
                    </div>
                    <Combobox
                      className="w-[320px]"
                      compact
                      value={m?.account_id ?? null}
                      disabled={!editable}
                      placeholder={t('journal.pickAccount')}
                      options={options}
                      onChange={(id) => id && save.mutate({ key: k.Key, account_id: id })}
                    />
                  </div>
                )
              })}
            </div>
          </SettingsSection>
        ))
      )}
    </SettingsPage>
  )
}
