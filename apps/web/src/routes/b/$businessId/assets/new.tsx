import { createFileRoute, Link } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Breadcrumb, PageContent, PageHeading, TopBar } from '@notulen/ui'
import { AssetForm } from '../../../../components/AssetForm'
import { blankAssetForm } from '../../../../lib/assets'
import { today } from '../../../../lib/dates'

export const Route = createFileRoute('/b/$businessId/assets/new')({ component: NewAssetPage })

function NewAssetPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="a" to="/b/$businessId/assets" params={{ businessId }} className="hover:text-ink">
                {t('nav.assets')}
              </Link>,
              t('assets.new'),
            ]}
          />
        }
      />
      <PageContent width="form">
        <PageHeading title={t('assets.new')} />
        <AssetForm businessId={businessId} initial={blankAssetForm(today())} />
      </PageContent>
    </>
  )
}
