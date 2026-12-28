import { createFileRoute, Link, redirect, useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Button, Divider, TextField } from '@notulen/ui'
import { AuthLayout } from '../../components/AuthLayout'
import { BusinessFields, emptyBusiness, type NewBusiness } from '../../components/BusinessFields'
import { api, isApiError } from '../../lib/api'
import { errorMessage } from '../../lib/errors'
import { useSave } from '../../lib/mutation'
import { qk } from '../../lib/queries'
import { optionalMe, rememberBusiness } from '../../lib/session'
import { signUpSearch } from '../../lib/signUpSearch'

export const Route = createFileRoute('/auth/sign-up')({
  validateSearch: signUpSearch,
  beforeLoad: async ({ context }) => {
    if (await optionalMe(context.queryClient)) throw redirect({ to: '/' })
  },
  component: SignUp,
})

function SignUp() {
  const t = useT()
  const { locale } = useLocale()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { redirect: back, email: givenEmail, company: givenCompany } = Route.useSearch()
  const [name, setName] = useState('')
  const [email, setEmail] = useState(givenEmail ?? '')
  const [password, setPassword] = useState('')
  const [business, setBusiness] = useState<NewBusiness>({ ...emptyBusiness, name: givenCompany ?? '' })

  // The form has them now. Keep personal details out of the address bar and history.
  useEffect(() => {
    if (givenEmail || givenCompany) void navigate({ to: '/auth/sign-up', search: { redirect: back }, replace: true })
  }, [givenEmail, givenCompany, back, navigate])

  const save = useSave({
    mutationFn: () => api.post<{ business_id: string }>('/auth/sign-up', { name, email, password, locale, business }),
    failureTitle: 'error.title',
    quietCodes: ['email_taken'],
    onSuccess: async (r) => {
      rememberBusiness(r.business_id)
      await qc.invalidateQueries({ queryKey: qk.me })
      if (back) await navigate({ to: back })
      else await navigate({ to: '/b/$businessId', params: { businessId: r.business_id } })
    },
  })
  const e = save.fieldErrors
  const emailError = e.email ?? (isApiError(save.error) && save.error.code === 'email_taken' ? errorMessage(save.error, t) : undefined)

  return (
    <AuthLayout
      wide
      title={t('auth.signUp.title')}
      subtitle={t('auth.signUp.subtitle')}
      footer={
        <>
          {t('auth.signUp.haveAccount')}{' '}
          <Link to="/auth/sign-in" search={{ redirect: back }} className="font-medium text-ink hover:underline">
            {t('auth.signIn.link')}
          </Link>
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(ev) => {
          ev.preventDefault()
          save.mutate()
        }}
      >
        <TextField label={t('auth.name')} autoComplete="name" required value={name} onChange={(ev) => setName(ev.target.value)} error={e.name} autoFocus />
        <TextField label={t('auth.email')} type="email" autoComplete="email" required value={email} onChange={(ev) => setEmail(ev.target.value)} error={emailError} />
        <TextField
          label={t('auth.password')}
          type="password"
          autoComplete="new-password"
          required
          minLength={10}
          value={password}
          onChange={(ev) => setPassword(ev.target.value)}
          error={e.password}
          helper={t('auth.password.help')}
        />
        <Divider className="my-1" />
        <p className="text-[13px] text-ink-dim">{t('auth.signUp.businessIntro')}</p>
        <BusinessFields value={business} onChange={setBusiness} errors={e} prefix="business." />
        <Button type="submit" fullWidth loading={save.isPending} label={t('auth.signUp.submit')} />
        <p className="text-center text-[12px] text-ink-faint">{t('auth.signUp.free')}</p>
      </form>
    </AuthLayout>
  )
}
