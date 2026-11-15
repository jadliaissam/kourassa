import type { ReactNode } from 'react'
import { SkeletonText } from '../ui/Skeleton'
import { useTimeZone } from './time-zone'

/**
 * Renders a form with wall-clock fields (`YYYY-MM-DDTHH:MM` in the org's
 * zone) once the org's zone is known; until then a placeholder
 * (`${testId}-zone-loading`), so no field is filled or sent in another zone
 * (M7-T09).
 */
export function WithTimeZone({ testId, children }: { testId: string; children: (timeZone: string) => ReactNode }) {
  const timeZone = useTimeZone()
  if (!timeZone) return <SkeletonText testId={`${testId}-zone-loading`} lines={2} />
  return <>{children(timeZone)}</>
}
