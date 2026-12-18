import {
  Combobox as HCombobox,
  ComboboxButton,
  ComboboxInput,
  ComboboxOption,
  ComboboxOptions,
  Listbox,
  ListboxButton,
  ListboxOption,
  ListboxOptions,
} from '@headlessui/react'
import { useMemo, useState, type ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { cx } from '../lib/cx'
import { Description, ErrorText, Field, fieldBoxClasses, Label } from './Field'

export interface SelectOption<V extends string = string> {
  value: V
  label: string
  /** Second line or right-hand hint, e.g. an account code */
  hint?: string
  disabled?: boolean
}

const Chevron = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden className="shrink-0">
    <path d="M5 6.5l3 3 3-3" stroke="#6D6C6B" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
  </svg>
)

const optionsPanel =
  'z-50 max-h-72 w-[var(--button-width)] min-w-48 overflow-auto rounded-[10px] border border-border bg-surface p-1.5 shadow-[var(--shadow-pop)] outline-none [--anchor-gap:4px] empty:invisible'
const optionRow =
  'flex cursor-default items-center gap-2 rounded-[6px] px-2.5 py-2 font-sans text-[13px] text-ink select-none data-[focus]:bg-raised data-[disabled]:opacity-50'

/** Single select built on Headless UI Listbox, styled as Paper's Input with an end chevron. */
export function Select<V extends string = string>({
  value,
  onChange,
  options,
  label,
  helper,
  error,
  placeholder,
  disabled,
  className,
  name,
}: {
  value: V | null | undefined
  onChange: (v: V) => void
  options: SelectOption<V>[]
  label?: ReactNode
  helper?: ReactNode
  error?: ReactNode
  placeholder?: string
  disabled?: boolean
  className?: string
  name?: string
}) {
  const selected = options.find((o) => o.value === value)
  return (
    <Field className={className} disabled={disabled}>
      {label && <Label>{label}</Label>}
      <Listbox value={value ?? null} onChange={(v: V | null) => v !== null && onChange(v)} disabled={disabled} name={name}>
        <ListboxButton className={cx(fieldBoxClasses(Boolean(error)), 'w-full text-left outline-none data-[focus]:border-carbon data-[focus]:shadow-[0_0_0_3px_var(--color-focus)]')}>
          <span className={cx('min-w-0 flex-1 truncate font-sans text-[14px]', selected ? 'text-ink' : 'text-ink-faint')}>{selected?.label ?? placeholder ?? ''}</span>
          <Chevron />
        </ListboxButton>
        <ListboxOptions anchor="bottom start" className={optionsPanel}>
          {options.map((o) => (
            <ListboxOption key={o.value} value={o.value} disabled={o.disabled} className={cx(optionRow, 'data-[selected]:font-medium')}>
              <span className="flex-1 truncate">{o.label}</span>
              {o.hint && <span className="font-mono text-[12px] text-ink-faint">{o.hint}</span>}
            </ListboxOption>
          ))}
        </ListboxOptions>
      </Listbox>
      {error ? <ErrorText>{error}</ErrorText> : helper ? <Description>{helper}</Description> : null}
    </Field>
  )
}

/** Searchable select built on Headless UI Combobox. Filters on label and hint. */
export function Combobox<V extends string = string>({
  value,
  onChange,
  options,
  label,
  helper,
  error,
  placeholder,
  disabled,
  className,
  renderOption,
  compact,
}: {
  value: V | null | undefined
  onChange: (v: V | null) => void
  options: SelectOption<V>[]
  label?: ReactNode
  helper?: ReactNode
  error?: ReactNode
  placeholder?: string
  disabled?: boolean
  className?: string
  renderOption?: (o: SelectOption<V>, state: { focus: boolean; selected: boolean }) => ReactNode
  /** No label row and a borderless box, for use inside table cells */
  compact?: boolean
}) {
  const t = useT()
  const [query, setQuery] = useState('')
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return options
    return options.filter((o) => o.label.toLowerCase().includes(q) || (o.hint ?? '').toLowerCase().includes(q))
  }, [options, query])
  const byValue = useMemo(() => new Map(options.map((o) => [o.value, o])), [options])
  return (
    <Field className={className} disabled={disabled}>
      {label && <Label>{label}</Label>}
      <HCombobox value={value ?? null} onChange={(v: V | null) => onChange(v)} onClose={() => setQuery('')} disabled={disabled} immediate>
        <div className={cx(fieldBoxClasses(Boolean(error)), compact && 'h-8 border-transparent bg-transparent px-2 hover:border-border')}>
          <ComboboxInput
            className="min-w-0 flex-1 bg-transparent font-sans text-[14px] text-ink outline-none placeholder:text-ink-faint"
            displayValue={(v: V | null) => (v ? (byValue.get(v)?.label ?? '') : '')}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={placeholder}
          />
          <ComboboxButton aria-label={t('ui.select.open')}>
            <Chevron />
          </ComboboxButton>
        </div>
        <ComboboxOptions anchor="bottom start" className={cx(optionsPanel, 'w-[max(var(--input-width),16rem)]')}>
          {filtered.length === 0 ? (
            <div className="px-2.5 py-2 font-sans text-[13px] text-ink-faint">{t('ui.select.noResults')}</div>
          ) : (
            filtered.map((o) => (
              <ComboboxOption key={o.value} value={o.value} disabled={o.disabled} className={optionRow}>
                {({ focus, selected }) =>
                  renderOption ? (
                    <>{renderOption(o, { focus, selected })}</>
                  ) : (
                    <>
                      {o.hint && <span className="w-16 shrink-0 font-mono text-[12px] text-ink-dim">{o.hint}</span>}
                      <span className={cx('flex-1 truncate', selected && 'font-medium')}>{o.label}</span>
                    </>
                  )
                }
              </ComboboxOption>
            ))
          )}
        </ComboboxOptions>
      </HCombobox>
      {error ? <ErrorText>{error}</ErrorText> : helper ? <Description>{helper}</Description> : null}
    </Field>
  )
}
