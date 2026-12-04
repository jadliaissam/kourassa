// "Mes points" (M11-T01b; docs/specs/engagement.md): the student's own total
// and the events behind it, on their class page, only while the class has
// points on (absent when off). Never a classmate's number; never in grades.
import type { UseQueryResult } from '@tanstack/react-query'
import { useI18n } from '../i18n/i18n-context'
import type { MyEngagement } from '../auth/student-engagement-api'
import { Card } from '../ui/Card'
import { EngagementBreakdown } from './EngagementBreakdown'

export function MyPoints({ data }: { data: UseQueryResult<MyEngagement> }) {
  const { t } = useI18n()
  const e = data.data
  if (!e?.enabled || e.total === undefined) return null
  const lines = e.breakdown ?? []
  return (
    <Card testId="student-points" as="section" aria-labelledby="student-points-title" className="mb-4 flex flex-col gap-2">
      <div data-testid="student-points-head" className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <h2 id="student-points-title" data-testid="student-points-title" className="text-heading text-fg">
          {t('engagement.mine.title')}
        </h2>
        <p data-testid="student-points-total" className="text-2xl font-semibold tabular-nums">
          <bdi data-testid="student-points-total-value" dir="ltr">
            {t('engagement.total', { count: e.total })}
          </bdi>
        </p>
      </div>
      {lines.some((l) => l.count > 0) ? (
        <EngagementBreakdown testId="student-points-lines" label={t('engagement.mine.breakdown')} lines={lines} />
      ) : (
        <p data-testid="student-points-empty" className="text-sm text-fg-muted">
          {t('engagement.mine.empty')}
        </p>
      )}
      <p data-testid="student-points-hint" className="text-xs text-fg-muted">
        {t('engagement.mine.hint')}
      </p>
    </Card>
  )
}
