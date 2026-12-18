import { useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Button, Dialog, Select, Textarea, TextField } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { errorMessage } from '../../lib/errors'
import { useSave } from '../../lib/mutation'
import { purKeys } from '../../lib/purchases'
import { Notice } from '../AuthLayout'

const splitEmails = (s: string) =>
  s
    .split(/[,;\s]+/)
    .map((x) => x.trim())
    .filter(Boolean)

/** "Kirim email" for a purchase order: to, cc, message and the PDF language. */
export function EmailOrderButton({ businessId, orderId, defaultTo }: { businessId: string; orderId: string; defaultTo: string[] }) {
  const t = useT()
  const { locale } = useLocale()
  const [open, setOpen] = useState(false)
  const [to, setTo] = useState(defaultTo.join(', '))
  const [cc, setCc] = useState('')
  const [message, setMessage] = useState('')
  const [lang, setLang] = useState<string>(locale)
  const send = useSave({
    mutationFn: (_: void, ctx) => api.post(biz(businessId, `/purchase-orders/${orderId}/email`), { to: splitEmails(to), cc: splitEmails(cc), message, lang }, ctx),
    invalidate: () => [purKeys.all(businessId)],
    success: 'purchases.email.sent',
    onSuccess: () => setOpen(false),
  })
  const fe = send.fieldErrors
  return (
    <>
      <Button variant="secondary" size="sm" label={t('purchases.email')} onClick={() => (send.reset(), setTo(defaultTo.join(', ')), setOpen(true))} />
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        title={t('purchases.email.title')}
        description={t('purchases.email.desc')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setOpen(false)} />
            <Button label={t('purchases.email.send')} loading={send.isPending} disabled={splitEmails(to).length === 0} onClick={() => send.mutate()} />
          </>
        }
      >
        <TextField label={t('purchases.email.to')} value={to} onChange={(e) => setTo(e.target.value)} error={fe.to ?? fe['to.0']} helper={t('purchases.email.multi')} />
        <TextField label={t('purchases.email.cc')} value={cc} onChange={(e) => setCc(e.target.value)} error={fe.cc ?? fe['cc.0']} />
        <Textarea label={t('purchases.email.message')} value={message} onChange={(e) => setMessage(e.target.value)} rows={4} />
        <Select label={t('purchases.email.lang')} value={lang} onChange={setLang} options={[{ value: 'id', label: 'Bahasa Indonesia' }, { value: 'en', label: 'English' }]} />
        {send.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(send.error, t)}</Notice> : null}
      </Dialog>
    </>
  )
}
