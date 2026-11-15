import { createContext, useContext, useMemo } from 'react'
import { createFormatters, DEFAULT_TIME_ZONE, type Formatters } from './format'
import { useI18n } from './i18n-context'

/**
 * The IANA zone dates are read and written in (ROADMAP 2.9 rule 13, M7-T09):
 * the org's for a signed-in user's data, null while it is not known yet (no
 * date is then shown, and no wall-clock field filled or sent). Outside any
 * <TimeZoneProvider> (signed-out pages): the default.
 */
export const TimeZoneContext = createContext<string | null>(DEFAULT_TIME_ZONE)

/** The org's zone; null while it is not known yet. */
export function useTimeZone(): string | null {
  return useContext(TimeZoneContext)
}

/** Formatters for the active locale and the org time zone (instants render as a placeholder while it is unknown). */
export function useFormat(): Formatters {
  const { locale } = useI18n()
  const timeZone = useTimeZone()
  return useMemo(() => createFormatters(locale, timeZone), [locale, timeZone])
}

