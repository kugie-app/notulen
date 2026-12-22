import { useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { Button, Checkbox, Combobox, ContactOption, Dialog, Select, TextField, Textarea } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { contactKeys, contactKind, contactToInput, emptyContact, taxIdLine, useContactOptions, useContacts, type Contact, type TaxIdType } from '../../lib/contacts'
import { cacheContact, sameName } from '../../lib/created'
import { errorMessage } from '../../lib/errors'
import { can } from '../../lib/grants'
import { useSave } from '../../lib/mutation'
import { useBusiness } from '../../lib/queries'
import { Notice } from '../AuthLayout'

type Kind = 'customer' | 'supplier' | 'all'

/** Contact select. A contact that isn't listed yet can be created without leaving the form. */
export function ContactPicker({
  businessId,
  kind,
  canCreate = true,
  value,
  onChange,
  label,
  placeholder,
  error,
  helper,
  disabled,
  className,
}: {
  businessId: string
  kind: Kind
  canCreate?: boolean
  value: string | null | undefined
  /** contact comes along so a just created one works before the lists refresh */
  onChange: (id: string | null, contact?: Contact) => void
  label?: ReactNode
  placeholder?: string
  error?: string
  helper?: ReactNode
  disabled?: boolean
  className?: string
}) {
  const t = useT()
  const contacts = useContactOptions(businessId, kind)
  const grants = useBusiness(businessId).data?.grants
  const allowed = canCreate && can(grants, 'contacts', 'create')
  const [name, setName] = useState<string | null>(null)
  const key = kind === 'all' ? 'contact' : kind
  return (
    <>
      <Combobox
        className={className}
        label={label}
        value={value}
        options={contacts.options}
        placeholder={placeholder}
        error={error}
        helper={helper}
        disabled={disabled}
        onChange={(v) => onChange(v, v ? contacts.byId.get(v) : undefined)}
        renderOption={
          kind === 'supplier'
            ? (o, { focus }) => {
                const c = contacts.byId.get(o.value)
                return <ContactOption name={o.label} type={c ? contactKind(c) : 'supplier'} taxId={c ? taxIdLine(c) : undefined} selected={focus} />
              }
            : undefined
        }
        create={allowed ? { label: (q) => (q ? t(`create.${key}.named`, { name: q }) : t(`create.${key}`)), onCreate: setName } : undefined}
      />
      {name !== null && (
        <QuickContactDialog
          businessId={businessId}
          kind={kind}
          name={name}
          onClose={() => setName(null)}
          onDone={(c) => {
            setName(null)
            onChange(c.id, c)
          }}
        />
      )}
    </>
  )
}

const TAX_ID_TYPES: TaxIdType[] = ['NPWP', 'NIK']

function QuickContactDialog({ businessId, kind, name: initial, onClose, onDone }: { businessId: string; kind: Kind; name: string; onClose: () => void; onDone: (c: Contact) => void }) {
  const t = useT()
  const qc = useQueryClient()
  const grants = useBusiness(businessId).data?.grants
  const all = useContacts(businessId)
  const [f, setF] = useState({ name: initial, email: '', phone: '', address: '', taxType: 'NPWP' as TaxIdType, taxNumber: '', customer: kind !== 'supplier', supplier: kind === 'supplier' })
  const set = (p: Partial<typeof f>) => setF((x) => ({ ...x, ...p }))
  const done = (c: Contact) => {
    cacheContact(qc, businessId, c)
    onDone(c)
  }
  const save = useSave({
    mutationFn: (_: void, ctx) =>
      api.post<Contact>(
        biz(businessId, '/contacts'),
        {
          ...emptyContact('all'),
          name: f.name.trim(),
          is_customer: f.customer,
          is_supplier: f.supplier,
          emails: f.email.trim() ? [f.email.trim()] : [],
          phones: f.phone.trim() ? [f.phone.trim()] : [],
          billing_address: f.address,
          tax_id_type: f.taxType,
          tax_id_number: f.taxNumber,
          credit_limit: '0',
        },
        ctx,
      ),
    invalidate: () => [contactKeys.all(businessId)],
    success: 'contacts.saved',
    onSuccess: done,
  })
  // The name may exist under the other role: a supplier who now buys, say.
  const twin = sameName(all.data ?? [], f.name)
  const fits = twin && (kind === 'all' || (kind === 'customer' ? twin.is_customer : twin.is_supplier))
  const reuse = useSave({
    mutationFn: (c: Contact) => api.put<Contact>(biz(businessId, `/contacts/${c.id}`), { ...contactToInput(c), ...(kind === 'supplier' ? { is_supplier: true } : { is_customer: true }) }),
    invalidate: () => [contactKeys.all(businessId)],
    success: 'contacts.saved',
    inlineFieldErrors: false,
    onSuccess: done,
  })
  const fe = save.fieldErrors
  const ready = Boolean(f.name.trim()) && !save.isPending && !reuse.isPending
  return (
    <Dialog
      open
      onClose={onClose}
      title={t(kind === 'all' ? 'create.contact' : `create.${kind}`)}
      description={t('create.contact.note')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('create.submit')} disabled={!ready} loading={save.isPending} onClick={() => save.mutate()} />
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          // React bubbles this through the portal to the document's own form.
          e.preventDefault()
          e.stopPropagation()
          if (ready) save.mutate()
        }}
      >
        <TextField label={t('contacts.name')} value={f.name} onChange={(e) => set({ name: e.target.value })} error={fe.name} autoFocus />
        {twin && (fits || can(grants, 'contacts', 'edit')) && (
          <div className="flex items-center gap-3 rounded-[8px] bg-warning-tint px-4 py-3">
            <p className="flex-1 text-[13px] leading-[18px] text-ink">{t('create.contact.exists', { name: twin.name, code: twin.code })}</p>
            <Button size="sm" variant="secondary" label={t('create.contact.useExisting')} loading={reuse.isPending} onClick={() => (fits ? onDone(twin) : reuse.mutate(twin))} />
          </div>
        )}
        {kind === 'all' && (
          <div className="flex gap-5">
            <Checkbox checked={f.customer} onChange={(v) => set({ customer: v })} label={t('contacts.type.customer')} />
            <Checkbox checked={f.supplier} onChange={(v) => set({ supplier: v })} label={t('contacts.type.supplier')} />
          </div>
        )}
        {fe.is_customer && <p className="text-[12px] text-negative">{fe.is_customer}</p>}
        <div className="grid grid-cols-2 gap-3">
          <TextField label={t('create.contact.email')} type="email" value={f.email} onChange={(e) => set({ email: e.target.value })} error={fe['emails.0']} />
          <TextField label={t('create.contact.phone')} type="tel" value={f.phone} onChange={(e) => set({ phone: e.target.value })} error={fe['phones.0']} />
        </div>
        <div className="grid grid-cols-[130px_1fr] gap-3">
          <Select<TaxIdType> label={t('contacts.taxIdType')} value={f.taxType} onChange={(v) => set({ taxType: v })} options={TAX_ID_TYPES.map((x) => ({ value: x, label: t(`contacts.taxIdType.${x}`) }))} />
          <TextField label={t('contacts.taxIdNumber')} numeric value={f.taxNumber} onChange={(e) => set({ taxNumber: e.target.value })} error={fe.tax_id_number} />
        </div>
        <Textarea label={t('contacts.billingAddress')} rows={2} value={f.address} onChange={(e) => set({ address: e.target.value })} />
        {save.error && Object.keys(fe).length === 0 ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
        <button type="submit" className="hidden" />
      </form>
    </Dialog>
  )
}
