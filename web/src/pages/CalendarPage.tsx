import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import {
  addMonths,
  calendarQuery,
  entriesByDay,
  entryTime,
  gridDays,
  monthDays,
  windowOf,
  zonedDay,
  type CalendarItem,
  type CalendarRole,
  type Entry,
} from '../app/calendar-api'
import { StudentShell } from '../app/StudentShell'
// The live handlers that refetch the calendar (one per event type, kept
// with their other screens): registered whenever the calendar is mounted,
// even opened directly.
import '../attendance/session-event'
import '../auth/student-assignments-api'
import '../auth/student-classes-api'
import { createFormatters } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { INTL_EXTENSION, INTL_TAG } from '../i18n/messages'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { PageHeader } from '../layouts/PageHeader'
import { buttonClasses } from '../ui/button-styles'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { useNow } from '../ui/useNow'
import { ProfessorShell } from '../workspace/ProfessorShell'

const studentRoute = getRouteApi('/home/calendar')
const professorRoute = getRouteApi('/workspace/$orgId/calendar')

/** The student's calendar (M7-T05a): each item in its class's org zone. */
export function StudentCalendarPage() {
  const { month } = studentRoute.useSearch()
  const navigate = useNavigate()
  return (
    <StudentShell testId="calendar-shell" activeId="calendar">
      <Calendar role="student" month={month} go={(m) => void navigate({ to: '/home/calendar', search: { month: m } })} />
    </StudentShell>
  )
}

/** The professor's calendar (M7-T05a): the classes they own in the active org, in its zone. */
export function ProfessorCalendarPage() {
  const { orgId } = professorRoute.useParams()
  const { month } = professorRoute.useSearch()
  const navigate = useNavigate()
  return (
    <ProfessorShell orgId={orgId} active="calendar">
      <Calendar role="professor" orgId={orgId} month={month} go={(m) => void navigate({ to: '/workspace/$orgId/calendar', params: { orgId }, search: { month: m } })} />
    </ProfessorShell>
  )
}

interface CalendarProps {
  role: CalendarRole
  orgId?: string
  /** YYYY-MM; undefined: this month in the org's zone. */
  month: string | undefined
  /** Shows another month (undefined: this month). */
  go: (month: string | undefined) => void
}

function Calendar(props: CalendarProps) {
  const { t } = useI18n()
  return (
    <>
      <PageHeader
        testId="calendar-header"
        title={t('nav.calendar')}
        description={t(`calendar.description.${props.role}`)}
        actions={
          // The iCal subscription lives on the account page (M7-T05b).
          <Link data-testid="calendar-subscribe" to="/account" hash="calendar-feed" className={buttonClasses('secondary', 'sm')}>
            {t('calendar.subscribe')}
          </Link>
        }
      />
      {/* The days are the org's: drawn once its zone is known (rule 13). */}
      <WithTimeZone testId="calendar">{(zone) => <CalendarIn {...props} zone={zone} />}</WithTimeZone>
    </>
  )
}

