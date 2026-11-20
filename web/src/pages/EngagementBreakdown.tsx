// The lines of a member's points (M11-T01b): the events that happened, each
// with how many times, its rule's points and their product (a −1 mark takes
// points away). Shared by the professor's student page and the student's
// "Mes points" strip; the numbers read left to right in Arabic too.
import { useI18n } from '../i18n/i18n-context'
import { kindId, type PointsLine } from '../workspace/engagement-api'

const signed = (n: number) => (n > 0 ? `+${n}` : n < 0 ? `−${-n}` : '0')

export function EngagementBreakdown({ testId, label, lines }: { testId: string; label: string; lines: PointsLine[] }) {
  const { t } = useI18n()
  const shown = lines.filter((l) => l.count > 0)
  if (shown.length === 0) return null
  return (
    <ul data-testid={testId} aria-label={label} className="flex flex-col divide-y divide-border text-sm">
      {shown.map((l) => (
        <li key={l.kind} data-testid={`${testId}-${kindId(l.kind)}`} className="flex items-baseline justify-between gap-3 py-2">
          <span data-testid={`${testId}-${kindId(l.kind)}-label`} className="min-w-0">
            {t(`engagement.kind.${l.kind}`)}
            <bdi data-testid={`${testId}-${kindId(l.kind)}-count`} dir="ltr" className="ms-2 text-xs text-fg-muted tabular-nums">
              {t('engagement.line', { count: l.count, each: l.each })}
            </bdi>
          </span>
          <bdi data-testid={`${testId}-${kindId(l.kind)}-points`} dir="ltr" className="font-semibold tabular-nums">
            {signed(l.points)}
          </bdi>
        </li>
      ))}
    </ul>
  )
}
