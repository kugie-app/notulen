import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useT } from '@notulen/i18n'
import { Button, buttonClasses, PageSpinner } from '@notulen/ui'
import { AuthLayout, Notice } from '../components/AuthLayout'
import { api, isApiError } from '../lib/api'
import { errorMessage } from '../lib/errors'
import { useSave } from '../lib/mutation'
import { qk } from '../lib/queries'
import { rememberBusiness } from '../lib/session'
import type { InvitePreview } from '../lib/types'

export const Route = createFileRoute('/invite')({
  validateSearch: (s: Record<string, unknown>): { token: string } => ({ token: typeof s.token === 'string' ? s.token : '' }),
  component: Invite,
})

function Invite() {
  const t = useT()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { token } = Route.useSearch()
  const here = `/invite?token=${encodeURIComponent(token)}`
  const preview = useQuery({
    queryKey: ['invite', token],
    queryFn: () => api.get<InvitePreview>('/public/invites/preview', { token }),
    retry: false,
  })
  const accept = useSave({
    mutationFn: (_: void, ctx) => api.post<{ business_id: string }>('/invites/accept', { token }, ctx),
    failureTitle: 'error.title',
    onSuccess: async (r) => {
      rememberBusiness(r.business_id)
      await qc.invalidateQueries({ queryKey: qk.me })
      await navigate({ to: '/b/$businessId', params: { businessId: r.business_id } })
    },
  })

  if (preview.isPending) {
    return (
      <AuthLayout title={t('invite.title')}>
        <PageSpinner label={t('common.loading')} />
      </AuthLayout>
    )
  }
  if (isApiError(preview.error) && preview.error.status === 401) {
    return (
      <AuthLayout title={t('invite.title')} subtitle={t('invite.signInFirst')}>
        <Link to="/auth/sign-in" search={{ redirect: here }} className={buttonClasses({ fullWidth: true })}>
          {t('auth.signIn.link')}
        </Link>
        <Link to="/auth/sign-up" search={{ redirect: here }} className={buttonClasses({ variant: 'secondary', fullWidth: true })}>
          {t('auth.signUp.link')}
        </Link>
      </AuthLayout>
    )
  }
  if (preview.error || !preview.data) {
    return (
      <AuthLayout title={t('invite.title')}>
        <Notice tone="error">{isApiError(preview.error) && preview.error.status === 404 ? t('invite.invalid') : errorMessage(preview.error, t)}</Notice>
        <Link to="/" className={buttonClasses({ variant: 'secondary', fullWidth: true })}>
          {t('auth.continue')}
        </Link>
      </AuthLayout>
    )
  }
  const inv = preview.data
  return (
    <AuthLayout title={t('invite.title')} subtitle={t('invite.body', { business: inv.business_name, role: t(`role.${inv.role}`) })}>
      <p className="text-[13px] text-ink-dim">{t('invite.sentTo', { email: inv.email })}</p>
      <Button fullWidth loading={accept.isPending} label={t('invite.accept')} onClick={() => accept.mutate()} />
    </AuthLayout>
  )
}
