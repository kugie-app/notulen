import { createFileRoute } from '@tanstack/react-router'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Checkbox as HCheckbox, Field as HField, Label as HLabel } from '@headlessui/react'
import { useEffect, useMemo, useState } from 'react'
import { useT, type MessageKey } from '@notulen/i18n'
import { AppMark, Button, NotulenMark, Select, Spinner, cx } from '@notulen/ui'
import { api, isApiError } from '../../lib/api'
import { errorMessage } from '../../lib/errors'
import { requireMe } from '../../lib/session'

// The screen an AI agent opens to connect over MCP. The API's
// /oauth/authorize sends the browser here with ?request=<id>; this page reads
// the request, and Approve/Deny answer it. Paper: Pengaturan › G3, "OAuth
// consent".

interface PermissionState {
  key: string
  write: boolean
  free?: boolean
  available: boolean
  reason?: 'pro' | 'role'
}
interface ConsentBusiness {
  id: string
  name: string
  role: string
  pro: boolean
  permissions: PermissionState[]
}
interface ConsentRequest {
  client: { name: string; brand: string; redirect_host: string }
  user_email: string
  businesses: ConsentBusiness[]
}

type Search = { request?: string; error?: string }

export const Route = createFileRoute('/oauth/consent')({
  validateSearch: (s: Record<string, unknown>): Search => ({
    request: typeof s.request === 'string' && /^[0-9a-f-]{36}$/i.test(s.request) ? s.request : undefined,
    error: typeof s.error === 'string' ? s.error : undefined,
  }),
  beforeLoad: async ({ context, location }) => {
    await requireMe(context.queryClient, location.href)
  },
  component: Consent,
})

function Consent() {
  const t = useT()
  const { request, error } = Route.useSearch()
  const q = useQuery({
    queryKey: ['oauth-request', request],
    queryFn: () => api.get<ConsentRequest>(`/oauth/requests/${request}`),
    enabled: !!request && !error,
    retry: false,
    staleTime: Infinity,
  })

  if (error || !request) {
    const key = error === 'invalid_client' ? 'oauth.error.invalid_client' : 'oauth.error.server_error'
    return <Problem message={t(key)} />
  }
  if (q.isPending) {
    return (
      <Shell>
        <div className="flex justify-center py-16">
          <Spinner />
        </div>
      </Shell>
    )
  }
  if (q.isError) {
    const expired = isApiError(q.error) && (q.error.status === 409 || q.error.status === 404)
    return <Problem message={expired ? t('oauth.error.expired') : errorMessage(q.error, t)} />
  }
  return <ConsentCard request={request} data={q.data} />
}

