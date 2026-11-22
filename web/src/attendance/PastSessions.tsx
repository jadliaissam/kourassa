import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { formatPercent } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Card, CardHeader } from '../ui/Card'
import { cn } from '../ui/cn'
import { FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { Menu, MenuItem } from '../ui/Menu'
import { StackedProgressBar } from '../ui/ProgressBar'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { cursorBefore, exportUrl, fetchPast, pastKey, sessionError, verifySession } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'
import { recentMonths, sessionRate } from './months'

/** Below this rate the figure is drawn in red. */
const LOW_RATE = 50

/** Starts a download without leaving the page (the server answers an attachment). */
function download(href: string) {
  const a = document.createElement('a')
  a.href = href
  a.download = ''
  a.click()
}

/**
 * The closed sessions, newest first, with their counts (Presence): the
 * "À vérifier" filter and its count, a month filter, the exports, and for
 * each session the way to see and correct it; a session the system closed
 * with nobody checked in says so and is confirmed here.
 */
export function PastSessions({ cls, groupId, orgId, readOnly }: { cls: SchoolClass; groupId: string; orgId: string; readOnly: boolean }) {
  const { t, locale } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  const queryClient = useQueryClient()
  const [toVerify, setToVerify] = useState(false)
  const [month, setMonth] = useState('')
  const [now] = useState(() => Date.now())
  const zone = fmt.timeZone
  const months = useMemo(() => (zone ? recentMonths(now, zone, locale) : []), [zone, locale, now])
  const range = months.find((m) => m.value === month)
  const past = useInfiniteQuery({
    queryKey: pastKey(cls.id, groupId, toVerify, month),
    queryFn: ({ pageParam, signal }) => fetchPast(cls.id, groupId, pageParam, signal, toVerify),
    // A month starts the list at its end; the list stops once a page reaches back before its start.
    initialPageParam: range ? cursorBefore(range.endMs) : '',
    getNextPageParam: (last) => {
      const end = last.sessions[last.sessions.length - 1]
      if (!last.next || (range && end?.opened_at && Date.parse(end.opened_at) < range.startMs)) return undefined
      return last.next
    },
  })
  const rows = (past.data?.pages.flatMap((p) => p.sessions) ?? []).filter((s) => !range || Date.parse(s.opened_at!) >= range.startMs)
  const pending = past.data?.pages[0]?.to_verify_count ?? 0
  const verify = useMutation({
    mutationFn: (id: string) => verifySession(queryClient, cls.id, id),
    onSuccess: () => toast.push({ kind: 'success', message: t('attendance.verified') }),
    onError: (err) => toast.push({ kind: 'error', message: t(sessionError(err)!.key) }),
  })
  return (
    <Card testId="attendance-past" as="section" variant="panel" aria-labelledby="attendance-past-head-title" className="flex flex-col gap-1">
      <CardHeader
        testId="attendance-past-head"
        titleId="attendance-past-head-title"
        size="lg"
        title={t('attendance.past')}
        action={
          <>
            <FilterChip testId="attendance-past-verify" pressed={toVerify} count={fmt.number(pending)} onClick={() => setToVerify(!toVerify)}>
              {t('attendance.toVerify')}
            </FilterChip>
            <Select
              testId="attendance-past-month"
              variant="chip"
              label={t('attendance.month')}
              value={month}
              onChange={(e) => setMonth(e.target.value)}
              options={[{ value: '', label: t('attendance.allMonths') }, ...months.map((m) => ({ value: m.value, label: m.label }))]}
            />
            <Menu
              testId="attendance-export"
              label={t('attendance.export')}
              triggerClassName="h-10 gap-2 border border-border bg-surface px-3.5 text-body font-medium hover:border-border-strong hover:bg-surface-subtle"
              trigger={
                <>
                  <Icon testId="attendance-export-icon" name="download" size={16} />
                  {t('attendance.export')}
                </>
              }
            >
              {(close) => (
                <>
                  <MenuItem testId="attendance-export-csv" onSelect={() => download(exportUrl(cls.id, 'csv', groupId, locale))} close={close}>
                    {t('stats.exportCsv')}
                  </MenuItem>
                  <MenuItem testId="attendance-export-xlsx" onSelect={() => download(exportUrl(cls.id, 'xlsx', groupId, locale))} close={close}>
                    {t('stats.exportXlsx')}
                  </MenuItem>
                </>
              )}
            </Menu>
          </>
        }
      />
      {past.isPending ? (
        <SkeletonText testId="attendance-past-loading" lines={3} />
      ) : past.isError ? (
        <FormError testId="attendance-past-error" message={t(errorMessageKey(past.error))} />
      ) : rows.length === 0 && !past.hasNextPage ? (
        <p data-testid="attendance-past-empty" className="py-3 text-body-sm text-fg-muted">
          {t(toVerify ? 'attendance.toVerifyNone' : month ? 'attendance.pastNoneMonth' : 'attendance.pastNone')}
        </p>
      ) : (
        <ul data-testid="attendance-past-list" className="flex flex-col">
          {rows.map((s) => {
            const rate = sessionRate(s)
            const total = s.present + s.late + s.absent + s.excused
            const pct = (n: number) => (total ? (n / total) * 100 : 0)
            return (
              <li
                key={s.id}
                data-testid={`attendance-past-${s.id}`}
                className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-2 border-t border-divider py-3 md:grid-cols-[minmax(10.5rem,1.3fr)_minmax(12.5rem,2fr)_3.75rem_8.5rem]"
              >
                <div data-testid={`attendance-past-${s.id}-text`} className="min-w-0">
                  <p data-testid={`attendance-past-${s.id}-when`} className="font-semibold">
                    {fmt.dateTime(s.opened_at!)}
                  </p>
                  <p data-testid={`attendance-past-${s.id}-group`} className="text-caption text-fg-muted">
                    {s.group_id ? s.group_name : t('attendance.wholeClass')}
                  </p>
                  {s.to_verify && (
                    <Badge testId={`attendance-past-${s.id}-flag`} tone="warning" icon="alertTriangle" className="mt-1">
                      {t('attendance.noCheckIn')}
                    </Badge>
                  )}
                </div>
                <div data-testid={`attendance-past-${s.id}-bar-block`} className="order-last col-span-2 min-w-0 md:order-none md:col-span-1">
                  {total > 0 ? (
                    <StackedProgressBar
                      testId={`attendance-past-${s.id}-bar`}
                      label={t('attendance.past.barLabel')}
                      valueText={t('attendance.pastCounts', { present: fmt.number(s.present), late: fmt.number(s.late), absent: fmt.number(s.absent), excused: fmt.number(s.excused) })}
                      size="lg"
                      segments={[
                        { value: pct(s.present), tone: 'success' },
                        { value: pct(s.late), tone: 'warning-bright' },
                        { value: pct(s.excused), tone: 'accent-muted' },
                        { value: pct(s.absent), tone: 'danger' },
                      ]}
                    />
                  ) : null}
                  <p data-testid={`attendance-past-${s.id}-counts`} className="mt-1.5 text-caption text-fg-muted">
                    {t('attendance.pastCounts', { present: fmt.number(s.present), late: fmt.number(s.late), absent: fmt.number(s.absent), excused: fmt.number(s.excused) })}
                  </p>
                </div>
                <span data-testid={`attendance-past-${s.id}-rate`} className={cn('font-bold tabular-nums', rate !== null && rate < LOW_RATE ? 'text-danger-fg' : 'text-fg')}>
                  {rate === null ? '–' : formatPercent(fmt, rate, 0)}
                </span>
                <div data-testid={`attendance-past-${s.id}-actions`} className="flex items-center justify-end gap-1.5 justify-self-end max-md:order-last max-md:col-span-2">
                  {s.to_verify && !readOnly && (
                    <Button testId={`attendance-past-${s.id}-verify`} variant="secondary" size="sm" loading={verify.isPending && verify.variables === s.id} onClick={() => verify.mutate(s.id)}>
                      {t('attendance.verify')}
                    </Button>
                  )}
                  <Link
                    data-testid={`attendance-past-${s.id}-open`}
                    to="/workspace/$orgId/classes/$classId/sessions/$sessionId/live"
                    params={{ orgId, classId: cls.id, sessionId: s.id }}
                    className={buttonClasses('ghost', 'sm')}
                  >
                    {t('attendance.pastOpen')}
                  </Link>
                </div>
              </li>
            )
          })}
        </ul>
      )}
      {past.hasNextPage && (
        <Button testId="attendance-past-more" variant="secondary" size="sm" className="mt-2 self-start" loading={past.isFetchingNextPage} onClick={() => void past.fetchNextPage()}>
          {t('attendance.pastMore')}
        </Button>
      )}
    </Card>
  )
}
