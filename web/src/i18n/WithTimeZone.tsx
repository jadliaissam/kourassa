import type { ReactNode } from 'react'
import { Button } from '../ui/Button'
import { SkeletonText } from '../ui/Skeleton'
import { useI18n } from './i18n-context'
import { useTimeZone, useTimeZoneStatus } from './time-zone'

/**
 * Renders a form with wall-clock fields (`YYYY-MM-DDTHH:MM` in the org's
 * zone) once the org's zone is known; until then a placeholder
 * (`${testId}-zone-loading`), so no field is filled or sent in another zone
 * (M7-T09). When the zone could not be loaded: a message and a retry
 * (`${testId}-zone-failed`, `-zone-retry`) instead of waiting for good.
 */
export function WithTimeZone({ testId, children }: { testId: string; children: (timeZone: string) => ReactNode }) {
  const { t } = useI18n()
  const timeZone = useTimeZone()
  const status = useTimeZoneStatus()
  if (timeZone) return <>{children(timeZone)}</>
  if (status.failed) {
    return (
      <div data-testid={`${testId}-zone-failed`} role="alert" className="flex flex-wrap items-center gap-2 rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg">
        <span data-testid={`${testId}-zone-failed-text`} className="min-w-0 flex-1">
          {t('timeZone.failed')}
        </span>
        <Button testId={`${testId}-zone-retry`} size="sm" variant="secondary" onClick={status.retry}>
          {t('timeZone.retry')}
        </Button>
      </div>
    )
  }
  return <SkeletonText testId={`${testId}-zone-loading`} lines={2} />
}
