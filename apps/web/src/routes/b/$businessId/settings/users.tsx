import { createFileRoute } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Badge, Button, Checkbox, cx, Dialog, Divider, EmptyState, PageHeading, PageSpinner, Select, TextField } from '@notulen/ui'
import { SettingsPage, SettingsSection } from '../../../../components/Settings'
import { api, biz, decodeJsonBytes } from '../../../../lib/api'
import { parseBackdateDays } from '../../../../lib/imports'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { qk, useBusiness, useInvites, useMe, useMembers, usePermissions } from '../../../../lib/queries'
import type { Action, Grants, Invite, Member, Module, Role } from '../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/settings/users')({ component: UsersPage })

const ROLES: Role[] = ['owner', 'admin', 'accountant', 'staff', 'viewer', 'employee']
const ACTIONS: Action[] = ['view', 'create', 'edit', 'delete']

/** Paper G2 users list, plus invites and a per-member permissions matrix. */
function UsersPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const business = useBusiness(businessId).data
  const me = useMe().data
  const manage = can(business?.grants, 'users', 'edit')
  const members = useMembers(businessId)
  const invites = useInvites(businessId, can(business?.grants, 'users', 'view'))
  const [inviting, setInviting] = useState(false)
  const [editing, setEditing] = useState<Member | null>(null)
  const roleOptions = ROLES.filter((r) => r !== 'owner' || business?.role === 'owner').map((r) => ({ value: r, label: t(`role.${r}`) }))

  const updateRole = useSave({
    mutationFn: (v: { member: Member; role: Role }) => api.patch<Member[]>(biz(businessId, `/members/${v.member.id}`), { role: v.role, permissions: decodeJsonBytes(v.member.permissions) }),
    optimistic: { queryKey: () => qk.members(businessId), update: (old, v) => ((old as Member[] | undefined) ?? []).map((m) => (m.id === v.member.id ? { ...m, role: v.role } : m)) },
    invalidate: () => [qk.members(businessId), qk.business(businessId)],
    success: 'users.saved',
  })
  const remove = useSave({
    mutationFn: (m: Member) => api.delete(biz(businessId, `/members/${m.id}`)),
    optimistic: { queryKey: () => qk.members(businessId), update: (old, m) => ((old as Member[] | undefined) ?? []).filter((x) => x.id !== m.id) },
    invalidate: () => [qk.members(businessId)],
    success: 'users.removed',
  })
  const revoke = useSave({
    mutationFn: (i: Invite) => api.delete(biz(businessId, `/invites/${i.id}`)),
    optimistic: { queryKey: () => qk.invites(businessId), update: (old, i) => ((old as Invite[] | undefined) ?? []).filter((x) => x.id !== i.id) },
    invalidate: () => [qk.invites(businessId)],
  })

  return (
    <SettingsPage wide>
      <PageHeading title={t('settings.users')} subtitle={t('settings.users.subtitle')} actions={manage && <Button label={t('users.invite')} onClick={() => setInviting(true)} />} />
      <SettingsSection title={t('users.members')}>
        {members.isPending ? (
          <PageSpinner />
        ) : (
          <div className="overflow-hidden rounded-[8px] border border-border">
            {(members.data ?? []).map((m, i, xs) => {
              const custom = decodeJsonBytes(m.permissions)
              const self = m.user_id === me?.user.id
              return (
                <div key={m.id} className={cx('flex items-center gap-4 px-4 py-3', i < xs.length - 1 && 'border-b border-border')}>
                  <div className="flex size-8 shrink-0 items-center justify-center rounded-full bg-raised text-[12px] font-medium text-ink-dim">{initials(m.name || m.email)}</div>
                  <div className="flex min-w-0 flex-1 flex-col">
                    <p className="truncate text-[14px] font-medium text-ink">
                      {m.name || m.email} {self && <span className="font-normal text-ink-faint">({t('users.you')})</span>}
                    </p>
                    <p className="truncate text-[12px] text-ink-dim">{m.email}</p>
                  </div>
                  {custom !== null && <Badge tone="neutral">{t('users.customPermissions')}</Badge>}
                  {m.backdate_limit_days !== null && m.backdate_limit_days !== undefined && m.role !== 'owner' && <Badge tone="faint">{t('users.backdate.badge', { n: m.backdate_limit_days })}</Badge>}
                  {manage && !self && (m.role !== 'owner' || business?.role === 'owner') ? (
                    <>
                      <Select className="w-40" value={m.role} onChange={(role) => updateRole.mutate({ member: m, role })} options={roleOptions} />
                      <Button size="sm" variant="ghost" label={t('users.permissions')} onClick={() => setEditing(m)} />
                      {m.role !== 'owner' && <Button size="sm" variant="ghost" label={t('users.remove')} onClick={() => remove.mutate(m)} />}
                    </>
                  ) : (
                    <Badge tone="ink">{t(`role.${m.role}`)}</Badge>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </SettingsSection>
      {(invites.data ?? []).length > 0 && (
        <>
          <Divider />
          <SettingsSection title={t('users.pending')}>
            <div className="overflow-hidden rounded-[8px] border border-border">
              {invites.data!.map((inv, i, xs) => (
                <div key={inv.id} className={cx('flex items-center gap-4 px-4 py-3', i < xs.length - 1 && 'border-b border-border')}>
                  <div className="flex min-w-0 flex-1 flex-col">
                    <p className="truncate text-[14px] text-ink">{inv.email}</p>
                    <p className="text-[12px] text-ink-faint">{t('users.expires', { date: formatDate(inv.expires_at, locale) })}</p>
                  </div>
                  <Badge tone="neutral">{t(`role.${inv.role}`)}</Badge>
                  {manage && <Button size="sm" variant="ghost" label={t('users.revoke')} onClick={() => revoke.mutate(inv)} />}
                </div>
              ))}
            </div>
          </SettingsSection>
        </>
      )}
      <InviteDialog businessId={businessId} open={inviting} onClose={() => setInviting(false)} roleOptions={roleOptions.filter((r) => r.value !== 'owner')} />
      <PermissionsDialog businessId={businessId} member={editing} onClose={() => setEditing(null)} />
    </SettingsPage>
  )
}

function initials(s: string) {
  return s
    .split(/[\s@.]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((p) => p[0]!.toUpperCase())
    .join('')
}

function InviteDialog({ businessId, open, onClose, roleOptions }: { businessId: string; open: boolean; onClose: () => void; roleOptions: Array<{ value: Role; label: string }> }) {
  const t = useT()
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('staff')
  const send = useSave({
    mutationFn: (v: { email: string; role: Role }, ctx) => api.post(biz(businessId, '/invites'), v, ctx),
    invalidate: () => [qk.invites(businessId)],
    success: 'users.invited',
    onSuccess: () => {
      setEmail('')
      onClose()
    },
  })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('users.invite')}
      description={t('users.invite.body')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('users.invite.send')} loading={send.isPending} disabled={!email} onClick={() => send.mutate({ email, role })} />
        </>
      }
    >
      <TextField label={t('auth.email')} type="email" value={email} onChange={(e) => setEmail(e.target.value)} error={send.fieldErrors.email} autoFocus />
      <Select label={t('users.role')} value={role} onChange={setRole} options={roleOptions} error={send.fieldErrors.role} />
    </Dialog>
  )
}

/**
 * Permissions matrix: modules down, actions across. Starts from the role's
 * defaults; only modules that differ from the role are saved as overrides.
 */
function PermissionsDialog({ businessId, member, onClose }: { businessId: string; member: Member | null; onClose: () => void }) {
  const t = useT()
  const perms = usePermissions(businessId).data
  const [grid, setGrid] = useState<Grants>({})
  const [backdate, setBackdate] = useState('')
  useEffect(() => {
    if (!member || !perms) return
    const base = perms.roles[member.role] ?? {}
    const custom = decodeJsonBytes<Grants>(member.permissions) ?? {}
    setGrid({ ...base, ...custom })
  }, [member, perms])
  useEffect(() => {
    setBackdate(member?.backdate_limit_days === null || member?.backdate_limit_days === undefined ? '' : String(member.backdate_limit_days))
  }, [member])

  const save = useSave({
    mutationFn: (v: { member: Member; permissions: Grants | null; backdate: number | null }) =>
      api.patch<Member[]>(biz(businessId, `/members/${v.member.id}`), { role: v.member.role, permissions: v.permissions, backdate_limit_days: v.backdate }),
    invalidate: () => [qk.members(businessId), qk.business(businessId)],
    success: 'users.saved',
    onSuccess: onClose,
  })

  if (!member) return null
  const days = parseBackdateDays(backdate)
  const owner = member.role === 'owner'
  const base = perms?.roles[member.role] ?? {}
  const has = (g: Grants, m: Module, a: Action) => (g[m] ?? []).includes(a)
  const toggle = (m: Module, a: Action, on: boolean) =>
    setGrid((g) => {
      let next = new Set(g[m] ?? [])
      if (on) {
        next.add(a)
        if (a !== 'view') next.add('view')
      } else if (a === 'view') next = new Set()
      else next.delete(a)
      return { ...g, [m]: ACTIONS.filter((x) => next.has(x)) }
    })
  const overrides = (): Grants | null => {
    const o: Grants = {}
    for (const m of perms?.modules ?? []) {
      const a = grid[m] ?? []
      const b = base[m] ?? []
      if (a.length !== b.length || a.some((x) => !b.includes(x))) o[m] = a
    }
    return Object.keys(o).length ? o : null
  }

  return (
    <Dialog
      open={Boolean(member)}
      onClose={onClose}
      size="lg"
      title={t('users.permissions.title', { name: member.name || member.email })}
      description={t('users.permissions.body', { role: t(`role.${member.role}`) })}
      footer={
        <>
          <Button variant="ghost" className="mr-auto" label={t('users.permissions.reset')} onClick={() => setGrid({ ...base })} />
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} disabled={days === 'invalid'} onClick={() => days !== 'invalid' && save.mutate({ member, permissions: overrides(), backdate: days })} />
        </>
      }
    >
      {!perms ? (
        <PageSpinner />
      ) : perms.modules.length === 0 ? (
        <EmptyState title={t('error.loadFailed')} />
      ) : (
        <div className="overflow-hidden rounded-[8px] border border-border">
          <div className="flex h-8 items-center border-b border-border bg-canvas px-4 text-[12px] text-ink-faint">
            <p className="flex-1">{t('users.permissions.module')}</p>
            {ACTIONS.map((a) => (
              <p key={a} className="w-20 text-center">
                {t(`permission.${a}`)}
              </p>
            ))}
          </div>
          {perms.modules.map((m, i) => {
            const changed = JSON.stringify(grid[m] ?? []) !== JSON.stringify(ACTIONS.filter((a) => has(base, m, a)))
            return (
              <div key={m} className={cx('flex h-10 items-center px-4', i < perms.modules.length - 1 && 'border-b border-border', changed && 'bg-focus/50')}>
                <p className="flex-1 text-[14px] text-ink">{t(`module.${m}`)}</p>
                {ACTIONS.map((a) => (
                  <div key={a} className="flex w-20 justify-center">
                    <Checkbox checked={has(grid, m, a)} onChange={(on) => toggle(m, a, on)} />
                  </div>
                ))}
              </div>
            )
          })}
        </div>
      )}
      <div className="flex flex-col gap-2 border-t border-border pt-4">
        <TextField
          fieldClassName="w-56"
          label={t('users.backdate')}
          helper={owner ? t('users.backdate.owner') : t('users.backdate.help')}
          inputMode="numeric"
          numeric
          placeholder={t('users.backdate.none')}
          value={owner ? '' : backdate}
          disabled={owner}
          end={<span className="text-[12px] text-ink-faint">{t('users.backdate.days')}</span>}
          onChange={(e) => setBackdate(e.target.value.replace(/[^\d]/g, '').slice(0, 4))}
          error={days === 'invalid' ? t('users.backdate.invalid') : save.fieldErrors.backdate_limit_days}
        />
      </div>
    </Dialog>
  )
}
