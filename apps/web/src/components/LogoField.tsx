import { useRef, useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, cx } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { useSave } from '../lib/mutation'
import { qk } from '../lib/queries'
import type { BusinessProfile } from '../lib/types'

/** The business logo: preview, upload (picker or drop), replace and remove. */
export function LogoField({ businessId, business, editable }: { businessId: string; business: BusinessProfile; editable: boolean }) {
  const t = useT()
  const input = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)
  const upload = useSave({
    mutationFn: (file: File) => {
      const form = new FormData()
      form.append('file', file)
      return api.put<BusinessProfile>(biz(businessId, '/logo'), form)
    },
    invalidate: () => [qk.business(businessId), qk.me],
    success: 'settings.logo.saved',
  })
  const remove = useSave({
    mutationFn: () => api.delete<BusinessProfile>(biz(businessId, '/logo')),
    invalidate: () => [qk.business(businessId), qk.me],
    success: 'settings.logo.removed',
  })
  const pick = (f: File | undefined) => {
    if (f) upload.mutate(f)
  }
  const has = Boolean(business.logo_key)
  return (
    <div className="flex items-center gap-4">
      <div
        onDragOver={(e) => {
          if (!editable) return
          e.preventDefault()
          setOver(true)
        }}
        onDragLeave={() => setOver(false)}
        onDrop={(e) => {
          e.preventDefault()
          setOver(false)
          if (editable) pick(e.dataTransfer.files[0])
        }}
        className={cx(
          'flex size-20 shrink-0 items-center justify-center overflow-hidden rounded-[10px] border bg-surface',
          over ? 'border-carbon border-dashed' : has ? 'border-border' : 'border-border-strong border-dashed',
        )}
      >
        {has && business.logo_url ? (
          <img src={business.logo_url} alt={t('settings.logo')} className="max-h-full max-w-full object-contain p-2" />
        ) : (
          <span className="px-2 text-center text-[11px] leading-tight text-ink-faint">{over ? t('settings.logo.drop') : business.name.slice(0, 2).toUpperCase()}</span>
        )}
      </div>
      <div className="flex flex-col gap-2">
        {editable && (
          <div className="flex gap-2">
            <Button size="sm" variant="secondary" label={has ? t('settings.logo.replace') : t('settings.logo.upload')} loading={upload.isPending} onClick={() => input.current?.click()} />
            {has && <Button size="sm" variant="ghost" label={t('settings.logo.remove')} loading={remove.isPending} onClick={() => remove.mutate()} />}
          </div>
        )}
        <p className="text-[12px] text-ink-faint">{t('settings.logo.help')}</p>
        {upload.fieldErrors.file && <p className="text-[12px] text-negative">{upload.fieldErrors.file}</p>}
      </div>
      <input
        ref={input}
        type="file"
        accept="image/png,image/jpeg"
        className="hidden"
        onChange={(e) => {
          pick(e.target.files?.[0])
          e.target.value = ''
        }}
      />
    </div>
  )
}