function CalendarIn({ role, orgId, month: chosen, go, zone }: CalendarProps & { zone: string }) {
  const { t, locale } = useI18n()
  // Today in the org's zone, as of the page's mount.
  const today = zonedDay(useNow([]), zone)
  const month = chosen ?? today.slice(0, 7)
  const grid = gridDays(month)
  const days = monthDays(month)
  const win = windowOf(grid, zone)
  const items = useQuery(calendarQuery(role, win.from, win.to))
  // A student's items each in their class's org zone; a professor's in the active org's.
  const zoneOf = (item: CalendarItem) => (role === 'student' ? item.timezone : zone)
  const byGridDay = entriesByDay(items.data ?? [], grid, zoneOf)
  const byMonthDay = entriesByDay(items.data ?? [], days, zoneOf)
  const tag = INTL_TAG[locale] + INTL_EXTENSION
  const [y, m] = month.split('-').map(Number) as [number, number]
  const monthLabel = new Intl.DateTimeFormat(tag, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(Date.UTC(y, m - 1, 1))
  // Monday 2024-01-01 onwards: the week's day names.
  const weekdays = Array.from({ length: 7 }, (_, i) => new Intl.DateTimeFormat(tag, { weekday: 'short', timeZone: 'UTC' }).format(Date.UTC(2024, 0, 1 + i)))
  const dayLabel = (d: string) => {
    const [dy, dm, dd] = d.split('-').map(Number) as [number, number, number]
    return new Intl.DateTimeFormat(tag, { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(Date.UTC(dy, dm - 1, dd))
  }
  const agendaDays = days.filter((d) => (byMonthDay.get(d) ?? []).length > 0)

  return (
    <div data-testid="calendar" className="flex flex-col gap-4">
      <div data-testid="calendar-toolbar" className="flex flex-wrap items-center gap-2">
        <Button testId="calendar-prev" variant="secondary" size="icon" aria-label={t('calendar.prev')} onClick={() => go(addMonths(month, -1))}>
          <Icon testId="calendar-prev-icon" name="arrowBack" className="size-4 rtl:-scale-x-100" />
        </Button>
        <Button testId="calendar-next" variant="secondary" size="icon" aria-label={t('calendar.next')} onClick={() => go(addMonths(month, 1))}>
          <Icon testId="calendar-next-icon" name="arrowBack" className="size-4 -scale-x-100 rtl:scale-x-100" />
        </Button>
        <Button testId="calendar-today" variant="secondary" size="sm" onClick={() => go(undefined)} disabled={month === today.slice(0, 7)}>
          {t('calendar.today')}
        </Button>
        <h2 data-testid="calendar-month" aria-live="polite" className="ms-2 text-lg font-semibold first-letter:uppercase">
          {monthLabel}
        </h2>
      </div>
      {items.isPending ? (
        <SkeletonText testId="calendar-loading" lines={6} />
      ) : items.isError ? (
        <FormError testId="calendar-error" message={t(errorMessageKey(items.error))} />
      ) : (
        <>
          {/* The month grid (laptops). */}
          <div data-testid="calendar-grid" role="group" aria-label={monthLabel} className="hidden overflow-hidden rounded-2xl border border-border bg-surface shadow-sm lg:block">
            <div data-testid="calendar-grid-head" aria-hidden="true" className="grid grid-cols-7 border-b border-border bg-surface-muted">
              {weekdays.map((w, i) => (
                <div key={i} data-testid={`calendar-weekday-${i}`} className="px-2 py-1.5 text-xs font-medium text-fg-muted">
                  {w}
                </div>
              ))}
            </div>
            <div data-testid="calendar-grid-body" className="grid grid-cols-7">
              {grid.map((d) => {
                const entries = byGridDay.get(d) ?? []
                const outside = !d.startsWith(month)
                return (
                  <div
                    key={d}
                    data-testid={`calendar-day-${d}`}
                    role="group"
                    aria-label={dayLabel(d)}
                    aria-current={d === today ? 'date' : undefined}
                    className={cn('min-h-28 border-e border-b border-border p-1.5 [&:nth-child(7n)]:border-e-0', outside && 'bg-surface-muted/50')}
                  >
                    <div
                      data-testid={`calendar-day-${d}-number`}
                      className={cn(
                        'mb-1 inline-flex size-6 items-center justify-center rounded-full text-xs',
                        d === today ? 'bg-brand font-semibold text-brand-fg' : outside ? 'text-fg-muted' : 'text-fg',
                      )}
                    >
                      {Number(d.slice(8))}
                    </div>
                    <ul data-testid={`calendar-day-${d}-items`} className="flex flex-col gap-1">
                      {entries.map((x) => (
                        <li key={`${x.item.kind}-${x.item.id}-${x.part}`} data-testid={`calendar-grid-${x.item.kind}-${x.item.id}-${x.part}`}>
                          <EntryLink testId={`calendar-grid-${x.item.kind}-${x.item.id}-${x.part}-link`} entry={x} role={role} orgId={orgId} zone={zoneOf(x.item)} compact />
                        </li>
                      ))}
                    </ul>
                  </div>
                )
              })}
            </div>
          </div>
          {/* The agenda (phones): the month's days that have something. */}
          <div data-testid="calendar-agenda" className="flex flex-col gap-3 lg:hidden">
            {agendaDays.length === 0 ? (
              <div data-testid="calendar-agenda-card" className="rounded-lg border border-border bg-surface">
                <EmptyState testId="calendar-empty" icon="calendar" title={t('calendar.empty')} />
              </div>
            ) : (
              agendaDays.map((d) => (
                <section key={d} data-testid={`calendar-agenda-${d}`} aria-current={d === today ? 'date' : undefined} className="rounded-2xl border border-border bg-surface shadow-sm">
                  <h3 data-testid={`calendar-agenda-${d}-title`} className={cn('border-b border-border px-4 py-2 text-sm font-semibold first-letter:uppercase', d === today && 'text-accent')}>
                    {dayLabel(d)}
                  </h3>
                  <ul data-testid={`calendar-agenda-${d}-items`} className="flex flex-col divide-y divide-border">
                    {(byMonthDay.get(d) ?? []).map((x) => (
                      <li key={`${x.item.kind}-${x.item.id}-${x.part}`} data-testid={`calendar-agenda-${x.item.kind}-${x.item.id}-${x.part}`} className="px-4 py-2">
                        <EntryLink testId={`calendar-agenda-${x.item.kind}-${x.item.id}-${x.part}-link`} entry={x} role={role} orgId={orgId} zone={zoneOf(x.item)} />
                      </li>
                    ))}
                  </ul>
                </section>
              ))
            )}
          </div>
        </>
      )}
    </div>
  )
}

const TONES = { quiz: 'brand', assignment: 'warning', lab: 'success', session: 'neutral' } as const
// The student class page's tab of an item (a lab has its own page).
const STUDENT_TAB_OF = { quiz: 'quizzes', assignment: 'assignments', lab: 'labs', session: 'attendance' } as const

/** One entry: its time, kind, title and class, linking to its place. */
function EntryLink({ testId, entry, role, orgId, zone, compact = false }: { testId: string; entry: Entry; role: CalendarRole; orgId?: string; zone: string; compact?: boolean }) {
  const { t, locale } = useI18n()
  const fmt = createFormatters(locale, zone)
  const { item, part } = entry
  const time = fmt.time(entryTime(entry))
  const when =
    part === 'ongoing'
      ? t('calendar.ongoing')
      : part === 'start'
        ? t('calendar.starts', { time })
        : part === 'end'
          ? t('calendar.ends', { time })
          : item.kind === 'assignment'
            ? t('calendar.due', { time })
            : item.end
              ? `${time}–${fmt.time(item.end)}`
              : time
  const title = item.kind === 'session' ? (item.group ? `${t('calendar.kind.session')} · ${t(`students.kind.${item.group.kind}`)} ${item.group.name}` : t('calendar.kind.session')) : item.title
  const body = (
    <>
      <span data-testid={`${testId}-when`} className="tabular-nums text-fg-muted">
        {when}
      </span>
      <span data-testid={`${testId}-kind`} className={cn(compact && 'sr-only')}>
        <Badge testId={`${testId}-kind-badge`} tone={TONES[item.kind]}>
          {t(`calendar.kind.${item.kind}`)}
        </Badge>
      </span>
      <span data-testid={`${testId}-title`} dir="auto" className={cn('font-medium', compact && 'truncate')}>
        {title}
      </span>
      {item.extended && (
        <span data-testid={`${testId}-extended`} className="text-xs text-success-fg">
          {t('calendar.extended')}
        </span>
      )}
      <span data-testid={`${testId}-class`} dir="auto" className={cn('text-fg-muted', compact ? 'sr-only' : 'text-sm')}>
        {item.class_title}
      </span>
    </>
  )
  const className = cn(
    'flex min-w-0 rounded-md hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-ring',
    compact ? 'flex-col px-1 py-0.5 text-xs' : 'flex-wrap items-center gap-x-2 gap-y-0.5 text-sm',
  )
  const label = `${title} · ${item.class_title}`
  const classId = item.class_id
  if (role === 'student') {
    return item.kind === 'lab' ? (
      <Link data-testid={testId} to="/home/classes/$classId/labs/$labId" params={{ classId, labId: item.id }} title={label} className={className}>
        {body}
      </Link>
    ) : (
      <Link data-testid={testId} to="/home/classes/$classId" params={{ classId }} search={{ tab: STUDENT_TAB_OF[item.kind] }} title={label} className={className}>
        {body}
      </Link>
    )
  }
  const o = orgId!
  switch (item.kind) {
    case 'quiz':
      return (
        <Link data-testid={testId} to="/workspace/$orgId/classes/$classId/quizzes/$quizId" params={{ orgId: o, classId, quizId: item.id }} title={label} className={className}>
          {body}
        </Link>
      )
    case 'assignment':
      return (
        <Link data-testid={testId} to="/workspace/$orgId/classes/$classId/assignments/$assignmentId" params={{ orgId: o, classId, assignmentId: item.id }} title={label} className={className}>
          {body}
        </Link>
      )
    case 'lab':
      return (
        <Link data-testid={testId} to="/workspace/$orgId/classes/$classId/labs/$labId" params={{ orgId: o, classId, labId: item.id }} title={label} className={className}>
          {body}
        </Link>
      )
    default:
      return (
        <Link data-testid={testId} to="/workspace/$orgId/classes/$classId" params={{ orgId: o, classId }} search={{ tab: 'attendance' }} title={label} className={className}>
          {body}
        </Link>
      )
  }
}
