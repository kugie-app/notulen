import { useMutation } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Card, Checkbox, Combobox, DateInput, EmptyState, MoneyInput, Select, TextField, TotalRow } from '@notulen/ui'
import { api, biz, isApiError } from '../lib/api'
import { today } from '../lib/dates'
import { errorMessage, fieldErrors } from '../lib/errors'
import { useTaxes, useTaxGroups, useTransactionCodes, type CalcLine, type CalcRequest, type CalcResult } from '../lib/tax'

interface DraftLine {
  qty: string
  unit_price: string
  /** "t:<tax id>" or "g:<group id>" or "" for none */
  tax: string
}

const blank = (): DraftLine => ({ qty: '1', unit_price: '', tax: '' })

/** Try the server's tax engine: the same math invoices use. Nothing is saved. */
export function TaxCalculator({ businessId }: { businessId: string }) {
  const t = useT()
  const { locale } = useLocale()
  const codes = useTransactionCodes(businessId)
  const taxes = useTaxes(businessId)
  const groups = useTaxGroups(businessId)
  const [date, setDate] = useState(today())
  const [code, setCode] = useState('04')
  const [inclusive, setInclusive] = useState(false)
  const [lines, setLines] = useState<DraftLine[]>(() => [blank()])

  const taxOptions = useMemo(
    () => [
      ...(taxes.data ?? []).map((x) => ({ value: `t:${x.id}`, label: x.name, hint: x.code })),
      ...(groups.data ?? []).filter((g) => !g.is_archived).map((g) => ({ value: `g:${g.id}`, label: g.name, hint: g.code })),
    ],
    [taxes.data, groups.data],
  )
  const ppn12 = (taxes.data ?? []).find((x) => x.kind === 'PPN' && x.rate.startsWith('12'))

  const calc = useMutation({
    mutationFn: (body: CalcRequest) => api.post<CalcResult>(biz(businessId, '/tax/calculate'), body),
  })
  const run = () => {
    const body: CalcRequest = {
      date,
      prices_include_tax: inclusive,
      transaction_code: code,
      discount: { percent: '0', amount: '0' },
      lines: lines
        .filter((l) => l.unit_price !== '')
        .map(
          (l): CalcLine => ({
            qty: l.qty || '0',
            unit_price: l.unit_price,
            discount: { percent: '0', amount: '0' },
            tax_ids: l.tax.startsWith('t:') ? [l.tax.slice(2)] : [],
            tax_group_id: l.tax.startsWith('g:') ? l.tax.slice(2) : null,
          }),
        ),
    }
    calc.mutate(body)
  }
  const errs = fieldErrors(calc.error, t)
  const setLine = (i: number, patch: Partial<DraftLine>) => setLines((ls) => ls.map((l, j) => (j === i ? { ...l, ...patch } : l)))
  const r = calc.data

  return (
    <div className="grid grid-cols-[minmax(0,1fr)_340px] gap-6 max-[1180px]:grid-cols-1">
      <Card title={t('tax.calc.input')} padded>
        <div className="flex flex-col gap-4">
          <div className="grid grid-cols-[180px_1fr] gap-3">
            <DateInput label={t('tax.calc.date')} value={date} onChange={setDate} error={errs.date} />
            <Select
              label={t('tax.calc.code')}
              value={code}
              onChange={setCode}
              options={(codes.data?.codes ?? [{ code: '04', label: '04', label_en: '04', uses_other_base: true, ppn_not_collected: false }]).map((c) => ({
                value: c.code,
                label: `${c.code} · ${locale === 'en' ? c.label_en : c.label}`,
              }))}
              error={errs.transaction_code}
            />
          </div>
          <Checkbox checked={inclusive} onChange={setInclusive} label={t('tax.calc.inclusive')} />
          <div className="flex flex-col gap-2">
            <div className="grid grid-cols-[80px_1fr_1fr_auto] gap-2 text-[12px] font-medium text-ink-dim">
              <span>{t('tax.calc.qty')}</span>
              <span>{t('tax.calc.unitPrice')}</span>
              <span>{t('tax.calc.tax')}</span>
              <span className="w-14" />
            </div>
            {lines.map((l, i) => (
              <div key={i} className="grid grid-cols-[80px_1fr_1fr_auto] items-start gap-2">
                <TextField aria-label={t('tax.calc.qty')} numeric inputMode="decimal" value={l.qty} onChange={(e) => setLine(i, { qty: e.target.value.replace(',', '.').replace(/[^\d.]/g, '') })} error={errs[`lines.${i}.qty`]} />
                <MoneyInput aria-label={t('tax.calc.unitPrice')} value={l.unit_price} onChange={(v) => setLine(i, { unit_price: v })} error={errs[`lines.${i}.unit_price`]} />
                <Combobox
                  value={l.tax || null}
                  onChange={(v) => setLine(i, { tax: v ?? '' })}
                  options={taxOptions}
                  placeholder={t('tax.calc.noTax')}
                  error={errs[`lines.${i}.tax_ids`] ?? errs[`lines.${i}.tax_group_id`]}
                />
                <Button variant="ghost" size="sm" className="w-14" label={t('tax.calc.removeLine')} disabled={lines.length === 1} onClick={() => setLines((ls) => ls.filter((_, j) => j !== i))} />
              </div>
            ))}
            <div className="flex items-center gap-3">
              <Button variant="secondary" size="sm" label={t('tax.calc.addLine')} onClick={() => setLines((ls) => [...ls, { ...blank(), tax: ls[ls.length - 1]?.tax ?? '' }])} />
              {ppn12 && lines.every((l) => !l.tax) && (
                <button type="button" className="text-[12px] text-ink-dim hover:text-ink" onClick={() => setLines((ls) => ls.map((l) => ({ ...l, tax: `t:${ppn12.id}` })))}>
                  {t('tax.calc.usePpn', { name: ppn12.name })}
                </button>
              )}
            </div>
          </div>
          <div className="flex items-center gap-3">
            <Button label={t('tax.calc.run')} loading={calc.isPending} disabled={lines.every((l) => l.unit_price === '')} onClick={run} />
            {calc.error && !(isApiError(calc.error) && calc.error.isInvalid) && <p className="text-[13px] text-negative">{errorMessage(calc.error, t)}</p>}
          </div>
        </div>
      </Card>
      <Card title={t('tax.calc.result')} padded>
        {!r ? (
          <EmptyState className="py-8" title={t('tax.calc.empty')} description={t('tax.calc.empty.body')} />
        ) : (
          <div className="flex flex-col gap-2.5">
            <TotalRow label={t('tax.calc.subtotal')} value={<Amount value={r.subtotal} />} />
            <TotalRow label={t('tax.calc.dpp')} value={<Amount value={r.dpp} />} />
            {r.other_dpp !== r.dpp && <TotalRow label={t('tax.calc.otherDpp')} value={<Amount value={r.other_dpp} />} hint={t('tax.calc.otherDpp.hint')} />}
            <TotalRow label={t('tax.calc.ppn')} value={<Amount value={r.ppn} />} hint={r.ppn_not_collected ? t('tax.calc.notCollected') : undefined} />
            {Number(r.ppnbm) !== 0 && <TotalRow label={t('tax.calc.ppnbm')} value={<Amount value={r.ppnbm} />} />}
            <TotalRow emphasis label={t('tax.calc.total')} value={<Amount value={r.total} />} />
            {Number(r.withholding) !== 0 && <TotalRow label={t('tax.calc.withholding')} value={<Amount value={`-${r.withholding}`} />} hint={t('tax.calc.withholding.hint')} />}
            <TotalRow emphasis label={t('tax.calc.amountDue')} value={<Amount value={r.amount_due} />} />
            {(r.taxes ?? []).length > 0 && (
              <div className="mt-3 flex flex-col gap-1.5 border-t border-border pt-3">
                <p className="text-[12px] font-medium text-ink-dim">{t('tax.calc.breakdown')}</p>
                {(r.taxes ?? []).map((x) => (
                  <div key={x.tax_id} className="flex justify-between gap-3 text-[12px] text-ink-dim">
                    <span>
                      {x.code} · {t('tax.calc.base')} <Amount value={x.other_base !== '0' && x.other_base !== '0.00' ? x.other_base : x.base} symbol={false} />
                    </span>
                    <Amount value={x.amount} symbol={false} />
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </Card>
    </div>
  )
}
