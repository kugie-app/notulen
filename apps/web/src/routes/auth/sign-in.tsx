import { createFileRoute, Link, redirect, useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, TextField } from '@notulen/ui'
import { AuthLayout, Notice } from '../../components/AuthLayout'
import { api, isApiError } from '../../lib/api'
import { errorMessage } from '../../lib/errors'
import { useSave } from '../../lib/mutation'
import { qk } from '../../lib/queries'
import { API_URL } from '../../lib/env'
import { isExternal, optionalMe, safeNext, safeRedirect } from '../../lib/session'

interface SignInSearch {
  /** An app path to return to. */
  redirect?: string
  /** An app path or an absolute URL on the API origin (the MCP OAuth flow). */
  next?: string
}

export const Route = createFileRoute('/auth/sign-in')({
  validateSearch: (s: Record<string, unknown>): SignInSearch => ({ redirect: safeRedirect(s.redirect), next: safeNext(s.next, API_URL) }),
  beforeLoad: async ({ context, search }) => {
    if (await optionalMe(context.queryClient)) {
      const target = search.next ?? search.redirect ?? '/'
      if (isExternal(target)) {
        window.location.assign(target)
        return
      }
      throw redirect({ to: target })
    }
  },
  component: SignIn,
})

function SignIn() {
  const t = useT()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { redirect: back, next } = Route.useSearch()
  const [mode, setMode] = useState<'password' | 'link'>('password')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  const signIn = useSave({
    mutationFn: () => api.post('/auth/sign-in', { email, password }),
    quietCodes: ['invalid_credentials'],
    failureTitle: 'auth.signIn.failed',
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: qk.me })
      const target = next ?? back ?? '/'
      // The OAuth authorize page lives on the API: leave the app for it.
      if (isExternal(target)) window.location.assign(target)
      else await navigate({ to: target })
    },
  })
  const link = useSave({ mutationFn: () => api.post('/auth/magic-link', { email }), failureTitle: 'error.title' })
  // Wrong password is not worth a toast: show it in the form.
  const wrong = isApiError(signIn.error) && signIn.error.code === 'invalid_credentials'

  return (
    <AuthLayout
      title={t('auth.signIn.title')}
      subtitle={t('auth.signIn.subtitle')}
      footer={
        <>
          {t('auth.signIn.noAccount')}{' '}
          <Link to="/auth/sign-up" search={{ redirect: next && !isExternal(next) ? next : back }} className="font-medium text-ink hover:underline">
            {t('auth.signUp.link')}
          </Link>
        </>
      }
    >
      {mode === 'password' ? (
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            signIn.mutate()
          }}
        >
          {wrong && <Notice tone="error">{errorMessage(signIn.error, t)}</Notice>}
          <TextField label={t('auth.email')} type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} autoFocus />
          <TextField
            label={t('auth.password')}
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          <div className="-mt-1 flex justify-end">
            <Link to="/auth/forgot" className="text-[13px] text-ink-dim hover:text-ink hover:underline">
              {t('auth.forgot.link')}
            </Link>
          </div>
          <Button type="submit" fullWidth loading={signIn.isPending} label={t('auth.signIn.submit')} />
          <Divider label={t('auth.or')} />
          <Button variant="secondary" fullWidth label={t('auth.magic.instead')} onClick={() => setMode('link')} />
        </form>
      ) : link.isSuccess ? (
        <div className="flex flex-col gap-4">
          <Notice tone="success">{t('auth.magic.sent', { email })}</Notice>
          <Button variant="ghost" label={t('auth.magic.usePassword')} onClick={() => (link.reset(), setMode('password'))} />
        </div>
      ) : (
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            link.mutate()
          }}
        >
          <TextField label={t('auth.email')} type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} autoFocus helper={t('auth.magic.help')} />
          <Button type="submit" fullWidth loading={link.isPending} label={t('auth.magic.submit')} />
          <Button variant="ghost" fullWidth label={t('auth.magic.usePassword')} onClick={() => setMode('password')} />
        </form>
      )}
    </AuthLayout>
  )
}

function Divider({ label }: { label: string }) {
  return (
    <div className="flex items-center gap-3 text-[12px] text-ink-faint">
      <div className="h-px flex-1 bg-border" />
      {label}
      <div className="h-px flex-1 bg-border" />
    </div>
  )
}
