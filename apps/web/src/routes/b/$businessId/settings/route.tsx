import { createFileRoute, Link, Outlet, useLocation } from '@tanstack/react-router'
import { useT, type MessageKey } from '@notulen/i18n'
import { SettingsNav, TopBar } from '@notulen/ui'
import { can } from '../../../../lib/grants'
import { useBusiness } from '../../../../lib/queries'
import type { Module } from '../../../../lib/types'
import type { FileRouteTypes } from '../../../../routeTree.gen'

export const Route = createFileRoute('/b/$businessId/settings')({ component: SettingsLayout })

interface Item {
  key: string
  to: FileRouteTypes['to']
  label: MessageKey
  module?: Module
}

const groups: Array<{ title: MessageKey; items: Item[] }> = [
  {
    title: 'settings.group.business',
    items: [
      { key: 'profile', to: '/b/$businessId/settings', label: 'settings.profile', module: 'settings' },
      { key: 'invoice', to: '/b/$businessId/settings/invoice', label: 'settings.invoice', module: 'settings' },
      { key: 'users', to: '/b/$businessId/settings/users', label: 'settings.users', module: 'users' },
      { key: 'plan', to: '/b/$businessId/settings/plan', label: 'settings.plan', module: 'settings' },
      { key: 'email', to: '/b/$businessId/settings/email', label: 'settings.emailLog', module: 'settings' },
    ],
  },
  {
    title: 'settings.group.spending',
    items: [
      { key: 'approvals', to: '/b/$businessId/settings/approvals', label: 'settings.approvals', module: 'settings' },
      { key: 'departments', to: '/b/$businessId/settings/departments', label: 'settings.departments', module: 'settings' },
      { key: 'categories', to: '/b/$businessId/settings/categories', label: 'settings.categories', module: 'settings' },
    ],
  },
  {
    title: 'settings.group.accounting',
    items: [{ key: 'account-mapping', to: '/b/$businessId/settings/account-mapping', label: 'settings.mapping', module: 'ledger' }],
  },
  {
    title: 'settings.group.data',
    items: [
      { key: 'import', to: '/b/$businessId/settings/import', label: 'settings.import', module: 'imports' },
      { key: 'backup', to: '/b/$businessId/settings/backup', label: 'settings.backup', module: 'backups' },
    ],
  },
  {
    title: 'settings.group.security',
    items: [
      { key: 'audit', to: '/b/$businessId/settings/audit', label: 'settings.audit', module: 'settings' },
      { key: 'agent', to: '/b/$businessId/settings/agent', label: 'settings.agent', module: 'settings' },
    ],
  },
  {
    title: 'settings.group.you',
    items: [{ key: 'me', to: '/b/$businessId/settings/me', label: 'settings.me' }],
  },
]

function SettingsLayout() {
  const { businessId } = Route.useParams()
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const path = useLocation({ select: (l) => l.pathname })
  const current = path.replace(/\/$/, '').split('/settings')[1]?.replace(/^\//, '') || 'profile'
  const visible = groups
    .map((g) => ({ title: t(g.title), items: g.items.filter((it) => !it.module || can(grants, it.module)).map((it) => ({ ...it, label: t(it.label) })) }))
    .filter((g) => g.items.length > 0)
  const byKey = new Map(groups.flatMap((g) => g.items).map((it) => [it.key, it]))

  return (
    <>
      <TopBar title={t('nav.settings')} />
      <div className="flex flex-1 flex-col md:flex-row">
        <SettingsNav
          className={visible.length > 1 ? undefined : 'hidden md:flex'}
          groups={visible}
          current={current}
          renderItem={(it, row) => (
            <Link to={byKey.get(it.key)!.to} params={{ businessId }}>
              {row}
            </Link>
          )}
        />
        <div className="min-w-0 flex-1">
          <Outlet />
        </div>
      </div>
    </>
  )
}
