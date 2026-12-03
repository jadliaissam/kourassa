import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import {
  addDays,
  addMonths,
  calendarQuery,
  entriesByDay,
  entryTime,
  gridDays,
  mergeSameAssessments,
  monthDays,
  weekDays,
  windowOf,
  zonedDay,
  type CalendarItem,
  type CalendarKind,
  type CalendarRole,
  type Entry,
  type MergedItem,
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
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { SegmentedControl } from '../ui/SegmentedControl'
import { SkeletonText } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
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

type View = 'month' | 'week' | 'agenda'
const KINDS: CalendarKind[] = ['session', 'quiz', 'assignment', 'lab']
/** How many upcoming items the aside lists. */
const NEXT_COUNT = 5

function CalendarIn({ role, orgId, month: chosen, go, zone }: CalendarProps & { zone: string }) {
  const { t, locale } = useI18n()
  // The professor's own controls (views, filters, grouping, aside); the student's calendar stays the month.
  const pro = role === 'professor'
  // Today in the org's zone, as of the page's mount.
  const now = useNow([])
  const today = zonedDay(now, zone)
  const [view, setView] = useState<View>('month')
  // The week shown (any day in it); undefined: this week.
  const [weekAnchor, setWeekAnchor] = useState<string>()
  const [classFilter, setClassFilter] = useState<string>()
  const [hiddenKinds, setHiddenKinds] = useState<CalendarKind[]>([])
  const [grouped, setGrouped] = useState(false)
  const month = chosen ?? today.slice(0, 7)
  const week = pro && view === 'week'
  const anchor = weekAnchor ?? today
  const weekRange = weekDays(anchor)
  const grid = gridDays(month)
  const days = monthDays(month)
  const range = week ? weekRange : grid
  const win = windowOf(range, zone)
  const items = useQuery(calendarQuery(role, win.from, win.to))
  // A student's items each in their class's org zone; a professor's in the active org's.
  const zoneOf = (item: CalendarItem) => (role === 'student' ? item.timezone : zone)
  const loaded = items.data ?? []
  // The classes the window has something for (real data only).
  const classes = pro ? [...new Map(loaded.map((i) => [i.class_id, i.class_title])).entries()] : []
  const activeClass = classes.some(([id]) => id === classFilter) ? classFilter : undefined
  const kept = loaded.filter((i) => !hiddenKinds.includes(i.kind) && (!activeClass || i.class_id === activeClass))
  const shown: MergedItem[] = grouped ? mergeSameAssessments(kept) : kept
  const byRangeDay = entriesByDay(shown, range, zoneOf)
  const agendaSpan = week ? weekRange : days
  const byAgendaDay = week ? byRangeDay : entriesByDay(shown, days, zoneOf)
  const tag = INTL_TAG[locale] + INTL_EXTENSION
  const [y, m] = month.split('-').map(Number) as [number, number]
  const utcDay = (d: string) => {
    const [dy, dm, dd] = d.split('-').map(Number) as [number, number, number]
    return Date.UTC(dy, dm - 1, dd)
  }
  const monthLabel = new Intl.DateTimeFormat(tag, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(Date.UTC(y, m - 1, 1))
  const weekLabel = new Intl.DateTimeFormat(tag, { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' }).formatRange(utcDay(weekRange[0]!), utcDay(weekRange[6]!))
  const title = week ? weekLabel : monthLabel
  // Monday 2024-01-01 onwards: the week's day names.
  const weekdays = Array.from({ length: 7 }, (_, i) => new Intl.DateTimeFormat(tag, { weekday: 'short', timeZone: 'UTC' }).format(Date.UTC(2024, 0, 1 + i)))
  const dayLabel = (d: string) => new Intl.DateTimeFormat(tag, { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(utcDay(d))
  const agendaDays = agendaSpan.filter((d) => (byAgendaDay.get(d) ?? []).length > 0)
  const thisPeriod = week ? weekRange.includes(today) : month === today.slice(0, 7)

  const step = (n: number) => (week ? setWeekAnchor(addDays(anchor, 7 * n)) : go(addMonths(month, n)))
  const pickView = (next: View) => {
    if (next === view) return
    if (next === 'week') setWeekAnchor(month === today.slice(0, 7) ? today : `${month}-01`)
    else if (view === 'week') go(anchor.slice(0, 7) === today.slice(0, 7) ? undefined : anchor.slice(0, 7))
    setView(next)
  }
  const toggleKind = (k: CalendarKind) => setHiddenKinds((h) => (h.includes(k) ? h.filter((x) => x !== k) : [...h, k]))

  // The aside: the period's count per kind, then what comes next.
  const upcoming = kept
    .filter((i) => new Date(i.end ?? i.start).getTime() >= now)
    .sort((a, b) => new Date(a.start).getTime() - new Date(b.start).getTime())
    .slice(0, NEXT_COUNT)
  const partOf = (i: CalendarItem): Entry['part'] =>
    !i.end ? 'single' : new Date(i.start).getTime() < now ? 'ongoing' : zonedDay(i.start, zoneOf(i)) === zonedDay(i.end, zoneOf(i)) ? 'single' : 'start'

  const entryItem = (prefix: string, x: Entry, compact?: boolean) => (
    <li key={`${x.item.kind}-${x.item.id}-${x.part}`} data-testid={`${prefix}-${x.item.kind}-${x.item.id}-${x.part}`} className={compact ? undefined : 'px-4 py-2'}>
      <EntryLink testId={`${prefix}-${x.item.kind}-${x.item.id}-${x.part}-link`} entry={x} role={role} orgId={orgId} zone={zoneOf(x.item)} compact={compact} />
    </li>
  )

  return (
    <div data-testid="calendar" className="flex flex-col gap-4">
      <div data-testid="calendar-toolbar" className="flex flex-wrap items-center gap-2">
        <Button testId="calendar-prev" variant="secondary" size="icon" aria-label={t(week ? 'calendar.prevWeek' : 'calendar.prev')} onClick={() => step(-1)}>
          <Icon testId="calendar-prev-icon" name="arrowBack" className="size-4 rtl:-scale-x-100" />
        </Button>
        <Button testId="calendar-next" variant="secondary" size="icon" aria-label={t(week ? 'calendar.nextWeek' : 'calendar.next')} onClick={() => step(1)}>
          <Icon testId="calendar-next-icon" name="arrowBack" className="size-4 -scale-x-100 rtl:scale-x-100" />
        </Button>
        <Button testId="calendar-today" variant="secondary" size="sm" onClick={() => (week ? setWeekAnchor(undefined) : go(undefined))} disabled={thisPeriod}>
          {t('calendar.today')}
        </Button>
        <h2 data-testid="calendar-month" aria-live="polite" className="ms-2 text-lg font-semibold first-letter:uppercase">
          {title}
        </h2>
        {pro && (
          <SegmentedControl
            testId="calendar-view"
            label={t('calendar.view.label')}
            semantics="tabs"
            size="sm"
            className="ms-auto"
            value={view}
            onChange={(v) => pickView(v as View)}
            options={[
              { value: 'month', label: t('calendar.view.month') },
              { value: 'week', label: t('calendar.view.week') },
              { value: 'agenda', label: t('calendar.view.agenda') },
            ]}
          />
        )}
      </div>
      {pro && !items.isPending && !items.isError && (
        <div data-testid="calendar-filters" className="flex flex-col gap-2">
          <ChipRow testId="calendar-class-filters" label={t('calendar.filter.classes')}>
            <FilterChip testId="calendar-class-all" pressed={activeClass === undefined} onClick={() => setClassFilter(undefined)}>
              {t('calendar.filter.allClasses')}
            </FilterChip>
            {classes.map(([id, name]) => (
              <FilterChip key={id} testId={`calendar-class-${id}`} pressed={activeClass === id} onClick={() => setClassFilter(id)}>
                <span data-testid={`calendar-class-${id}-name`} dir="auto">
                  {name}
                </span>
              </FilterChip>
            ))}
          </ChipRow>
          <ChipRow testId="calendar-kind-filters" label={t('calendar.filter.kinds')}>
            {KINDS.map((k) => (
              <FilterChip key={k} testId={`calendar-kind-${k}`} pressed={!hiddenKinds.includes(k)} onClick={() => toggleKind(k)}>
                {t(`calendar.kind.${k}`)}
              </FilterChip>
            ))}
          </ChipRow>
          <Switch testId="calendar-group" label={t('calendar.group')} checked={grouped} onChange={(e) => setGrouped(e.target.checked)} />
        </div>
      )}
      <div data-testid="calendar-layout" className={cn('grid gap-4', pro && 'lg:grid-cols-[minmax(0,1fr)_18rem]')}>
        <div className="flex min-w-0 flex-col gap-4" data-testid="calendar-main">
          {items.isPending ? (
            <SkeletonText testId="calendar-loading" lines={6} />
          ) : items.isError ? (
            <FormError testId="calendar-error" message={t(errorMessageKey(items.error))} />
          ) : (
            <>
              {/* The month grid (laptops). */}
              {!week && view !== 'agenda' && (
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
                      const entries = byRangeDay.get(d) ?? []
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
                            {entries.map((x) => entryItem('calendar-grid', x, true))}
                          </ul>
                        </div>
                      )
                    })}
                  </div>
                </div>
              )}
              {/* The week (laptops): seven day columns. */}
              {week && (
                <div data-testid="calendar-week" role="group" aria-label={weekLabel} className="hidden overflow-hidden rounded-2xl border border-border bg-surface shadow-sm lg:grid lg:grid-cols-7">
                  {weekRange.map((d, i) => (
                    <div
                      key={d}
                      data-testid={`calendar-week-day-${d}`}
                      role="group"
                      aria-label={dayLabel(d)}
                      aria-current={d === today ? 'date' : undefined}
                      className="min-h-64 border-e border-border p-2 last:border-e-0"
                    >
                      <div data-testid={`calendar-week-day-${d}-head`} aria-hidden="true" className="mb-2 flex items-center gap-1.5 text-xs font-medium text-fg-muted">
                        <span data-testid={`calendar-week-day-${d}-name`}>{weekdays[i]}</span>
                        <span
                          data-testid={`calendar-week-day-${d}-number`}
                          className={cn('inline-flex size-6 items-center justify-center rounded-full', d === today ? 'bg-brand font-semibold text-brand-fg' : 'text-fg')}
                        >
                          {Number(d.slice(8))}
                        </span>
                      </div>
                      <ul data-testid={`calendar-week-day-${d}-items`} className="flex flex-col gap-1">
                        {(byRangeDay.get(d) ?? []).map((x) => entryItem('calendar-week', x, true))}
                      </ul>
                    </div>
                  ))}
                </div>
              )}
              {/* The agenda (phones; every size in the agenda view): the days that have something. */}
              <div data-testid="calendar-agenda" className={cn('flex flex-col gap-3', view !== 'agenda' && 'lg:hidden')}>
                {agendaDays.length === 0 ? (
                  <div data-testid="calendar-agenda-card" className="rounded-lg border border-border bg-surface">
                    <EmptyState testId="calendar-empty" icon="calendar" title={t(week ? 'calendar.emptyWeek' : 'calendar.empty')} />
                  </div>
                ) : (
                  agendaDays.map((d) => (
                    <section key={d} data-testid={`calendar-agenda-${d}`} aria-current={d === today ? 'date' : undefined} className="rounded-2xl border border-border bg-surface shadow-sm">
                      <h3 data-testid={`calendar-agenda-${d}-title`} className={cn('border-b border-border px-4 py-2 text-sm font-semibold first-letter:uppercase', d === today && 'text-accent')}>
                        {dayLabel(d)}
                      </h3>
                      <ul data-testid={`calendar-agenda-${d}-items`} className="flex flex-col divide-y divide-border">
                        {(byAgendaDay.get(d) ?? []).map((x) => entryItem('calendar-agenda', x))}
                      </ul>
                    </section>
                  ))
                )}
              </div>
            </>
          )}
        </div>
        {pro && items.data && (
          <aside data-testid="calendar-aside" aria-label={t('calendar.aside.label')} className="hidden flex-col gap-4 lg:flex">
            <section data-testid="calendar-aside-period" className="rounded-2xl border border-border bg-surface p-4 shadow-sm">
              <h3 data-testid="calendar-aside-period-title" className="mb-2 text-sm font-semibold">
                {t('calendar.aside.period')}
              </h3>
              <ul data-testid="calendar-aside-counts" className="flex flex-col gap-1 text-sm">
                {KINDS.map((k) => (
                  <li key={k} data-testid={`calendar-aside-count-${k}`} className="flex items-center justify-between gap-2">
                    <span data-testid={`calendar-aside-count-${k}-label`}>{t(`calendar.kind.${k}`)}</span>
                    <span data-testid={`calendar-aside-count-${k}-value`} className="tabular-nums text-fg-muted">
                      {kept.filter((i) => i.kind === k).length}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
            <section data-testid="calendar-aside-next" className="rounded-2xl border border-border bg-surface p-4 shadow-sm">
              <h3 data-testid="calendar-aside-next-title" className="mb-2 text-sm font-semibold">
                {t('calendar.aside.next')}
              </h3>
              {upcoming.length === 0 ? (
                <p data-testid="calendar-aside-next-empty" className="text-sm text-fg-muted">
                  {t('calendar.aside.none')}
                </p>
              ) : (
                <ul data-testid="calendar-aside-next-items" className="flex flex-col gap-2">
                  {upcoming.map((i) => (
                    <li key={`${i.kind}-${i.id}`} data-testid={`calendar-aside-next-${i.kind}-${i.id}`} className="flex flex-col">
                      <span data-testid={`calendar-aside-next-${i.kind}-${i.id}-day`} className="text-xs text-fg-muted first-letter:uppercase">
                        {dayLabel(zonedDay(i.start, zoneOf(i)))}
                      </span>
                      <EntryLink testId={`calendar-aside-next-${i.kind}-${i.id}-link`} entry={{ item: i, part: partOf(i) }} role={role} orgId={orgId} zone={zoneOf(i)} />
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </aside>
        )}
      </div>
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
  // The same assessment given to several classes (grouping): one entry, every class named.
  const merged = (item as MergedItem).merged
  const classNames = merged ? merged.map((m) => m.class_title).join(', ') : item.class_title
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
      {merged && (
        <span data-testid={`${testId}-count`} aria-label={t('calendar.merged', { n: merged.length })} className="text-xs font-semibold text-fg-muted">
          ×{merged.length}
        </span>
      )}
      {item.extended && (
        <span data-testid={`${testId}-extended`} className="text-xs text-success-fg">
          {t('calendar.extended')}
        </span>
      )}
      <span data-testid={`${testId}-class`} dir="auto" className={cn('text-fg-muted', compact ? 'sr-only' : 'text-sm')}>
        {classNames}
      </span>
    </>
  )
  const className = cn(
    'flex min-w-0 rounded-md hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-ring',
    compact ? 'flex-col px-1 py-0.5 text-xs' : 'flex-wrap items-center gap-x-2 gap-y-0.5 text-sm',
  )
  const label = `${title} · ${classNames}`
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
