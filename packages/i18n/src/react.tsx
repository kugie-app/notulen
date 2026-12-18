import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react'
import { createT, isLocale, LOCALES, type Locale, type TFunction } from './core'

const STORAGE_KEY = 'notulen.locale'

interface I18nValue {
  locale: Locale
  setLocale: (l: Locale) => void
  t: TFunction
}

const I18nContext = createContext<I18nValue | null>(null)

/** Reads the locale saved in this browser, falling back to the browser language, then Indonesian. */
export function storedLocale(): Locale {
  try {
    const v = globalThis.localStorage?.getItem(STORAGE_KEY)
    if (isLocale(v)) return v
  } catch {
    /* storage blocked */
  }
  const nav = globalThis.navigator?.language?.slice(0, 2)
  return nav === 'en' ? 'en' : 'id'
}

function persist(l: Locale) {
  try {
    globalThis.localStorage?.setItem(STORAGE_KEY, l)
  } catch {
    /* storage blocked */
  }
  if (typeof document !== 'undefined') document.documentElement.lang = l
}

export function I18nProvider({
  initialLocale,
  onLocaleChange,
  children,
}: {
  initialLocale?: Locale
  /** Called after the user switches language, e.g. to save it on the account. */
  onLocaleChange?: (l: Locale) => void
  children: ReactNode
}) {
  const [locale, setLocaleState] = useState<Locale>(() => initialLocale ?? storedLocale())
  const setLocale = useCallback(
    (l: Locale) => {
      if (!LOCALES.includes(l)) return
      persist(l)
      setLocaleState(l)
      onLocaleChange?.(l)
    },
    [onLocaleChange],
  )
  const value = useMemo<I18nValue>(() => ({ locale, setLocale, t: createT(locale) }), [locale, setLocale])
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

function useI18n(): I18nValue {
  const v = useContext(I18nContext)
  if (!v) {
    // Outside a provider (tests, isolated components): Indonesian, read-only.
    return { locale: 'id', setLocale: () => {}, t: createT('id') }
  }
  return v
}

/** The translate function for the current locale: t('nav.dashboard'), t('x.y', { n: 3 }). */
export function useT(): TFunction {
  return useI18n().t
}

export function useLocale(): { locale: Locale; setLocale: (l: Locale) => void } {
  const { locale, setLocale } = useI18n()
  return { locale, setLocale }
}
