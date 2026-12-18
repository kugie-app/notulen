import { createFileRoute, Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Card, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TotalRow, TR, toCents } from '@notulen/ui'
import { ConfirmAction, CrumbLink, Facts, PurchasesCrumb, StatusBadge } from '../../../../../components/purchases/common'
import { can } from '../../../../../lib/grants'
import { usePurchaseDoc, type PurchaseReturn } from '../../../../../lib/purchases'
import { formatQty } from '../../../../../lib/qty'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/returns/$returnId')({ component: ReturnPage })

function ReturnPage() {
  const { businessId, returnId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const q = usePurchaseDoc<PurchaseReturn>(businessId, 'purchase-returns', returnId)
  const r = q.data
  const crumb = (
    <PurchasesCrumb
      items={[
        <CrumbLink key="r" to="/b/$businessId/purchases/returns" businessId={businessId} label={t('nav.purchases.returns')} />,
        <span key="n" className="flex items-center gap-2">
          {r?.number ?? '…'}
          {r && <StatusBadge status={r.status} />}
        </span>,
      ]}
    />
  )
  if (!r) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent>{q.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  return (
    <>
      <TopBar
        title={crumb}
        actions={
          r.status !== 'void' && can(grants, 'purchases', 'delete') ? (
            <ConfirmAction
              businessId={businessId}
              variant="ghost"
              confirmVariant="danger"
              label={t('purchases.void')}
              title={t('purchases.return.void.title', { number: r.number })}
              body={t('purchases.return.void.body')}
              path={`/purchase-returns/${r.id}/void`}
              success="purchases.voided"
            />
          ) : undefined
        }
      />
      <PageContent>
        <Facts
          items={[
            [t('purchases.f.supplier'), r.supplier_name],
            [t('purchases.f.date'), formatDate(r.date, locale)],
            [
              t('purchases.col.bill'),
              <Link key="b" to="/b/$businessId/purchases/bills/$billId" params={{ businessId, billId: r.bill_id }} className="font-mono underline">
                {r.bill_number}
              </Link>,
            ],
            [t('purchases.f.returnNote'), r.return_note_number || '–'],
          ]}
        />
        <Card title={t('purchases.lines')}>
          <Table>
            <THead>
              <tr>
                <TH>{t('purchases.line.what')}</TH>
                <TH align="right" className="w-28">
                  {t('purchases.return.qty')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.tot.dpp')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.tot.ppn')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.line.total')}
                </TH>
              </tr>
            </THead>
            <TBody>
              {(r.lines ?? []).map((l, i) => (
                <TR key={l.id ?? i}>
                  <TD className="text-[13px]">{l.description}</TD>
                  <TD align="right" mono>
                    {formatQty(l.qty, locale)}
                  </TD>
                  <TD align="right" mono>
                    <Amount value={l.dpp ?? '0'} symbol={false} />
                  </TD>
                  <TD align="right" mono>
                    <Amount value={l.ppn ?? '0'} symbol={false} />
                  </TD>
                  <TD align="right" mono>
                    <Amount value={l.total ?? '0'} symbol={false} />
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
        <div className="flex gap-6 max-[1180px]:flex-col">
          <p className="min-w-0 flex-1 text-[13px] whitespace-pre-wrap text-ink-dim">{r.memo}</p>
          <div className="flex w-[340px] shrink-0 flex-col gap-[10px] max-[1180px]:w-full">
            <TotalRow label={t('purchases.tot.dpp')} value={<Amount value={r.dpp} symbol={false} />} />
            <TotalRow label={t('purchases.tot.ppn')} value={<Amount value={r.ppn} symbol={false} />} />
            <TotalRow emphasis label={t('purchases.return.total')} value={<Amount value={r.total} />} />
            <TotalRow label={t('purchases.return.appliedToBill')} value={<Amount value={r.applied_to_bill} symbol={false} />} />
            {r.deposit_id && toCents(r.total) !== toCents(r.applied_to_bill) && (
              <p className="text-[12px] text-ink-dim">
                {t('purchases.return.restDeposit')}{' '}
                <Link to="/b/$businessId/purchases/deposits/$depositId" params={{ businessId, depositId: r.deposit_id }} className="text-ink underline">
                  {t('purchases.pay.seeDeposit')}
                </Link>
              </p>
            )}
          </div>
        </div>
      </PageContent>
    </>
  )
}
