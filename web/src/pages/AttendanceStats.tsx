import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { useRate } from '../attendance/rate'
import { exportUrl, statsQuery, type Stats } from '../workspace/attendance-api'

// Attendance stats (M1-T19): the class's rate, each group's, the absence
// trend (a hand-rolled SVG: one series, so no legend; a tooltip per bar and
// the same numbers as a table), each student's totals; the exports (the
// grid as CSV or XLSX) and the printable sign-in sheet.

const classRoute = getRouteApi('/workspace/$orgId/classes/$classId')

export function AttendanceStats({ classId, groupId }: { classId: string; groupId: string }) {
  const { t, locale } = useI18n()
  const rate = useRate()
  const { orgId } = classRoute.useParams()
  const stats = useQuery(statsQuery(classId, groupId))
  const [sort, setSort] = useState<'name' | 'rate'>('name')
  const students = useMemo(() => {
    const list = [...(stats.data?.students ?? [])]
    if (sort === 'rate') list.sort((a, b) => (a.rate ?? 2) - (b.rate ?? 2) || a.name.localeCompare(b.name))
    return list
  }, [stats.data, sort])

  if (stats.isPending) return <SkeletonText testId="attendance-stats-loading" lines={6} />
  if (stats.isError) return <FormError testId="attendance-stats-error" message={t(errorMessageKey(stats.error))} />
  const s = stats.data
  return (
    <div data-testid="attendance-stats" className="flex flex-col gap-5">
      <div data-testid="attendance-stats-actions" className="flex flex-wrap gap-2">
        <a data-testid="attendance-export-csv" href={exportUrl(classId, 'csv', groupId, locale)} download className={buttonClasses('secondary', 'sm')}>
          {t('stats.exportCsv')}
        </a>
        <a data-testid="attendance-export-xlsx" href={exportUrl(classId, 'xlsx', groupId, locale)} download className={buttonClasses('secondary', 'sm')}>
          {t('stats.exportXlsx')}
        </a>
        <Link
          data-testid="attendance-sheet"
          to="/workspace/$orgId/classes/$classId/sheet"
          params={{ orgId, classId }}
          search={{ group: groupId || undefined }}
          className={buttonClasses('ghost', 'sm')}
        >
          {t('stats.sheet')}
        </Link>
      </div>
      <dl data-testid="attendance-stats-rates" className="grid gap-3 sm:grid-cols-[repeat(auto-fill,minmax(10rem,1fr))]">
        <div data-testid="attendance-stats-class" className="rounded-xl border border-border bg-surface-muted p-3">
          <dt data-testid="attendance-stats-class-label" className="text-xs text-fg-muted">
            {t('stats.classRate')}
          </dt>
          <dd data-testid="attendance-stats-class-value" className="text-2xl font-semibold tabular-nums">
            {rate(s.class.rate)}
          </dd>
        </div>
        {s.groups.map((g) => (
          <div key={g.group_id} data-testid={`attendance-stats-group-${g.group_id}`} className="rounded-xl border border-border bg-surface p-3">
            <dt data-testid={`attendance-stats-group-${g.group_id}-label`} className="text-xs text-fg-muted">
              {t(`students.kind.${g.kind as 'cours' | 'td' | 'tp'}`)} {g.name}
            </dt>
            <dd data-testid={`attendance-stats-group-${g.group_id}-value`} className="text-xl font-semibold tabular-nums">
              {rate(g.rate)}
            </dd>
          </div>
        ))}
      </dl>
      <AbsenceTrend trend={s.trend} />
      <section data-testid="attendance-stats-students" aria-labelledby="attendance-stats-students-title">
        <div data-testid="attendance-stats-students-head" className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h3 data-testid="attendance-stats-students-title" id="attendance-stats-students-title" className="text-sm font-semibold">
            {t('stats.students')}
          </h3>
          <Button testId="attendance-stats-sort" size="sm" variant="ghost" onClick={() => setSort(sort === 'name' ? 'rate' : 'name')}>
            {sort === 'name' ? t('stats.sortByRate') : t('stats.sortByName')}
          </Button>
        </div>
        {students.length === 0 ? (
          <EmptyState testId="attendance-stats-empty" icon="calendar" title={t('grid.empty')} description={t('grid.emptyHint')} />
        ) : (
          <div data-testid="attendance-stats-table-wrap" className="overflow-x-auto rounded-xl border border-border">
            <table data-testid="attendance-stats-table" className="w-full text-sm">
              <thead data-testid="attendance-stats-table-head" className="bg-surface-muted text-xs text-fg-muted">
                <tr data-testid="attendance-stats-table-head-row">
                  {(['student', 'present', 'late', 'absent', 'excused', 'rate'] as const).map((k) => (
                    <th key={k} data-testid={`attendance-stats-th-${k}`} scope="col" className="px-3 py-2 text-start font-medium">
                      {t(`stats.col.${k}`)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody data-testid="attendance-stats-table-body" className="divide-y divide-border">
                {students.map((x) => (
                  <tr key={x.member_id} data-testid={`attendance-stats-row-${x.member_id}`}>
                    <th data-testid={`attendance-stats-row-${x.member_id}-name`} scope="row" className="px-3 py-2 text-start font-medium">
                      {x.name}
                    </th>
                    <td data-testid={`attendance-stats-row-${x.member_id}-present`} className="px-3 py-2 tabular-nums">{x.present}</td>
                    <td data-testid={`attendance-stats-row-${x.member_id}-late`} className="px-3 py-2 tabular-nums">{x.late}</td>
                    <td data-testid={`attendance-stats-row-${x.member_id}-absent`} className="px-3 py-2 tabular-nums">{x.absent}</td>
                    <td data-testid={`attendance-stats-row-${x.member_id}-excused`} className="px-3 py-2 tabular-nums">{x.excused}</td>
                    <td data-testid={`attendance-stats-row-${x.member_id}-rate`} className="px-3 py-2 font-semibold tabular-nums">
                      {rate(x.rate)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  )
}

const H = 120
const BAR = 14
const GAP = 2

/** Absences per closed session, oldest first: thin bars anchored to the baseline, a tooltip each, and a table view. */
function AbsenceTrend({ trend }: { trend: Stats['trend'] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const [table, setTable] = useState(false)
  const max = Math.max(1, ...trend.map((p) => p.absent))
  const width = trend.length * (BAR + GAP)
  return (
    <section data-testid="attendance-trend" aria-labelledby="attendance-trend-title" className="flex flex-col gap-2">
      <div data-testid="attendance-trend-head" className="flex items-center justify-between gap-2">
        <h3 data-testid="attendance-trend-title" id="attendance-trend-title" className="text-sm font-semibold">
          {t('stats.trend')}
        </h3>
        {trend.length > 0 && (
          <Button testId="attendance-trend-toggle" size="sm" variant="ghost" aria-pressed={table} onClick={() => setTable(!table)}>
            {table ? t('stats.chart') : t('stats.table')}
          </Button>
        )}
      </div>
      {trend.length === 0 ? (
        <p data-testid="attendance-trend-empty" className="text-sm text-fg-muted">
          {t('attendance.pastNone')}
        </p>
      ) : !table && trend.every((p) => p.absent === 0) ? (
        <p data-testid="attendance-trend-none" className="text-sm text-fg-muted">
          {t('stats.noAbsence', { count: trend.length })}
        </p>
      ) : table ? (
        <table data-testid="attendance-trend-table" className="w-full text-sm">
          <tbody data-testid="attendance-trend-table-body" className="divide-y divide-border">
            {trend.map((p) => (
              <tr key={p.session_id} data-testid={`attendance-trend-row-${p.session_id}`}>
                <th data-testid={`attendance-trend-row-${p.session_id}-when`} scope="row" className="py-1.5 text-start font-normal">
                  {fmt.dateTime(p.opened_at)} · {p.group_name || t('attendance.wholeClass')}
                </th>
                <td data-testid={`attendance-trend-row-${p.session_id}-absent`} className="py-1.5 text-end tabular-nums">
                  {t('stats.absentOf', { absent: p.absent, counted: p.counted })}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        // Time runs left to right in both languages.
        <div data-testid="attendance-trend-chart-wrap" dir="ltr" className="overflow-x-auto">
          <svg data-testid="attendance-trend-chart" role="img" aria-label={t('stats.trendLabel', { count: trend.length })} viewBox={`0 0 ${width} ${H + 1}`} width={width} height={H + 1}>
            <line data-testid="attendance-trend-baseline" x1={0} x2={width} y1={H + 0.5} y2={H + 0.5} className="stroke-border" strokeWidth={1} />
            {trend.map((p, i) => {
              // At least the corner radius: a shorter bar would dip below the baseline.
              const h = Math.max(p.absent > 0 ? 4 : 0, (p.absent / max) * (H - 4))
              const x = i * (BAR + GAP)
              return (
                <g key={p.session_id} data-testid={`attendance-trend-bar-${p.session_id}`}>
                  <title data-testid={`attendance-trend-bar-${p.session_id}-title`}>{`${fmt.dateTime(p.opened_at)} · ${t('stats.absentOf', { absent: p.absent, counted: p.counted })}`}</title>
                  {/* A hit target taller than the bar. */}
                  <rect data-testid={`attendance-trend-bar-${p.session_id}-hit`} x={x} y={0} width={BAR} height={H} className="fill-transparent" />
                  {h > 0 && <path data-testid={`attendance-trend-bar-${p.session_id}-mark`} d={`M${x},${H} v${-(h - 4)} q0,-4 4,-4 h${BAR - 8} q4,0 4,4 v${h - 4} z`} className="fill-accent" />}
                </g>
              )
            })}
          </svg>
        </div>
      )}
    </section>
  )
}
