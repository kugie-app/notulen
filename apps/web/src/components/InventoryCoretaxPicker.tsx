import { Combobox as HCombobox, ComboboxButton, ComboboxInput, ComboboxOption, ComboboxOptions } from '@headlessui/react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { cx, Description, ErrorText, Field, fieldBoxClasses, Label, Spinner } from '@notulen/ui'
import { useCoretaxCodes, type CoretaxKind } from '../lib/inventory'

/** Debounces a fast-changing value. */
export function useDebounced<T>(value: T, ms = 250): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const id = setTimeout(() => setV(value), ms)
    return () => clearTimeout(id)
  }, [value, ms])
  return v
}

const panel =
  'z-50 max-h-72 w-[max(var(--input-width),24rem)] overflow-auto rounded-[10px] border border-border bg-surface p-1.5 shadow-[var(--shadow-pop)] outline-none [--anchor-gap:4px] empty:invisible'
const row = 'flex cursor-default items-start gap-2 rounded-[6px] px-2.5 py-2 font-sans text-[13px] text-ink select-none data-[focus]:bg-raised'

/**
 * Searchable Coretax goods/service code, backed by the server list.
 * The saved code stays shown even when it is not in the current results.
 */
export function CoretaxCodePicker({
  businessId,
  kind,
  value,
  onChange,
  label,
  helper,
  error,
  disabled,
}: {
  businessId: string
  kind: CoretaxKind
  value: string
  onChange: (code: string) => void
  label?: ReactNode
  helper?: ReactNode
  error?: ReactNode
  disabled?: boolean
}) {
  const t = useT()
  const [query, setQuery] = useState('')
  const q = useDebounced(query.trim())
  const codes = useCoretaxCodes(businessId, kind, q)
  // Remember descriptions we have seen so the saved code keeps its label.
  const [known, setKnown] = useState<Map<string, string>>(() => new Map())
  useEffect(() => {
    if (!codes.data?.length) return
    setKnown((m) => {
      const next = new Map(m)
      for (const c of codes.data) next.set(c.code, c.description)
      return next
    })
  }, [codes.data])
  const options = useMemo(() => {
    const rows = codes.data ?? []
    if (value && !rows.some((c) => c.code === value)) return [{ code: value, description: known.get(value) ?? '' }, ...rows]
    return rows
  }, [codes.data, value, known])
  const display = (code: string | null) => (code ? `${code}${known.get(code) ? ` · ${known.get(code)}` : ''}` : '')

  return (
    <Field disabled={disabled}>
      {label && <Label>{label}</Label>}
      <HCombobox<string | null> value={value || null} onChange={(v) => onChange(v ?? '')} onClose={() => setQuery('')} disabled={disabled} immediate>
        <div className={fieldBoxClasses(Boolean(error))}>
          <ComboboxInput<string | null>
            className="min-w-0 flex-1 bg-transparent font-sans text-[14px] text-ink outline-none placeholder:text-ink-faint"
            displayValue={display}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('inventory.item.coretaxCode.search')}
          />
          {codes.isFetching && <Spinner size={14} />}
          {value && !disabled && (
            <button type="button" aria-label={t('inventory.item.coretaxCode.clear')} onClick={() => onChange('')} className="text-ink-faint hover:text-ink">
              <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden>
                <path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </button>
          )}
          <ComboboxButton aria-label={t('ui.select.open')} className="text-ink-faint">
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden>
              <path d="M4 6l4 4 4-4" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          </ComboboxButton>
        </div>
        <ComboboxOptions anchor="bottom start" className={panel}>
          {codes.error ? (
            <div className="px-2.5 py-2 font-sans text-[13px] text-negative">{t('error.loadFailed')}</div>
          ) : options.length === 0 ? (
            <div className="px-2.5 py-2 font-sans text-[13px] text-ink-faint">{codes.isPending ? t('common.loading') : t('ui.select.noResults')}</div>
          ) : (
            options.map((c) => (
              <ComboboxOption key={c.code} value={c.code} className={row}>
                {({ selected }) => (
                  <>
                    <span className="w-16 shrink-0 font-mono text-[12px] text-ink-dim">{c.code}</span>
                    <span className={cx('flex-1', selected && 'font-medium')}>{c.description || '–'}</span>
                  </>
                )}
              </ComboboxOption>
            ))
          )}
        </ComboboxOptions>
      </HCombobox>
      {error ? <ErrorText>{error}</ErrorText> : helper ? <Description>{helper}</Description> : null}
    </Field>
  )
}
