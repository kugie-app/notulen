import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Badge, Card, EmptyState, PageHeading } from '@notulen/ui'
import { SettingsPage, SettingsSection } from '../../../../components/Settings'

export const Route = createFileRoute('/b/$businessId/settings/agent')({ component: AgentPage })

/**
 * Paper G3 "Hubungkan ke agent". Placeholder: the MCP server, agent tokens
 * and per-agent grants are not built yet.
 * TODO(agent access): list connected agents, create a token, choose its grants.
 */
function AgentPage() {
  const t = useT()
  return (
    <SettingsPage>
      <PageHeading title={t('settings.agent')} subtitle={t('settings.agent.subtitle')} actions={<Badge tone="faint">{t('comingSoon.badge')}</Badge>} />
      <SettingsSection title={t('settings.agent.how')}>
        <ol className="flex list-decimal flex-col gap-2 pl-5 text-[14px] leading-5 text-ink-dim">
          <li>{t('settings.agent.step1')}</li>
          <li>{t('settings.agent.step2')}</li>
          <li>{t('settings.agent.step3')}</li>
        </ol>
      </SettingsSection>
      <Card title={t('settings.agent.connected')}>
        <EmptyState className="py-10" title={t('settings.agent.none')} description={t('settings.agent.noneBody')} />
      </Card>
    </SettingsPage>
  )
}
