import { createContext, useContext } from 'react'
import type { Locale } from './messages'
import type { TranslateFn } from './translate'

export interface I18n {
  locale: Locale
  dir: 'ltr' | 'rtl'
  /** Switches the language: re-renders, updates <html lang dir> and saves the cookie. */
  setLocale: (locale: Locale) => void
  t: TranslateFn
}

export const I18nContext = createContext<I18n | null>(null)

/** The locale, `t()` and `setLocale` of the nearest <I18nProvider>. */
export function useI18n(): I18n {
  const i18n = useContext(I18nContext)
  if (!i18n) throw new Error('useI18n must be used inside <I18nProvider>')
  return i18n
}
