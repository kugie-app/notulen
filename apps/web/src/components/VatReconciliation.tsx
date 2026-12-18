import { useState, type ReactNode } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Button, Card, Table, TBody, TD, TH, THead, TR, fromCents, toCents } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { errorMessage } from '../lib/errors'
import { useSave } from '../lib/mutation'
import type { InputRow, Reconciliation, VatDoc } from '../lib/vat'
import { DocLink, FilePicker } from './TaxOutputs'

/** Input VAT reconciliation: upload Coretax's input list, see matched and missing rows. */
export function VatReconciliation({ businessId, period }: { businessId: string; period: string }) {
  const t = useT()
  const [file, setFile] = useState<File | null>(null)
  const [result, setResult] = useState<Reconciliation | null>(null)
  const save = useSave<File, Reconciliation>({
    mutationFn: (f, ctx) => {
      const body = new FormData()
      body.append('file', f)
      return api.post<Reconciliation>(biz(businessId, `/vat/periods/${period}/input-reconciliation`), body, ctx)
    },
    failureTitle: 'vat.recon.title',
    quietCodes: ['bad_file', 'file_too_large', 'bad_upload'],
    onSuccess: (r) => setResult(r),
  })
  const diff = result ? fromCents((toCents(result.totals.coretax_ppn) ?? 0n) - (toCents(result.totals.books_ppn) ?? 0n)) : '0'

  return (
    <Card title={t('vat.recon.title')}>
      <div className="flex flex-col gap-4 px-5 py-4">
        <p className="max-w-[720px] text-[13px] leading-[18px] text-ink-dim">{t('vat.recon.body')}</p>
        <div className="flex flex-wrap items-center gap-3">
          <FilePicker file={file} onChange={setFile} disabled={save.isPending} />
          <Button size="sm" variant="inverse" label={t('vat.recon.submit')} disabled={!file} loading={save.isPending} onClick={() => file && save.mutate(file)} />
        </div>
        {save.error ? <p className="text-[13px] text-negative">{errorMessage(save.error, t)}</p> : null}
      </div>
      {result && (
        <div className="flex flex-col gap-5 border-t border-border px-5 py-5">
          <dl className="flex flex-wrap gap-x-10 gap-y-3">
            <Total label={t('vat.recon.coretaxPpn')} value={result.totals.coretax_ppn} />
            <Total label={t('vat.recon.booksPpn')} value={result.totals.books_ppn} />
            <Total label={t('vat.recon.diff')} value={diff} strong />
          </dl>
          <Section title={t('vat.recon.missingInBooks', { n: result.missing_in_books.length })} help={t('vat.recon.missingInBooks.help')} tone="negative" count={result.missing_in_books.length}>
            <InputRows rows={result.missing_in_books} />
          </Section>
          <Section title={t('vat.recon.missingInCoretax', { n: result.missing_in_coretax.length })} help={t('vat.recon.missingInCoretax.help')} tone="warning" count={result.missing_in_coretax.length}>
            <BookRows businessId={businessId} docs={result.missing_in_coretax} />
          </Section>
          <Section title={t('vat.recon.matched', { n: result.matched.length })} tone="positive" count={result.matched.length}>
            <Table>
              <THead>
                <tr>
                  <TH>{t('vat.col.nsfp')}</TH>
                  <TH>{t('vat.recon.col.seller')}</TH>
                  <TH>{t('vat.col.document')}</TH>
                  <TH>{t('vat.recon.col.by')}</TH>
                  <TH align="right">{t('vat.recon.col.coretax')}</TH>
                  <TH align="right">{t('vat.recon.col.books')}</TH>
                </tr>
              </THead>
              <TBody>
                {result.matched.map((m) => (
                  <TR key={m.row}>
                    <TD mono>{m.nsfp || '–'}</TD>
                    <TD>
                      {m.seller_name || m.document.contact_name}
                      <span className="block font-mono text-[12px] text-ink-faint">{m.seller_tin}</span>
                    </TD>
                    <TD>
                      <DocLink businessId={businessId} path={m.document.path} className="font-mono text-[13px]">
                        {m.document.number}
                      </DocLink>
                    </TD>
                    <TD>
                      <span className="flex items-center gap-2 text-[13px] text-ink-dim">
                        {t(`vat.recon.by.${m.by}`)}
                        {m.amount_mismatch && <Badge tone="warning">{t('vat.recon.mismatch')}</Badge>}
                      </span>
                    </TD>
                    <TD align="right">
                      <Amount value={m.ppn} />
                    </TD>
                    <TD align="right">
                      <Amount value={m.document.ppn} />
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </Section>
        </div>
      )}
    </Card>
  )
}

function Total({ label, value, strong }: { label: string; value: string; strong?: boolean }) {
  return (
    <div className="flex flex-col gap-0.5">
      <dt className="text-[12px] text-ink-faint">{label}</dt>
      <dd>
        <Amount value={value} colorNegative className={strong ? 'text-[18px] font-semibold' : 'text-[18px]'} />
      </dd>
    </div>
  )
}

function Section({ title, help, tone, count, children }: { title: string; help?: string; tone: 'negative' | 'warning' | 'positive'; count: number; children: ReactNode }) {
  const t = useT()
  const dot = { negative: 'bg-negative', warning: 'bg-warning', positive: 'bg-positive' }[tone]
  return (
    <section className="flex flex-col gap-2">
      <div className="flex flex-col gap-0.5">
        <h3 className="flex items-center gap-2 text-[14px] font-semibold text-ink">
          <span className={`size-2 rounded-full ${count === 0 ? 'bg-border-strong' : dot}`} />
          {title}
        </h3>
        {help && count > 0 && <p className="text-[12px] leading-4 text-ink-dim">{help}</p>}
      </div>
      {count === 0 ? <p className="text-[13px] text-ink-faint">{t('vat.recon.empty')}</p> : <div className="overflow-hidden rounded-[10px] border border-border">{children}</div>}
    </section>
  )
}

function InputRows({ rows }: { rows: InputRow[] }) {
  const t = useT()
  const { locale } = useLocale()
  return (
    <Table>
      <THead>
        <tr>
          <TH className="w-16">{t('vat.upload.col.row')}</TH>
          <TH>{t('vat.col.nsfp')}</TH>
          <TH>{t('vat.recon.col.seller')}</TH>
          <TH className="w-28">{t('vat.col.date')}</TH>
          <TH align="right">{t('vat.ws.dpp')}</TH>
          <TH align="right">{t('vat.ws.ppn')}</TH>
        </tr>
      </THead>
      <TBody>
        {rows.map((r) => (
          <TR key={r.row}>
            <TD mono muted>
              {r.row}
            </TD>
            <TD mono>{r.nsfp || '–'}</TD>
            <TD>
              {r.seller_name || '–'}
              <span className="block font-mono text-[12px] text-ink-faint">{r.seller_tin}</span>
            </TD>
            <TD muted className="text-[13px]">
              {r.date ? formatDate(r.date, locale, 'medium') : '–'}
            </TD>
            <TD align="right">
              <Amount value={r.dpp} />
            </TD>
            <TD align="right">
              <Amount value={r.ppn} />
            </TD>
          </TR>
        ))}
      </TBody>
    </Table>
  )
}

function BookRows({ businessId, docs }: { businessId: string; docs: VatDoc[] }) {
  const t = useT()
  const { locale } = useLocale()
  return (
    <Table>
      <THead>
        <tr>
          <TH className="w-28">{t('vat.col.date')}</TH>
          <TH>{t('vat.col.document')}</TH>
          <TH>{t('vat.col.contact')}</TH>
          <TH>{t('vat.col.nsfp')}</TH>
          <TH align="right">{t('vat.col.creditable')}</TH>
        </tr>
      </THead>
      <TBody>
        {docs.map((d) => (
          <TR key={`${d.type}-${d.id}`}>
            <TD muted className="text-[13px]">
              {formatDate(d.date, locale, 'medium')}
            </TD>
            <TD>
              <DocLink businessId={businessId} path={d.path} className="font-mono text-[13px]">
                {d.number}
              </DocLink>
            </TD>
            <TD>
              {d.contact_name || '–'}
              {d.tax_id && <span className="block font-mono text-[12px] text-ink-faint">{d.tax_id}</span>}
            </TD>
            <TD mono muted>
              {d.nsfp || <span className="font-sans text-[13px] text-ink-faint">{t('vat.nsfp.none')}</span>}
            </TD>
            <TD align="right">
              <Amount value={d.creditable_ppn} />
            </TD>
          </TR>
        ))}
      </TBody>
    </Table>
  )
}
