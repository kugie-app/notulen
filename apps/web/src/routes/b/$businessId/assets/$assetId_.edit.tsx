import { useMemo } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Breadcrumb, EmptyState, PageContent, PageHeading, PageSpinner, TopBar } from '@notulen/ui'
import { AssetForm } from '../../../../components/AssetForm'
import { assetToForm, useAsset } from '../../../../lib/assets'

export const Route = createFileRoute('/b/$businessId/assets/$assetId_/edit')({ component: EditAssetPage })

function EditAssetPage() {
  const { businessId, assetId } = Route.useParams()
  const t = useT()
  const asset = useAsset(businessId, assetId)
  const initial = useMemo(() => (asset.data ? assetToForm(asset.data) : null), [asset.data])
  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="a" to="/b/$businessId/assets" params={{ businessId }} className="hover:text-ink">
                {t('nav.assets')}
              </Link>,
              <Link key="b" to="/b/$businessId/assets/$assetId" params={{ businessId, assetId }} className="hover:text-ink">
                {asset.data?.number ?? '…'}
              </Link>,
              t('assets.edit'),
            ]}
          />
        }
      />
      <PageContent width="form">
        <PageHeading title={t('assets.edit')} subtitle={asset.data?.name} />
        {asset.isPending ? (
          <PageSpinner />
        ) : asset.error || !initial ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : (
          // Keyed so a refetch after saving does not keep stale form state.
          <AssetForm key={asset.data.updated_at} businessId={businessId} initial={initial} asset={asset.data} />
        )}
      </PageContent>
    </>
  )
}