function ConsentCard({ request, data }: { request: string; data: ConsentRequest }) {
  const t = useT()
  const [businessId, setBusinessId] = useState(data.businesses[0]?.id ?? '')
  const business = data.businesses.find((b) => b.id === businessId)
  const [picked, setPicked] = useState<string[]>([])
  const [leaving, setLeaving] = useState(false)

  // Start from every permission the chosen business offers: the person
  // unticks what the agent should not do.
  useEffect(() => {
    setPicked(business?.permissions.filter((p) => p.available).map((p) => p.key) ?? [])
  }, [business])

  const answer = useMutation({
    mutationFn: (decision: 'approve' | 'deny') =>
      api.post<{ redirect: string }>(`/oauth/requests/${request}`, decision === 'approve' ? { decision, business_id: businessId, permissions: picked } : { decision }),
    onSuccess: ({ redirect }) => {
      setLeaving(true)
      window.location.assign(redirect)
    },
  })

  const client = data.client.name
  const showProHint = useMemo(() => business?.permissions.some((p) => p.reason === 'pro') ?? false, [business])
  const busy = answer.isPending || leaving

  if (data.businesses.length === 0) return <Problem message={t('oauth.noBusiness')} />

  return (
    <Shell>
      <div className="flex items-center gap-2.5">
        <NotulenMark size={32} />
        <svg width="20" height="12" viewBox="0 0 20 12" aria-hidden className="shrink-0">
          <path d="M1 4h16l-3-3M19 8H3l3 3" fill="none" stroke="#8B909A" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
        <AppMark brand={data.client.brand} name={client} size={32} />
      </div>

      <div className="flex flex-col gap-1">
        <h1 className="text-[17px] leading-[22px] font-semibold tracking-[-0.01em] text-ink">{t('oauth.title', { client })}</h1>
        <p className="text-[12px] leading-4 text-ink-dim">{t('oauth.signedInAs', { email: data.user_email })}</p>
      </div>

      {data.businesses.length > 1 ? (
        <Select
          value={businessId}
          onChange={setBusinessId}
          options={data.businesses.map((b) => ({ value: b.id, label: b.name, hint: b.pro ? 'Pro' : undefined }))}
        />
      ) : (
        <div className="flex h-9 items-center justify-between rounded-[8px] border border-border-strong px-3 text-[13px] text-ink">
          <span className="truncate">{business?.name}</span>
          {business?.pro && <ProTag />}
        </div>
      )}

      <fieldset className="flex flex-col gap-2.5">
        <legend className="mb-2.5 text-[12px] leading-4 font-medium text-ink-faint">{t('oauth.requested')}</legend>
        {business?.permissions.map((p) => (
          <PermissionRow
            key={p.key}
            label={t(`oauth.perm.${p.key}` as MessageKey)}
            state={p}
            checked={picked.includes(p.key)}
            onChange={(on) => setPicked((cur) => (on ? [...cur, p.key] : cur.filter((k) => k !== p.key)))}
          />
        ))}
        {showProHint && <p className="text-[12px] leading-4 text-ink-faint">{t('oauth.proHint')}</p>}
      </fieldset>

      <div className="flex flex-col gap-1 rounded-[8px] bg-canvas px-3 py-2.5 text-[12px] leading-[17px] text-ink-dim">
        <p>{t('oauth.audit', { client })}</p>
        <p>{t('oauth.revoke')}</p>
        {data.client.redirect_host && <p>{t('oauth.returnTo', { host: data.client.redirect_host })}</p>}
      </div>

      {answer.isError && <p className="text-[13px] text-negative">{errorMessage(answer.error, t)}</p>}
      {leaving && <p className="text-[13px] text-ink-dim">{t('oauth.redirecting', { host: data.client.redirect_host })}</p>}

      <div className="flex gap-2">
        <Button variant="secondary" className="min-w-0 flex-1" disabled={busy} onClick={() => answer.mutate('deny')} label={t('oauth.deny')} />
        <Button
          className="min-w-0 flex-1"
          disabled={busy || picked.length === 0}
          loading={answer.isPending && answer.variables === 'approve'}
          onClick={() => answer.mutate('approve')}
          label={t('oauth.allow')}
          title={picked.length === 0 ? t('oauth.pickOne') : undefined}
        />
      </div>
    </Shell>
  )
}

function PermissionRow({ label, state, checked, onChange }: { label: string; state: PermissionState; checked: boolean; onChange: (v: boolean) => void }) {
  const t = useT()
  const off = !state.available
  return (
    <HField disabled={off} className={cx('flex items-center gap-2.5', off && 'opacity-55')}>
      <HCheckbox
        checked={checked && !off}
        onChange={onChange}
        className="group flex size-4 shrink-0 items-center justify-center rounded-[4px] border border-border-strong bg-surface data-[checked]:border-carbon data-[checked]:bg-carbon focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
      >
        <svg className="hidden size-2.5 group-data-[checked]:block" viewBox="0 0 12 12" fill="none" aria-hidden>
          <path d="M2.5 6.2l2.2 2.2 4.8-4.8" stroke="#FFFFFF" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </HCheckbox>
      <HLabel className="flex-1 text-[13px] leading-4 text-ink">{label}</HLabel>
      {state.write && !state.free && <ProTag />}
      {state.reason === 'role' && <span className="text-[11px] text-ink-faint">{t('oauth.roleOnly')}</span>}
    </HField>
  )
}

function ProTag() {
  return <span className="rounded-[4px] bg-carbon-tint px-1.5 py-px text-[11px] leading-[14px] font-medium text-carbon">Pro</span>
}

function Shell({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex min-h-screen items-start justify-center bg-canvas px-4 py-16 font-sans sm:items-center sm:py-12">
      <main className="flex w-full max-w-[400px] flex-col gap-[18px] rounded-[12px] border border-border bg-surface p-6 shadow-[0_12px_32px_rgba(25,30,39,0.10)]">
        {children}
      </main>
    </div>
  )
}

function Problem({ message }: { message: string }) {
  const t = useT()
  return (
    <Shell>
      <NotulenMark size={32} />
      <div className="flex flex-col gap-1">
        <h1 className="text-[17px] leading-[22px] font-semibold tracking-[-0.01em] text-ink">{t('oauth.error.title')}</h1>
        <p className="text-[13px] leading-[18px] text-ink-dim">{message}</p>
      </div>
    </Shell>
  )
}
