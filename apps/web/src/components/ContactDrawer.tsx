import { useEffect, useState, type ReactNode } from 'react'
import { hasKey, useLocale, useT, type TFunction } from '@notulen/i18n'
import { Button, Checkbox, Combobox, Drawer, Input, MoneyInput, Select, Switch, TextField, Textarea } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { contactKeys, contactToInput, defaultNitku, emptyContact, type Contact, type ContactInput, type ContactTab, type TaxIdType } from '../lib/contacts'
import { useAccountOptions } from '../lib/ledger'
import { useSave } from '../lib/mutation'
import { useConfirmClose } from '../lib/unsaved'
import { useTransactionCodes } from '../lib/tax'
import type { AccountRow } from '../lib/types'

const TAX_ID_TYPES: TaxIdType[] = ['NPWP', 'NIK', 'PASSPORT', 'OTHER']
const receivableOnly = (a: AccountRow) => a.category === 'receivable'
const payableOnly = (a: AccountRow) => a.category === 'payable' || a.category === 'credit_card'

/** Label for a Coretax transaction type (CTAS_INVOICE, IMPORT, ...). Unknown types show as sent. */
export function txTypeLabel(t: TFunction, type: string): string {
  const k = `contacts.txType.${type}`
  return hasKey(k) ? t(k) : type
}

function Section({ title, children }: { title: ReactNode; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-3 border-t border-border pt-5 first:border-t-0 first:pt-0">
      <h3 className="text-[14px] font-semibold text-ink">{title}</h3>
      {children}
    </section>
  )
}

function Row({ children }: { children: ReactNode }) {
  return <div className="flex gap-3 [&>*]:min-w-0 [&>*]:flex-1">{children}</div>
}

/** Editable list of strings (emails, phones). Field errors come keyed "<field>.<index>". */
function ListField({
  label,
  values,
  onChange,
  addLabel,
  type,
  errors,
  field,
}: {
  label: string
  values: string[]
  onChange: (v: string[]) => void
  addLabel: string
  type: 'email' | 'tel'
  errors: Record<string, string>
  field: string
}) {
  const t = useT()
  const list = values.length ? values : ['']
  return (
    <div className="flex flex-col gap-1.5">
      <p className="font-sans text-[13px] font-medium text-ink">{label}</p>
      {list.map((v, i) => (
        <div key={i} className="flex flex-col gap-1">
          <div className="flex items-center gap-2">
            <Input
              boxClassName="flex-1"
              type={type}
              value={v}
              aria-label={label}
              invalid={Boolean(errors[`${field}.${i}`])}
              onChange={(e) => onChange(list.map((x, j) => (j === i ? e.target.value : x)))}
            />
            {list.length > 1 && (
              <Button variant="ghost" size="sm" label={t('contacts.form.remove')} onClick={() => onChange(list.filter((_, j) => j !== i))} />
            )}
          </div>
          {errors[`${field}.${i}`] && <p className="text-[12px] text-negative">{errors[`${field}.${i}`]}</p>}
        </div>
      ))}
      <button type="button" className="self-start text-[13px] font-medium text-ink-dim hover:text-ink" onClick={() => onChange([...list, ''])}>
        + {addLabel}
      </button>
    </div>
  )
}

