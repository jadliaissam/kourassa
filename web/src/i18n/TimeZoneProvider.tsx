import { useMemo, type ReactNode } from 'react'
import { DEFAULT_TIME_ZONE, isValidTimeZone } from './format'
import { TimeZoneContext } from './time-zone'

interface TimeZoneProviderProps {
  /** IANA name such as `Africa/Casablanca`; an unknown name falls back to the default. */
  timeZone?: string
  children: ReactNode
}

/**
 * Supplies the org time zone to useFormat(). Until orgs exist (M0-T10) the app
 * mounts it with no value, so the default applies; T10 passes `org.timezone`.
 */
export function TimeZoneProvider({ timeZone = DEFAULT_TIME_ZONE, children }: TimeZoneProviderProps) {
  const valid = useMemo(() => (isValidTimeZone(timeZone) ? timeZone : DEFAULT_TIME_ZONE), [timeZone])
  return <TimeZoneContext.Provider value={valid}>{children}</TimeZoneContext.Provider>
}
