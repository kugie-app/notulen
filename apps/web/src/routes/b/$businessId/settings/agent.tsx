import { createFileRoute, Link } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT, type MessageKey } from '@notulen/i18n'
import { AppMark, Badge, Button, Dialog, EmptyState, PageHeading, PageSpinner, Select, TextField, useToast } from '@notulen/ui'
import { SettingsPage, SettingsSection } from '../../../../components/Settings'
import { api, biz } from '../../../../lib/api'
import { errorMessage } from '../../../../lib/errors'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { mcpUrl, platformKeys, useAgents, useServiceTokens, type ConnectedAgent, type CreatedToken } from '../../../../lib/platform'
import { useBusiness, useMe } from '../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/settings/agent')({ component: AgentPage })

/** Paper G3 "Hubungkan ke agent": the MCP server URL, connected agents and personal service tokens. */
function AgentPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const business = useBusiness(businessId).data
  const pro = Boolean(business?.is_pro)
  return (
    <SettingsPage>
      <PageHeading title={t('settings.agent')} subtitle={t('agent.subtitle')} actions={<Badge tone={pro ? 'positive' : 'neutral'}>{t(pro ? 'agent.mode.pro' : 'agent.mode.free')}</Badge>} />
      <ServerCard />
      <ConnectedAgents businessId={businessId} />
      <ServiceTokens businessId={businessId} />
      <p className="text-[13px] leading-5 text-ink-faint">{t('agent.planNote')}</p>
    </SettingsPage>
  )
}

function CopyButton({ text, label }: { text: string; label?: string }) {
  const t = useT()
  const toast = useToast()
  const [done, setDone] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setDone(true)
      setTimeout(() => setDone(false), 1500)
    } catch {
      toast.show({ tone: 'error', title: t('agent.copyFailed') })
    }
  }
  return <Button size="sm" variant="secondary" label={done ? t('agent.copied') : (label ?? t('agent.copy'))} onClick={() => void copy()} />
}

function ServerCard() {
  const t = useT()
  const url = mcpUrl()
  return (
    <SettingsSection title={t('agent.server')} description={t('agent.server.desc')}>
      <div className="flex items-center gap-3 rounded-[8px] bg-raised px-4 py-3">
        <code className="min-w-0 flex-1 truncate font-mono text-[13px] text-ink">{url}</code>
        <CopyButton text={url} />
      </div>
      <ol className="flex list-decimal flex-col gap-2 pl-5 text-[14px] leading-5 text-ink-dim">
        <li>{t('agent.step1')}</li>
        <li>{t('agent.step2')}</li>
        <li>{t('agent.step3')}</li>
      </ol>
      <div className="flex flex-col gap-1 rounded-[8px] border border-border px-4 py-3 text-[13px] leading-5 text-ink-dim">
        <p className="font-medium text-ink">{t('agent.claude')}</p>
        <p>{t('agent.claude.body')}</p>
        <p className="mt-2 font-medium text-ink">{t('agent.other')}</p>
        <p>{t('agent.other.body')}</p>
      </div>
    </SettingsSection>
  )
}

