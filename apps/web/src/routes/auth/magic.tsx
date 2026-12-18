import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useT } from '@notulen/i18n'
import { buttonClasses, PageSpinner } from '@notulen/ui'
import { AuthLayout, Notice } from '../../components/AuthLayout'
import { api } from '../../lib/api'
import { errorMessage } from '../../lib/errors'
import { qk } from '../../lib/queries'
import { consumeOnce } from '../../lib/tokens'

export const Route = createFileRoute('/auth/magic')({
  validateSearch: (s: Record<string, unknown>): { token: string } => ({ token: typeof s.token === 'string' ? s.token : '' }),
  component: Magic,
})

function Magic() {
  const t = useT()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { token } = Route.useSearch()
  const [error, setError] = useState<unknown>(null)
  useEffect(() => {
    consumeOnce(`magic:${token}`, () => api.post('/auth/magic-link/consume', { token }))
      .then(async () => {
        await qc.invalidateQueries({ queryKey: qk.me })
        await navigate({ to: '/', replace: true })
      })
      .catch(setError)
  }, [token, qc, navigate])
  return (
    <AuthLayout title={t('auth.magic.title')}>
      {error ? (
        <>
          <Notice tone="error">{errorMessage(error, t)}</Notice>
          <Link to="/auth/sign-in" className={buttonClasses({ variant: 'secondary', fullWidth: true })}>
            {t('auth.signIn.link')}
          </Link>
        </>
      ) : (
        <PageSpinner label={t('common.loading')} />
      )}
    </AuthLayout>
  )
}
