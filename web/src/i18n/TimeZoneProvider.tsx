import { useMemo, type ReactNode } from 'react'
import { isValidTimeZone } from './format'
import { TimeZoneContext } from './time-zone'

interface TimeZoneProviderProps {
  /**
   * The org's IANA name such as `Africa/Casablanca`; undefined or null while
   * it is not known yet (a query in flight). An unknown name is not known
   * either: there is no silent fallback to another zone.
   */
  timeZone: string | null | undefined
  children: ReactNode
}

/** Supplies the org's time zone to useTimeZone() and useFormat() below it (M7-T09). */
export function TimeZoneProvider({ timeZone, children }: TimeZoneProviderProps) {
  const valid = useMemo(() => (timeZone && isValidTimeZone(timeZone) ? timeZone : null), [timeZone])
  return <TimeZoneContext.Provider value={valid}>{children}</TimeZoneContext.Provider>
}
