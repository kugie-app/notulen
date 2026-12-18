import { createFileRoute, Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, TextField } from '@notulen/ui'
import { AuthLayout, Notice } from '../../components/AuthLayout'
import { api } from '../../lib/api'
import { useSave } from '../../lib/mutation'

export const Route = createFileRoute('/auth/forgot')({ component: Forgot })

function Forgot() {
  const t = useT()
  const [email, setEmail] = useState('')
  const send = useSave({ mutationFn: () => api.post('/auth/forgot-password', { email }) , failureTitle: 'error.title' })
  return (
    <AuthLayout
      title={t('auth.forgot.title')}
      subtitle={t('auth.forgot.subtitle')}
      footer={
        <Link to="/auth/sign-in" className="font-medium text-ink hover:underline">
          {t('auth.backToSignIn')}
        </Link>
      }
    >
      {send.isSuccess ? (
        <Notice tone="success">{t('auth.forgot.sent', { email })}</Notice>
      ) : (
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            send.mutate()
          }}
        >
          <TextField label={t('auth.email')} type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} autoFocus />
          <Button type="submit" fullWidth loading={send.isPending} label={t('auth.forgot.submit')} />
        </form>
      )}
    </AuthLayout>
  )
}
