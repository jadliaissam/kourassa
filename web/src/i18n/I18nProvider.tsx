import { useCallback, useLayoutEffect, useMemo, useState, type ReactNode } from 'react'
import { I18nContext, type I18n } from './i18n-context'
import { applyDocumentLocale, detectLocale, writeLocaleCookie } from './locale'
import { DIRECTION, type Locale, type MessageKey } from './messages'
import { translate, type Params } from './translate'

interface I18nProviderProps {
  /** Starting locale; by default the saved cookie, then the browser's languages, then French. */
  initialLocale?: Locale
  children: ReactNode
}

/** Holds the active locale, keeps <html lang dir> in step with it and saves the choice in a cookie. */
export function I18nProvider({ initialLocale, children }: I18nProviderProps) {
  const [locale, setLocaleState] = useState<Locale>(() => initialLocale ?? detectLocale())

  // Layout effect: lang/dir change before the browser paints the new text.
  useLayoutEffect(() => {
    applyDocumentLocale(locale)
  }, [locale])

  const setLocale = useCallback((next: Locale) => {
    writeLocaleCookie(next)
    setLocaleState(next)
  }, [])

  const value = useMemo<I18n>(
    () => ({
      locale,
      dir: DIRECTION[locale],
      setLocale,
      t: (key: MessageKey, params?: Params) => translate(locale, key, params),
    }),
    [locale, setLocale],
  )

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}