function AgentRow({ a, onRevoke, canRevoke, last }: { a: ConnectedAgent; onRevoke: () => void; canRevoke: boolean; last: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const { businessId } = Route.useParams()
  return (
    <div className={`flex items-center gap-3 py-3 ${last ? '' : 'border-b border-border'}`}>
      <AppMark brand={a.brand} name={a.name} size={32} />
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="flex items-center gap-2 text-[14px] font-medium text-ink">
          <span className="truncate">{a.name}</span>
          <Badge tone="faint">{t(a.kind === 'service' ? 'agent.kind.service' : 'agent.kind.oauth')}</Badge>
        </span>
        <span className="truncate text-[12px] text-ink-dim">
          {t('agent.by', { name: a.user_name || a.user_email, date: formatDate(a.created_at, locale, 'medium') })}
          {a.token_hint ? ` · …${a.token_hint}` : ''}
          {a.expires_at ? ` · ${t('agent.expires', { date: formatDate(a.expires_at, locale, 'medium') })}` : ''}
        </span>
        <span className="truncate text-[12px] text-ink-faint">
          {a.permissions ? a.permissions.map((p) => t(`oauth.perm.${p}` as MessageKey)).join(' · ') : t('agent.perm.all')}
        </span>
      </div>
      <span className="w-40 shrink-0 text-right text-[12px] text-ink-faint">
        {a.last_used_at ? t('agent.lastUsed', { date: formatDate(a.last_used_at, locale, 'dateTime') }) : t('agent.neverUsed')}
      </span>
      <Link to="/b/$businessId/settings/audit" params={{ businessId }} className="text-[13px] text-ink-dim underline-offset-2 hover:text-ink hover:underline">
        {t('agent.trail')}
      </Link>
      {canRevoke && <Button size="sm" variant="secondary" label={t('agent.revoke')} onClick={onRevoke} />}
    </div>
  )
}

function useRevoke(businessId: string, onDone: () => void) {
  return useSave({
    mutationFn: (a: ConnectedAgent) => api.delete(biz(businessId, `/agents/${a.id}`)),
    optimistic: { queryKey: () => platformKeys.agents(businessId), update: (old, a) => ((old as ConnectedAgent[] | undefined) ?? []).filter((x) => x.id !== a.id) },
    invalidate: () => [platformKeys.agents(businessId)],
    success: 'agent.revoked',
    onSuccess: onDone,
  })
}

function ConfirmRevoke({ agent, onClose, onConfirm, pending }: { agent: ConnectedAgent | null; onClose: () => void; onConfirm: () => void; pending: boolean }) {
  const t = useT()
  return (
    <Dialog
      open={agent !== null}
      onClose={onClose}
      size="sm"
      title={t('agent.revoke.title', { name: agent?.name ?? '' })}
      description={t('agent.revoke.body')}
      footer={
        <>
          <Button variant="secondary" label={t('common.cancel')} onClick={onClose} />
          <Button variant="danger" label={t('agent.revoke')} loading={pending} onClick={onConfirm} />
        </>
      }
    />
  )
}

function ConnectedAgents({ businessId }: { businessId: string }) {
  const t = useT()
  const q = useAgents(businessId)
  const me = useMe().data?.user
  const grants = useBusiness(businessId).data?.grants
  const admin = can(grants, 'users', 'edit')
  const [target, setTarget] = useState<ConnectedAgent | null>(null)
  const revoke = useRevoke(businessId, () => setTarget(null))
  const rows = q.data ?? []
  return (
    <SettingsSection title={<span className="flex items-center gap-2">{t('agent.connected')}{rows.length > 0 && <Badge tone="neutral">{rows.length}</Badge>}</span>}>
      {q.isPending ? (
        <PageSpinner />
      ) : q.error ? (
        <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
      ) : rows.length === 0 ? (
        <EmptyState className="py-8" title={t('agent.none')} description={t('agent.noneBody')} />
      ) : (
        <div className="flex flex-col">
          {rows.map((a, i) => (
            <AgentRow key={a.id} a={a} last={i === rows.length - 1} canRevoke={admin || a.user_id === me?.id} onRevoke={() => setTarget(a)} />
          ))}
        </div>
      )}
      <ConfirmRevoke
        agent={target}
        onClose={() => setTarget(null)}
        pending={revoke.isPending}
        onConfirm={() => {
          if (target) revoke.mutate(target)
        }}
      />
    </SettingsSection>
  )
}

const expiryOptions = ['30', '90', '365', '0'] as const
type Expiry = (typeof expiryOptions)[number]

function ServiceTokens({ businessId }: { businessId: string }) {
  const t = useT()
  const q = useServiceTokens(businessId)
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [expiry, setExpiry] = useState<Expiry>('90')
  const [created, setCreated] = useState<CreatedToken | null>(null)
  const [target, setTarget] = useState<ConnectedAgent | null>(null)
  const create = useSave({
    mutationFn: (v: { name: string; expires_in_days: number }, ctx) => api.post<CreatedToken>(biz(businessId, '/service-tokens'), v, ctx),
    invalidate: () => [platformKeys.agents(businessId)],
    quietCodes: ['too_many_tokens'],
    onSuccess: (tok) => {
      setOpen(false)
      setName('')
      setCreated(tok)
    },
  })
  const revoke = useSave({
    mutationFn: (a: ConnectedAgent) => api.delete(biz(businessId, `/service-tokens/${a.id}`)),
    optimistic: { queryKey: () => platformKeys.tokens(businessId), update: (old, a) => ((old as ConnectedAgent[] | undefined) ?? []).filter((x) => x.id !== a.id) },
    invalidate: () => [platformKeys.agents(businessId)],
    success: 'agent.revoked',
    onSuccess: () => setTarget(null),
  })
  const rows = q.data ?? []
  const nameError = create.fieldErrors.name ? t('agent.token.nameRequired') : undefined
  return (
    <SettingsSection
      title={t('agent.tokens')}
      description={t('agent.tokens.desc')}
      actions={<Button size="sm" variant="secondary" label={t('agent.token.new')} onClick={() => { create.reset(); setOpen(true) }} />}
    >
      {q.isPending ? (
        <PageSpinner />
      ) : q.error ? (
        <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
      ) : rows.length === 0 ? (
        <p className="text-[13px] text-ink-faint">{t('agent.tokens.none')}</p>
      ) : (
        <div className="flex flex-col">
          {rows.map((a, i) => (
            <AgentRow key={a.id} a={a} last={i === rows.length - 1} canRevoke onRevoke={() => setTarget(a)} />
          ))}
        </div>
      )}

      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        size="sm"
        title={t('agent.token.new')}
        description={t('agent.token.newBody')}
        footer={
          <>
            <Button variant="secondary" label={t('common.cancel')} onClick={() => setOpen(false)} />
            <Button label={t('agent.token.create')} loading={create.isPending} disabled={!name.trim()} onClick={() => create.mutate({ name: name.trim(), expires_in_days: Number(expiry) })} />
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <TextField label={t('agent.token.name')} placeholder={t('agent.token.namePlaceholder')} value={name} onChange={(e) => setName(e.target.value)} error={nameError} autoFocus />
          <Select<Expiry>
            label={t('agent.token.expiry')}
            value={expiry}
            onChange={setExpiry}
            options={expiryOptions.map((d) => ({ value: d, label: d === '0' ? t('agent.token.never') : t('agent.token.days', { n: d }) }))}
          />
          {Boolean(create.error) && !create.fieldErrors.name && <p className="text-[13px] text-negative">{errorMessage(create.error, t)}</p>}
        </div>
      </Dialog>

      <Dialog
        open={created !== null}
        onClose={() => setCreated(null)}
        title={t('agent.token.created')}
        description={t('agent.token.createdBody')}
        footer={<Button label={t('agent.token.done')} onClick={() => setCreated(null)} />}
      >
        {created && (
          <div className="flex flex-col gap-3">
            <div className="flex items-center gap-3 rounded-[8px] bg-raised px-4 py-3">
              <code className="min-w-0 flex-1 font-mono text-[13px] break-all text-ink">{created.token}</code>
              <CopyButton text={created.token} />
            </div>
            <p className="text-[13px] text-ink-dim">{t('agent.token.header', { url: created.endpoint })}</p>
          </div>
        )}
      </Dialog>

      <ConfirmRevoke
        agent={target}
        onClose={() => setTarget(null)}
        pending={revoke.isPending}
        onConfirm={() => {
          if (target) revoke.mutate(target)
        }}
      />
    </SettingsSection>
  )
}
