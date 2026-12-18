import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, TextField } from '@notulen/ui'
import { AuthLayout, Notice } from '../../components/AuthLayout'
import { api, isApiError } from '../../lib/api'
import { errorMessage } from '../../lib/errors'
import { useSave } from '../../lib/mutation'
import { qk } from '../../lib/queries'

export const Route = createFileRoute('/auth/reset')({
  validateSearch: (s: Record<string, unknown>): { token: string } => ({ token: typeof s.token === 'string' ? s.token : '' }),
  component: Reset,
})

function Reset() {
  const t = useT()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { token } = Route.useSearch()
  const [password, setPassword] = useState('')
  const save = useSave({
    mutationFn: () => api.post('/auth/reset-password', { token, password }),
    failureTitle: 'error.title',
    quietCodes: ['invalid_token'],
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: qk.me })
      await navigate({ to: '/', replace: true })
    },
  })
  const badToken = isApiError(save.error) && save.error.code === 'invalid_token'
  return (
    <AuthLayout title={t('auth.reset.title')} subtitle={t('auth.reset.subtitle')}>
      {badToken ? (
        <>
          <Notice tone="error">{errorMessage(save.error, t)}</Notice>
          <Link to="/auth/forgot" className="text-[13px] font-medium text-ink hover:underline">
            {t('auth.reset.again')}
          </Link>
        </>
      ) : (
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate()
          }}
        >
          <TextField
            label={t('auth.reset.new')}
            type="password"
            autoComplete="new-password"
            required
            minLength={10}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            error={save.fieldErrors.password}
            helper={t('auth.password.help')}
            autoFocus
          />
          <Button type="submit" fullWidth loading={save.isPending} label={t('auth.reset.submit')} />
        </form>
      )}
    </AuthLayout>
  )
}
