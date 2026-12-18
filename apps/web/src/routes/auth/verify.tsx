import { createFileRoute, Link } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useT } from '@notulen/i18n'
import { buttonClasses, PageSpinner } from '@notulen/ui'
import { AuthLayout, Notice } from '../../components/AuthLayout'
import { api } from '../../lib/api'
import { errorMessage } from '../../lib/errors'
import { qk } from '../../lib/queries'
import { consumeOnce } from '../../lib/tokens'

export const Route = createFileRoute('/auth/verify')({
  validateSearch: (s: Record<string, unknown>): { token: string } => ({ token: typeof s.token === 'string' ? s.token : '' }),
  component: Verify,
})

function Verify() {
  const t = useT()
  const qc = useQueryClient()
  const { token } = Route.useSearch()
  const [state, setState] = useState<'pending' | 'ok' | unknown>('pending')
  useEffect(() => {
    consumeOnce(`verify:${token}`, () => api.post('/auth/verify-email', { token }))
      .then(() => {
        setState('ok')
        void qc.invalidateQueries({ queryKey: qk.me })
      })
      .catch((e: unknown) => setState(e))
  }, [token, qc])
  return (
    <AuthLayout title={t('auth.verify.title')}>
      {state === 'pending' ? (
        <PageSpinner label={t('common.loading')} />
      ) : state === 'ok' ? (
        <>
          <Notice tone="success">{t('auth.verify.done')}</Notice>
          <Link to="/" className={buttonClasses({ fullWidth: true })}>
            {t('auth.continue')}
          </Link>
        </>
      ) : (
        <>
          <Notice tone="error">{errorMessage(state, t)}</Notice>
          <Link to="/" className={buttonClasses({ variant: 'secondary', fullWidth: true })}>
            {t('auth.continue')}
          </Link>
        </>
      )}
    </AuthLayout>
  )
}
