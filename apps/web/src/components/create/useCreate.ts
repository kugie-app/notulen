import { useQueryClient } from '@tanstack/react-query'
import { useT } from '@notulen/i18n'
import type { ComboboxCreate } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { cacheRow } from '../../lib/created'
import { can } from '../../lib/grants'
import { invKeys, type ItemCategory, type Unit } from '../../lib/inventory'
import { useSave } from '../../lib/mutation'
import { useBusiness } from '../../lib/queries'

type Maker = (pick: (id: string) => void) => ComboboxCreate | undefined

/** "Create unit" in a unit picker: a name is all it needs, so it saves right away. */
export function useCreateUnit(businessId: string): Maker {
  const t = useT()
  const qc = useQueryClient()
  const allowed = can(useBusiness(businessId).data?.grants, 'inventory', 'create')
  const save = useSave({
    mutationFn: (v: { name: string; pick: (id: string) => void }, ctx) => api.post<Unit>(biz(businessId, '/units'), { code: v.name, name: v.name }, ctx),
    invalidate: () => [invKeys.all(businessId)],
    success: 'create.unit.saved',
    inlineFieldErrors: false,
    onSuccess: (u, v) => {
      cacheRow(qc, invKeys.units(businessId), u)
      v.pick(u.id)
    },
  })
  return (pick) => (allowed ? { label: (q) => (q ? t('create.unit.named', { name: q }) : ''), onCreate: (name) => save.mutate({ name, pick }) } : undefined)
}

/** "Create category" in an item category picker. */
export function useCreateCategory(businessId: string): Maker {
  const t = useT()
  const qc = useQueryClient()
  const allowed = can(useBusiness(businessId).data?.grants, 'inventory', 'create')
  const save = useSave({
    mutationFn: (v: { name: string; pick: (id: string) => void }, ctx) => api.post<ItemCategory>(biz(businessId, '/item-categories'), { name: v.name }, ctx),
    invalidate: () => [invKeys.all(businessId)],
    success: 'create.category.saved',
    inlineFieldErrors: false,
    onSuccess: (c, v) => {
      cacheRow(qc, invKeys.categories(businessId), c)
      v.pick(c.id)
    },
  })
  return (pick) => (allowed ? { label: (q) => (q ? t('create.category.named', { name: q }) : ''), onCreate: (name) => save.mutate({ name, pick }) } : undefined)
}
