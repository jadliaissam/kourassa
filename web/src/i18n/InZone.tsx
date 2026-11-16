import type { ReactNode } from 'react'
import type { Formatters } from './format'
import { useFormat } from './time-zone'
import { TimeZoneProvider } from './TimeZoneProvider'

function Inner({ children }: { children: (fmt: Formatters) => ReactNode }) {
  return <>{children(useFormat())}</>
}

/**
 * One row of an admin list spanning orgs (M7-T09): its dates in its org's
 * zone (`timeZone`); a row without an org (`undefined`) keeps the
 * surrounding zone, the console's.
 */
export function InZone({ timeZone, children }: { timeZone: string | null | undefined; children: (fmt: Formatters) => ReactNode }) {
  if (timeZone === undefined) return <Inner>{children}</Inner>
  return (
    <TimeZoneProvider timeZone={timeZone}>
      <Inner>{children}</Inner>
    </TimeZoneProvider>
  )
}
