import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Badge, Button, Checkbox, EmptyState, PageHeading, PageSpinner, SearchField, Select, Table, TBody, TD, TH, THead, TR, useToast } from '@notulen/ui'
import { api } from '../lib/api'
import { downloadReport } from '../lib/download'
import { errorMessage } from '../lib/errors'
import { useSave } from '../lib/mutation'
import { qk, useAdminLeads } from '../lib/queries'
import type { DocumentTool, ToolLead } from '../lib/types'
import { Notice } from './AuthLayout'
import { ConfirmDialog } from './bank/BankDialogs'
import { useDebounced } from './SalesTotals'

const TOOLS: DocumentTool[] = ['invoice', 'kwitansi', 'surat_jalan', 'rab', 'slip_gaji']

/** People who left their email and company to download from a free document tool. */
export function AdminLeads() {
  const t = useT()
  const { locale } = useLocale()
  const toast = useToast()
  const [typed, setTyped] = useState('')
  const q = useDebounced(typed.trim())
  const [tool, setTool] = useState<DocumentTool | ''>('')
  const [converted, setConverted] = useState<'' | 'true' | 'false'>('')
  const [subscribed, setSubscribed] = useState(false)
  const [deleting, setDeleting] = useState<ToolLead | null>(null)
  const [exporting, setExporting] = useState(false)

  const filters = { q, tool, converted, subscribed: subscribed || undefined }
  const { data, isPending, error } = useAdminLeads(filters)
  const leads = data?.leads ?? []
  const total = data?.total ?? 0
  const filtered = Boolean(q || tool || converted || subscribed)

  const remove = useSave({
    mutationFn: (l: ToolLead) => api.delete(`/admin/tool-leads/${l.id}`),
    invalidate: () => [qk.adminLeads],
    success: 'leads.deleted',
    onSuccess: () => setDeleting(null),
  })
  const exportCsv = async () => {
    setExporting(true)
    try {
      await downloadReport('/admin/tool-leads/export', filters, 'csv', 'tool-leads')
    } catch (e) {
      toast.show({ tone: 'error', title: t('leads.export.failed'), description: errorMessage(e, t) })
    } finally {
      setExporting(false)
    }
  }

  return (
    <>
      <PageHeading
        title={t('leads.title')}
        subtitle={total > leads.length ? t('leads.countShown', { shown: String(leads.length), count: String(total) }) : t('leads.count', { count: String(total) })}
        actions={
          <>
            <SearchField className="w-72" shortcut="" placeholder={t('leads.search')} value={typed} onChange={(e) => setTyped(e.target.value)} />
            <Button variant="secondary" label={t('leads.export')} loading={exporting} disabled={total === 0} onClick={() => void exportCsv()} />
          </>
        }
      />
      <div className="flex flex-wrap items-center gap-3">
        <Select
          className="w-48"
          value={tool}
          onChange={setTool}
          options={[{ value: '' as const, label: t('leads.tool.all') }, ...TOOLS.map((v) => ({ value: v, label: t(`leads.tool.${v}`) }))]}
        />
        <Select
          className="w-48"
          value={converted}
          onChange={setConverted}
          options={[
            { value: '', label: t('leads.status.all') },
            { value: 'true', label: t('leads.status.converted') },
            { value: 'false', label: t('leads.status.notConverted') },
          ]}
        />
        <Checkbox checked={subscribed} onChange={setSubscribed} label={t('leads.subscribedOnly')} />
      </div>
      {error && <Notice tone="error">{errorMessage(error, t)}</Notice>}
      {!error && (
        <div className="overflow-hidden rounded-[10px] border border-border">
          {isPending ? (
            <PageSpinner />
          ) : leads.length === 0 ? (
            <EmptyState title={t(filtered ? 'leads.empty.filtered' : 'leads.empty')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>{t('leads.col.lead')}</TH>
                  <TH>{t('leads.col.tools')}</TH>
                  <TH align="right">{t('leads.col.downloads')}</TH>
                  <TH>{t('leads.col.marketing')}</TH>
                  <TH>{t('leads.col.status')}</TH>
                  <TH>{t('leads.col.lastContact')}</TH>
                  <TH />
                </tr>
              </THead>
              <TBody>
                {leads.map((l) => (
                  <TR key={l.id}>
                    <TD>
                      <p className="text-[14px] font-medium text-ink">{l.company}</p>
                      <p className="text-[12px] text-ink-faint">
                        {l.email} · {formatDate(l.created_at, locale)}
                      </p>
                    </TD>
                    <TD muted className="text-[13px]">
                      {l.tools.map((v) => t(`leads.tool.${v}`)).join(', ')}
                    </TD>
                    <TD align="right" mono>
                      {l.downloads}
                    </TD>
                    <TD>
                      {l.unsubscribed_at ? (
                        <Badge tone="warning">{t('leads.marketing.unsubscribed')}</Badge>
                      ) : l.marketing ? (
                        <Badge tone="positive">{t('leads.marketing.yes')}</Badge>
                      ) : (
                        <Badge tone="neutral">{t('leads.marketing.no')}</Badge>
                      )}
                    </TD>
                    <TD>
                      <div className="flex flex-wrap gap-1">
                        {l.converted_at ? (
                          <Badge tone="positive">{t('leads.converted', { date: formatDate(l.converted_at, locale) })}</Badge>
                        ) : (
                          <Badge tone="neutral">{t('leads.status.notConverted')}</Badge>
                        )}
                        {l.email_refused_at && <Badge tone="negative">{t('leads.refused')}</Badge>}
                      </div>
                    </TD>
                    <TD muted className="text-[13px]">
                      {formatDate(l.last_contact_at, locale, 'dateTime')}
                    </TD>
                    <TD align="right">
                      <Button size="sm" variant="ghost" label={t('common.delete')} onClick={() => setDeleting(l)} />
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </div>
      )}
      <ConfirmDialog
        open={Boolean(deleting)}
        onClose={() => setDeleting(null)}
        title={t('leads.delete.title')}
        body={t('leads.delete.body', { email: deleting?.email ?? '' })}
        confirm={t('common.delete')}
        loading={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting)}
      />
    </>
  )
}
