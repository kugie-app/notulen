import { createFileRoute, redirect, useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Button } from '@notulen/ui'
import { AuthLayout } from '../components/AuthLayout'
import { BusinessFields, emptyBusiness, type NewBusiness } from '../components/BusinessFields'
import { api } from '../lib/api'
import { useSave } from '../lib/mutation'
import { qk } from '../lib/queries'
import { lastBusiness, requireMe } from '../lib/session'

export const Route = createFileRoute('/')({
  beforeLoad: async ({ context, location }) => {
    const me = await requireMe(context.queryClient, location.href)
    const id = lastBusiness(me)
    if (id) throw redirect({ to: '/b/$businessId', params: { businessId: id } })
  },
  component: CreateFirstBusiness,
})

/** Shown only to a user with no business yet (e.g. after leaving their last one). */
function CreateFirstBusiness() {
  const t = useT()
  const { locale } = useLocale()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [b, setB] = useState<NewBusiness>(emptyBusiness)
  const save = useSave({
    mutationFn: (v: NewBusiness, ctx) => api.post<{ id: string }>('/businesses', { ...v, locale }, ctx),
    invalidate: () => [qk.me],
    onSuccess: (r) => {
      void qc.invalidateQueries({ queryKey: qk.me })
      void navigate({ to: '/b/$businessId', params: { businessId: r.id } })
    },
  })
  return (
    <AuthLayout title={t('business.create.title')} subtitle={t('business.create.subtitle')}>
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate(b)
        }}
      >
        <BusinessFields value={b} onChange={setB} errors={save.fieldErrors} />
        <Button type="submit" fullWidth loading={save.isPending} label={t('business.create.submit')} />
      </form>
    </AuthLayout>
  )
}
