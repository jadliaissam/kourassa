// A student's grades in a class (M3-T17): the published grades by category,
// each with the class's numbers (hidden under five grades), the category
// averages and the final once everything behind them is published. Live on
// grade.published / grade.unpublished. Spec: docs/specs/gradebook.md
// (Student grades).
import { useQuery } from '@tanstack/react-query'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { myGradesQuery, type GradeStats, type MyGradeColumn, type MyGrades } from '../auth/student-grades-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { cn } from '../ui/cn'
import { SkeletonText } from '../ui/Skeleton'

const BUCKETS = [
  [0, 5],
  [5, 10],
  [10, 15],
  [15, 20],
] as const

/** The grades of one class; `testId` tells two classes apart on the Grades tab. */
export function ClassGradesList({ classId, testId = 'my-grades' }: { classId: string; testId?: string }) {
  const { t } = useI18n()
  const grades = useQuery(myGradesQuery(classId))
  if (grades.isPending) return <SkeletonText testId={`${testId}-loading`} lines={3} />
  if (grades.isError) return <FormError testId={`${testId}-error`} message={t(errorMessageKey(grades.error))} />
  if (grades.data.columns.length === 0)
    return (
      <p data-testid={`${testId}-none`} className="text-sm text-fg-muted">
        {t('myGrades.none')}
      </p>
    )
  return <Grades testId={testId} g={grades.data} />
}

