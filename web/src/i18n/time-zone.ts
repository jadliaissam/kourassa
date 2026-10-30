import { createContext, useContext, useMemo } from 'react'
import { createFormatters, DEFAULT_TIME_ZONE, type Formatters } from './format'
import { useI18n } from './i18n-context'

/** The org's IANA time zone; the default applies outside any <TimeZoneProvider>. */
export const TimeZoneContext = createContext<string>(DEFAULT_TIME_ZONE)

export function useTimeZone(): string {
  return useContext(TimeZoneContext)
}

/** Formatters for the active locale and the org time zone. */
export function useFormat(): Formatters {
  const { locale } = useI18n()
  const timeZone = useTimeZone()
  return useMemo(() => createFormatters(locale, timeZone), [locale, timeZone])
}