/** Create or edit a contact: identity, addresses, tax identity, defaults. */
export function ContactDrawer({
  businessId,
  open,
  onClose,
  contact,
  kind,
  onSaved,
}: {
  businessId: string
  open: boolean
  onClose: () => void
  /** The contact to edit; null to create */
  contact: Contact | null
  /** Preselected type for a new contact */
  kind?: ContactTab
  onSaved?: (c: Contact) => void
}) {
  const t = useT()
  const { locale } = useLocale()
  const [f, setF] = useState<ContactInput>(() => emptyContact(kind))
  useEffect(() => {
    if (!open) return
    setF(contact ? contactToInput(contact) : emptyContact(kind))
  }, [open, contact, kind])
  const leave = useConfirmClose(f, open, onClose)
  const set = <K extends keyof ContactInput>(k: K, v: ContactInput[K]) => setF((x) => ({ ...x, [k]: v }))

  const codes = useTransactionCodes(businessId)
  const ar = useAccountOptions(businessId, receivableOnly)
  const ap = useAccountOptions(businessId, payableOnly)

  const clean = (v: ContactInput): ContactInput => ({
    ...v,
    emails: v.emails.map((e) => e.trim()).filter(Boolean),
    phones: v.phones.map((p) => p.trim()).filter(Boolean),
    credit_limit: v.credit_limit || '0',
  })
  const create = useSave({
    mutationFn: (v: ContactInput, ctx) => api.post<Contact>(biz(businessId, '/contacts'), clean(v), ctx),
    invalidate: () => [contactKeys.all(businessId)],
    success: 'contacts.saved',
    quietCodes: ['code_taken'],
    onSuccess: (c) => {
      onClose()
      onSaved?.(c)
    },
  })
  const update = useSave({
    mutationFn: (v: ContactInput) => api.put<Contact>(biz(businessId, `/contacts/${contact!.id}`), clean(v)),
    optimistic: { queryKey: () => contactKeys.one(businessId, contact?.id ?? ''), update: (old, v) => (old ? { ...(old as Contact), ...clean(v) } : old) },
    invalidate: () => [contactKeys.all(businessId)],
    success: 'contacts.saved',
    quietCodes: ['code_taken'],
    onSuccess: (c) => {
      onClose()
      onSaved?.(c)
    },
  })
  const save = contact ? update : create
  const errs = save.fieldErrors
  const codeTaken = (save.error as { code?: string } | null)?.code === 'code_taken'

  const nitkuHint = f.nitku === '' ? defaultNitku(f.tax_id_type, f.tax_id_number) : ''
  const codeOptions = (codes.data?.codes ?? []).map((c) => ({ value: c.code, label: `${c.code} · ${locale === 'en' ? c.label_en : c.label}` }))
  const salesTypes = (codes.data?.sales_transaction_types ?? [f.sales_transaction_type]).map((x) => ({ value: x, label: txTypeLabel(t, x) }))
  const purchaseTypes = (codes.data?.purchase_transaction_types ?? [f.purchase_transaction_type]).map((x) => ({ value: x, label: txTypeLabel(t, x) }))
  const local = !f.is_foreign

  return (
    <Drawer
      open={open}
      onClose={leave.close}
      width={600}
      title={contact ? t('contacts.edit') : t('contacts.new')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={leave.close} />
          <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate(f)} />
        </>
      }
    >
      {leave.dialog}
      <form
        className="flex flex-col gap-6"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate(f)
        }}
      >
        <Section title={t('contacts.form.identity')}>
          <Row>
            <TextField label={t('contacts.name')} value={f.name} onChange={(e) => set('name', e.target.value)} error={errs.name} autoFocus />
            <TextField label={t('contacts.company')} value={f.company} onChange={(e) => set('company', e.target.value)} helper={t('contacts.company.help')} />
          </Row>
          <Row>
            <TextField
              label={t('contacts.code')}
              value={f.code}
              onChange={(e) => set('code', e.target.value)}
              placeholder={t('contacts.code.auto')}
              error={errs.code ?? (codeTaken ? t('error.contact_code_taken') : undefined)}
            />
            <div />
          </Row>
          <div className="flex flex-col gap-1.5">
            <p className="font-sans text-[13px] font-medium text-ink">{t('contacts.type')}</p>
            <div className="flex flex-wrap gap-5">
              <Checkbox checked={f.is_customer} onChange={(v) => set('is_customer', v)} label={t('contacts.type.customer')} />
              <Checkbox checked={f.is_supplier} onChange={(v) => set('is_supplier', v)} label={t('contacts.type.supplier')} />
              <Checkbox checked={f.is_employee} onChange={(v) => set('is_employee', v)} label={t('contacts.type.employee')} />
            </div>
            {errs.is_customer && <p className="text-[12px] text-negative">{errs.is_customer}</p>}
          </div>
          <Row>
            <ListField label={t('contacts.emails')} addLabel={t('contacts.emails.add')} type="email" values={f.emails} onChange={(v) => set('emails', v)} errors={errs} field="emails" />
            <ListField label={t('contacts.phones')} addLabel={t('contacts.phones.add')} type="tel" values={f.phones} onChange={(v) => set('phones', v)} errors={errs} field="phones" />
          </Row>
        </Section>

        <Section title={t('contacts.form.addresses')}>
          <Textarea label={t('contacts.billingAddress')} rows={2} value={f.billing_address} onChange={(e) => set('billing_address', e.target.value)} />
          <Row>
            <TextField label={t('contacts.city')} value={f.billing_city} onChange={(e) => set('billing_city', e.target.value)} />
            <TextField label={t('contacts.postalCode')} value={f.billing_postal_code} onChange={(e) => set('billing_postal_code', e.target.value)} />
          </Row>
          <Textarea label={t('contacts.shippingAddress')} rows={2} value={f.shipping_address} onChange={(e) => set('shipping_address', e.target.value)} helper={t('contacts.shippingAddress.help')} />
          <Row>
            <TextField label={t('contacts.city')} value={f.shipping_city} onChange={(e) => set('shipping_city', e.target.value)} />
            <TextField label={t('contacts.postalCode')} value={f.shipping_postal_code} onChange={(e) => set('shipping_postal_code', e.target.value)} />
          </Row>
        </Section>

        <Section title={t('contacts.form.tax')}>
          <div className="flex items-center justify-between gap-4 rounded-[8px] border border-border px-3.5 py-3">
            <div className="flex flex-col gap-0.5">
              <p className="text-[14px] font-medium text-ink">{t('contacts.foreign')}</p>
              <p className="text-[12px] leading-4 text-ink-dim">{t('contacts.foreign.help')}</p>
            </div>
            <Switch
              checked={f.is_foreign}
              label={t('contacts.foreign')}
              onChange={(v) => setF((x) => ({ ...x, is_foreign: v, tax_id_type: v ? 'OTHER' : 'NPWP', country_code: v ? (x.country_code === 'IDN' ? '' : x.country_code) : 'IDN', is_pkp: v ? false : x.is_pkp }))}
            />
          </div>
          {f.is_foreign ? (
            <Row>
              <TextField label={t('contacts.country')} value={f.country_code} maxLength={3} onChange={(e) => set('country_code', e.target.value.toUpperCase())} helper={t('contacts.country.help')} />
              <TextField label={t('contacts.foreignTaxId')} value={f.tax_id_number} onChange={(e) => set('tax_id_number', e.target.value)} error={errs.tax_id_number} />
            </Row>
          ) : (
            <>
              <Row>
                <Select<TaxIdType>
                  label={t('contacts.taxIdType')}
                  value={f.tax_id_type}
                  onChange={(v) => set('tax_id_type', v)}
                  options={TAX_ID_TYPES.map((x) => ({ value: x, label: t(`contacts.taxIdType.${x}`) }))}
                  error={errs.tax_id_type}
                />
                <TextField label={t('contacts.taxIdNumber')} numeric value={f.tax_id_number} onChange={(e) => set('tax_id_number', e.target.value)} error={errs.tax_id_number} helper={t(`contacts.taxIdNumber.help.${f.tax_id_type}`)} />
              </Row>
              <Row>
                <TextField label={t('contacts.taxpayerName')} value={f.taxpayer_name} onChange={(e) => set('taxpayer_name', e.target.value)} helper={t('contacts.taxpayerName.help')} />
                <TextField
                  label={t('contacts.nitku')}
                  numeric
                  value={f.nitku}
                  onChange={(e) => set('nitku', e.target.value)}
                  error={errs.nitku}
                  helper={nitkuHint ? t('contacts.nitku.auto', { nitku: nitkuHint }) : t('contacts.nitku.help')}
                />
              </Row>
              <Row>
                <TextField label={t('contacts.nppkp')} value={f.nppkp} onChange={(e) => set('nppkp', e.target.value)} />
                <div className="flex items-end pb-2">
                  <Checkbox checked={f.is_pkp} onChange={(v) => set('is_pkp', v)} label={t('contacts.isPkp')} description={t('contacts.isPkp.help')} />
                </div>
              </Row>
              <Checkbox checked={f.tax_address_same} onChange={(v) => set('tax_address_same', v)} label={t('contacts.taxAddressSame')} />
              {!f.tax_address_same && <Textarea label={t('contacts.taxAddress')} rows={2} value={f.tax_address} onChange={(e) => set('tax_address', e.target.value)} />}
            </>
          )}
        </Section>

        <Section title={t('contacts.form.defaults')}>
          {f.is_customer && (
            <Row>
              <Select label={t('contacts.salesType')} value={f.sales_transaction_type} onChange={(v) => set('sales_transaction_type', v)} options={salesTypes} error={errs.sales_transaction_type} />
              {local && <Select label={t('contacts.salesCode')} value={f.sales_transaction_code} onChange={(v) => set('sales_transaction_code', v)} options={codeOptions} error={errs.sales_transaction_code} />}
            </Row>
          )}
          {f.is_supplier && (
            <Row>
              <Select label={t('contacts.purchaseType')} value={f.purchase_transaction_type} onChange={(v) => set('purchase_transaction_type', v)} options={purchaseTypes} error={errs.purchase_transaction_type} />
              {local && <Select label={t('contacts.purchaseCode')} value={f.purchase_transaction_code} onChange={(v) => set('purchase_transaction_code', v)} options={codeOptions} error={errs.purchase_transaction_code} />}
            </Row>
          )}
          {f.is_supplier && (
            <Checkbox
              checked={f.requires_invoice_number}
              onChange={(v) => set('requires_invoice_number', v)}
              label={t('contacts.requiresInvoiceNumber')}
              description={t('contacts.requiresInvoiceNumber.help')}
            />
          )}
          <Checkbox checked={f.prices_include_tax} onChange={(v) => set('prices_include_tax', v)} label={t('contacts.pricesIncludeTax')} description={t('contacts.pricesIncludeTax.help')} />
          <Row>
            <TextField
              label={t('contacts.paymentTerms')}
              numeric
              inputMode="numeric"
              value={String(f.payment_terms_days)}
              onChange={(e) => set('payment_terms_days', Number(e.target.value.replace(/\D/g, '')) || 0)}
              end={<span className="text-[13px] text-ink-faint">{t('contacts.days')}</span>}
              error={errs.payment_terms_days}
            />
            <MoneyInput label={t('contacts.creditLimit')} value={f.credit_limit} onChange={(v) => set('credit_limit', v)} helper={t('contacts.creditLimit.help')} error={errs.credit_limit} />
          </Row>
          {(f.is_customer || f.is_supplier) && (
            <Row>
              {f.is_customer ? (
                <Combobox label={t('contacts.arAccount')} value={f.ar_account_id} onChange={(v) => set('ar_account_id', v)} options={ar.options} placeholder={t('contacts.account.default')} error={errs.ar_account_id} />
              ) : (
                <div />
              )}
              {f.is_supplier ? (
                <Combobox label={t('contacts.apAccount')} value={f.ap_account_id} onChange={(v) => set('ap_account_id', v)} options={ap.options} placeholder={t('contacts.account.default')} error={errs.ap_account_id} />
              ) : (
                <div />
              )}
            </Row>
          )}
          {(f.ar_account_id || f.ap_account_id) && (
            <button
              type="button"
              className="self-start text-[12px] text-ink-dim hover:text-ink"
              onClick={() => setF((x) => ({ ...x, ar_account_id: null, ap_account_id: null }))}
            >
              {t('contacts.account.reset')}
            </button>
          )}
        </Section>

        <Section title={t('contacts.notes')}>
          <Textarea rows={3} aria-label={t('contacts.notes')} value={f.notes} onChange={(e) => set('notes', e.target.value)} />
        </Section>
        <button type="submit" className="hidden" />
      </form>
    </Drawer>
  )
}