function Grades({ testId, g }: { testId: string; g: MyGrades }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (v: number) => fmt.number(v, { maximumFractionDigits: 2 })
  const titles = new Map(g.columns.map((c) => [c.id, c.title]))
  const loose = g.columns.filter((c) => c.category_id === null || !g.categories.some((k) => k.id === c.category_id))
  return (
    <div data-testid={testId} className="flex flex-col gap-4">
      <div data-testid={`${testId}-final`} className="flex flex-wrap items-center gap-2 rounded-xl bg-surface-muted px-3 py-2 text-sm">
        {g.final_ready && g.final !== null ? (
          <>
            <span data-testid={`${testId}-final-label`} className="text-fg-muted">
              {t('myGrades.final')}
            </span>
            <bdi data-testid={`${testId}-final-value`} dir="ltr" className={cn('text-lg font-semibold tabular-nums', g.passed === false && 'text-danger-fg')}>
              {t('myGrades.grade', { grade: num(g.final), max: num(g.rules.scale) })}
            </bdi>
            <Badge testId={`${testId}-final-passed`} tone={g.passed ? 'success' : 'danger'}>
              {t(g.passed ? 'myGrades.passed' : 'myGrades.failed')}
            </Badge>
          </>
        ) : (
          <span data-testid={`${testId}-final-pending`} className="text-fg-muted">
            {t(g.final_ready ? 'myGrades.finalNone' : 'myGrades.finalPending')}
          </span>
        )}
      </div>
      {g.categories.map((k) => (
        <section key={k.id} data-testid={`${testId}-category-${k.id}`} className="flex flex-col gap-1">
          <div data-testid={`${testId}-category-${k.id}-head`} className="flex flex-wrap items-baseline justify-between gap-2">
            <h3 data-testid={`${testId}-category-${k.id}-name`} dir="auto" className="text-sm font-semibold">
              {k.name}
            </h3>
            <span data-testid={`${testId}-category-${k.id}-average`} className="text-xs text-fg-muted">
              {k.average !== null
                ? t('myGrades.average', { grade: num(k.average), max: num(g.rules.scale) })
                : t(k.complete ? 'myGrades.averageNone' : 'myGrades.averagePending')}
            </span>
          </div>
          <ul data-testid={`${testId}-category-${k.id}-list`} className="flex flex-col divide-y divide-border">
            {g.columns
              .filter((c) => c.category_id === k.id)
              .map((c) => (
                <GradeRow key={c.id} testId={`${testId}-col-${c.id}`} c={c} g={g} replaces={c.replaces_id ? titles.get(c.replaces_id) : undefined} />
              ))}
          </ul>
        </section>
      ))}
      {loose.length > 0 && (
        <section data-testid={`${testId}-loose`} className="flex flex-col gap-1">
          <h3 data-testid={`${testId}-loose-name`} className="text-sm font-semibold">
            {t('myGrades.uncategorized')}
          </h3>
          <ul data-testid={`${testId}-loose-list`} className="flex flex-col divide-y divide-border">
            {loose.map((c) => (
              <GradeRow key={c.id} testId={`${testId}-col-${c.id}`} c={c} g={g} replaces={c.replaces_id ? titles.get(c.replaces_id) : undefined} />
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}

function GradeRow({ testId, c, g, replaces }: { testId: string; c: MyGradeColumn; g: MyGrades; replaces: string | undefined }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (v: number) => fmt.number(v, { maximumFractionDigits: 2 })
  const scale = num(g.rules.scale)
  const cell = c.cell
  // What decides the colour: the grade that counts (the rattrapage's when there is one).
  const counted = cell.counts ?? cell.value
  const below = counted !== null && counted < g.rules.pass_mark
  const own = c.kind === 'manual' && cell.points !== undefined && c.max_points !== g.rules.scale
  return (
    <li data-testid={testId} data-status={cell.status} className="flex flex-col gap-1 py-2">
      <div data-testid={`${testId}-line`} className="flex flex-wrap items-start justify-between gap-2">
        <div data-testid={`${testId}-info`} className="flex min-w-0 flex-col">
          <span data-testid={`${testId}-title`} dir="auto" className="font-medium">
            {c.title}
          </span>
          {replaces !== undefined && (
            <span data-testid={`${testId}-replaces`} className="text-xs text-fg-muted">
              {t('myGrades.rattrapageOf', { title: replaces })}
            </span>
          )}
        </div>
        <div data-testid={`${testId}-grade`} className="flex flex-col items-end">
          {cell.status === 'graded' && cell.value !== null ? (
            <bdi data-testid={`${testId}-value`} dir="ltr" className={cn('text-lg font-semibold tabular-nums', below && 'text-danger-fg')}>
              {own
                ? t('myGrades.grade', { grade: num(cell.points!), max: num(c.max_points) })
                : t('myGrades.grade', { grade: num(cell.value), max: scale })}
            </bdi>
          ) : (
            <Badge testId={`${testId}-status`} tone={cell.status === 'missing' ? 'danger' : 'neutral'}>
              {t(`myGrades.status.${cell.status === 'graded' ? 'pending' : cell.status}`)}
            </Badge>
          )}
          {own && cell.status === 'graded' && cell.value !== null && (
            <span data-testid={`${testId}-on20`} className="text-xs text-fg-muted">
              {t('myGrades.on20', { grade: num(cell.value), max: scale })}
            </span>
          )}
          {cell.overridden && c.kind === 'quiz' && (
            <span data-testid={`${testId}-override`} className="text-xs text-fg-muted">
              {t(cell.status === 'excused' ? 'take.excusedNote' : 'take.overrideNote')}
            </span>
          )}
          {cell.overridden && cell.raw !== undefined && (
            <span data-testid={`${testId}-own`} className="text-xs text-fg-muted">
              {t('take.ownResult', { score: num(cell.raw), scale })}
            </span>
          )}
          {cell.counts !== undefined && (
            <span data-testid={`${testId}-counts`} className="text-xs text-fg-muted">
              {t('myGrades.counts', { grade: num(cell.counts), max: scale })}
            </span>
          )}
        </div>
      </div>
      {c.stats ? (
        <Stats testId={`${testId}-stats`} stats={c.stats} scale={scale} />
      ) : (
        <p data-testid={`${testId}-stats-hidden`} className="text-xs text-fg-muted">
          {t('myGrades.statsHidden')}
        </p>
      )}
    </li>
  )
}

/** The class's numbers for a column: mean, median, how many grades, and the four buckets as bars. */
function Stats({ testId, stats, scale }: { testId: string; stats: GradeStats; scale: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (v: number) => fmt.number(v, { maximumFractionDigits: 2 })
  const most = Math.max(1, ...stats.distribution)
  return (
    <div data-testid={testId} className="flex flex-wrap items-end justify-between gap-x-4 gap-y-1 text-xs text-fg-muted">
      <span data-testid={`${testId}-text`}>
        {t('myGrades.stats', { mean: num(stats.mean), median: num(stats.median), count: stats.count, max: scale })}
      </span>
      <ol data-testid={`${testId}-distribution`} aria-label={t('myGrades.distribution')} className="flex items-end gap-1">
        {BUCKETS.map(([from, to], i) => (
          <li
            key={from}
            data-testid={`${testId}-bucket-${i}`}
            title={t('myGrades.bucket', { from, to, count: stats.distribution[i]! })}
            className="flex flex-col items-center gap-0.5"
          >
            <span data-testid={`${testId}-bucket-${i}-count`} className="tabular-nums">
              {stats.distribution[i]}
            </span>
            <span data-testid={`${testId}-bucket-${i}-track`} aria-hidden="true" className="flex h-6 w-7 items-end rounded-sm bg-surface-muted">
              <span
                data-testid={`${testId}-bucket-${i}-bar`}
                className="w-full rounded-sm bg-accent"
                style={{ height: `${(stats.distribution[i]! / most) * 100}%` }}
              />
            </span>
            <span data-testid={`${testId}-bucket-${i}-range`} dir="ltr" className="tabular-nums">
              {from}–{to}
            </span>
          </li>
        ))}
      </ol>
    </div>
  )
}
