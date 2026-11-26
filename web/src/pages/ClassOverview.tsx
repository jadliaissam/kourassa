import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useCallback, useState, type ReactNode } from 'react'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { formatDayParts, formatDuration, formatNumber, formatPercent, formatRelative, gradeParts, PLACEHOLDER, type Formatters } from '../i18n/format'
import type { TranslateFn } from '../i18n/translate'
import { useFormat } from '../i18n/time-zone'
import { AvatarStack } from '../ui/Avatar'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Card, CardHeader } from '../ui/Card'
import { BarChart, Sparkline } from '../ui/charts'
import { cn } from '../ui/cn'
import { DayBadge } from '../ui/DayBadge'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Icon, type IconName } from '../ui/Icon'
import { ListRow } from '../ui/ListRow'
import { ProgressBar } from '../ui/ProgressBar'
import { Skeleton } from '../ui/Skeleton'
import { StatCard, StatGrid } from '../ui/StatCard'
import { useIsPhone } from '../ui/useIsPhone'
import { useNow } from '../ui/useNow'
import { useToast } from '../ui/toast-context'
import { openSession, sessionError } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'
import { overviewKey, overviewQuery, type ClassOverview as Overview, type OverviewNextSession, type OverviewTodo } from '../workspace/overview-api'
import { HoursPanel } from './ClassHoursPanel'
import { ClassJoinCard } from './ClassJoinCard'
import { JoinQueue } from './JoinQueue'

// The class's Aperçu tab, the dashboard of Main (UX2-T03): the next-session
// hero, four KPIs, the attendance chart, the "À traiter" queue and the join
// card, all from the one overview read (docs/specs/class-overview.md). The
// settings live in the Réglages tab (UX2-T02).

const classRoute = getRouteApi('/workspace/$orgId/classes/$classId')
const DAY_MS = 86_400_000
const linkClasses = 'text-body-sm font-semibold text-link hover:text-link-hover'

export function ClassOverview({ cls, readOnly: classReadOnly }: { cls: SchoolClass; readOnly: boolean }) {
  const { t } = useI18n()
  // The class page's header reads it already and keeps it right (useRefreshOverviewOnChange): mounting here does not read it again.
  const overview = useQuery({ ...overviewQuery(cls.id), refetchOnMount: false })
  const data = overview.data
  const readOnly = classReadOnly || Boolean(data?.read_only)
  // On a phone (Mobile, UX2-T04) one column: the hero, the join card, the KPIs, then the panels.
  const phone = useIsPhone()
  const joinCard = <ClassJoinCard cls={cls} join={data?.join} joinPending={overview.isPending} readOnly={readOnly} />
  return (
    <div data-testid="class-overview" className={phone ? 'flex flex-col gap-4' : 'grid items-stretch gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(20rem,22.5rem)]'}>
      {phone ? (
        data ? (
          <Dashboard cls={cls} data={data} readOnly={readOnly} joinCard={joinCard} />
        ) : (
          <>
            {overviewState(overview, t)}
            {joinCard}
          </>
        )
      ) : (
        <>
          <div data-testid="overview-main" className="flex min-w-0 flex-col gap-4">
            {data ? <Dashboard cls={cls} data={data} readOnly={readOnly} /> : overviewState(overview, t)}
          </div>
          <aside data-testid="overview-aside" className="flex min-w-0 flex-col">
            {joinCard}
          </aside>
        </>
      )}
    </div>
  )
}

/** The error card (with its retry) or the skeleton, while the overview has no data. */
function overviewState(overview: { isError: boolean; error: unknown; refetch: () => Promise<unknown> }, t: TranslateFn): ReactNode {
  if (!overview.isError) return <DashboardSkeleton />
  return (
    <Card testId="overview-error-card" className="flex flex-col items-start gap-3">
      <p data-testid="overview-error" role="alert" className="text-body text-danger-fg">
        {t(errorMessageKey(overview.error))}
      </p>
      <Button testId="overview-retry" variant="secondary" size="sm" onClick={() => void overview.refetch()}>
        {t('overview.retry')}
      </Button>
    </Card>
  )
}

function Dashboard({ cls, data, readOnly, joinCard }: { cls: SchoolClass; data: Overview; readOnly: boolean; joinCard?: ReactNode }) {
  const fmt = useFormat()
  const { orgId } = classRoute.useParams()
  // Deadlines and the session's start: the labels change on time.
  const now = useNow([data.next_session?.starts_at, data.next_session?.ends_at, ...data.todo.map((i) => (i.type === 'assignment_closing' ? i.closes_at : null))])
  return (
    <>
      <NextSession cls={cls} next={data.next_session} readOnly={readOnly} fmt={fmt} now={now} />
      {joinCard}
      <Kpis cls={cls} data={data} fmt={fmt} />
      {joinCard ? (
        <>
          <TodoPanel cls={cls} todo={data.todo} readOnly={readOnly} fmt={fmt} now={now} />
          <AttendancePanel cls={cls} data={data} fmt={fmt} />
        </>
      ) : (
      <div data-testid="overview-panels" className="grid items-stretch gap-4 grid-cols-[repeat(auto-fit,minmax(min(100%,18.75rem),1fr))]">
        <AttendancePanel cls={cls} data={data} fmt={fmt} />
        <TodoPanel cls={cls} todo={data.todo} readOnly={readOnly} fmt={fmt} now={now} />
      </div>
      )}
      <HoursPanel hours={data.hours} orgId={orgId} classId={cls.id} readOnly={readOnly} fmt={fmt} />
    </>
  )
}

/* ------------------------------ Next session ------------------------------ */

function NextSession({ cls, next, readOnly, fmt, now }: { cls: SchoolClass; next: OverviewNextSession | null; readOnly: boolean; fmt: Formatters; now: number }) {
  const { t } = useI18n()
  const { orgId } = classRoute.useParams()
  const queryClient = useQueryClient()
  const toast = useToast()
  const open = useMutation({
    mutationFn: () => openSession(queryClient, cls.id, next!.id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: overviewKey(cls.id) })
      toast.push({ kind: 'success', message: t('attendance.done.open') })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(sessionError(err)!.key) }),
  })
  if (!next) {
    return (
      <Card testId="overview-hero" className="px-4.5 py-4">
        <EmptyState
          testId="overview-hero-empty"
          icon="calendar"
          title={t('overview.hero.noneTitle')}
          description={t('overview.hero.noneText')}
          action={
            readOnly ? undefined : (
            <Link
              data-testid="overview-hero-plan"
              to="/workspace/$orgId/classes/$classId"
              params={{ orgId, classId: cls.id }}
              search={{ tab: 'attendance' }}
              className={buttonClasses('secondary', 'hero')}
            >
              {t('overview.hero.noneAction')}
            </Link>
            )
          }
        />
      </Card>
    )
  }
  const live = next.status === 'open'
  const started = Date.parse(next.starts_at) <= now
  const day = formatDayParts(fmt, next.starts_at)
  const lead = t(live ? 'overview.hero.live' : started ? 'overview.hero.started' : 'overview.hero.next')
  const meta = [
    `${fmt.time(next.starts_at)} – ${fmt.time(next.ends_at)}`,
    next.room,
    next.group ? t('overview.hero.group', { name: next.group.name }) : null,
    formatDuration(fmt, next.minutes * 60),
    t('overview.hero.qr', { seconds: next.qr_step_seconds }),
  ].filter(Boolean)
  return (
    <Card testId="overview-hero" className="flex flex-wrap items-center gap-4 px-4.5 py-4">
      {day && <DayBadge testId="overview-hero-day" size="xl" weekday={day.weekday} day={day.day} month={day.month} label={day.label} tone={live ? 'accent' : 'default'} />}
      <div data-testid="overview-hero-text" className="min-w-60 flex-[1_1_15rem]">
        <p data-testid="overview-hero-overline" className="flex items-center gap-2 text-caption font-semibold tracking-[0.02em] text-accent-fg-strong uppercase">
          <span data-testid="overview-hero-dot" aria-hidden="true" className="size-1.75 shrink-0 rounded-full bg-accent" />
          {`${lead} · ${formatRelative(fmt, next.starts_at, now)}`}
        </p>
        <h2 data-testid="overview-hero-title" className="mt-1 font-display text-heading-2xl tracking-[-0.01em] text-fg">
          {t('overview.hero.title', { number: next.number })}
        </h2>
        <p data-testid="overview-hero-meta" className="mt-0.5 text-body text-fg-muted">
          {meta.join(' · ')}
        </p>
      </div>
      <div data-testid="overview-hero-actions" className="flex flex-wrap gap-2">
        {next.materials > 0 && (
          <Link
            data-testid="overview-hero-materials"
            to="/workspace/$orgId/classes/$classId"
            params={{ orgId, classId: cls.id }}
            search={{ tab: 'materials' }}
            className={buttonClasses('secondary', 'hero')}
          >
            {t('overview.hero.materials', { count: next.materials })}
          </Link>
        )}
        {live ? (
          <>
            <Link
              data-testid="overview-hero-project"
              to="/workspace/$orgId/classes/$classId/sessions/$sessionId/projector"
              params={{ orgId, classId: cls.id, sessionId: next.id }}
              className={buttonClasses('secondary', 'hero')}
            >
              <Icon testId="overview-hero-project-icon" name="monitor" size={16} />
              {t('projector.open')}
            </Link>
            <Link
              data-testid="overview-hero-resume"
              to="/workspace/$orgId/classes/$classId/sessions/$sessionId/live"
              params={{ orgId, classId: cls.id, sessionId: next.id }}
              className={buttonClasses('dark', 'hero')}
            >
              {t('overview.hero.resume')}
            </Link>
          </>
        ) : (
          <Button testId="overview-hero-launch" variant="dark" size="hero" disabled={readOnly} loading={open.isPending} onClick={() => open.mutate()}>
            {t('overview.hero.launch')}
          </Button>
        )}
      </div>
    </Card>
  )
}

/* ---------------------------------- KPIs ---------------------------------- */

/** The unit after a percentage figure: a no-break space in French, none in Arabic (as formatPercent). */
const percentUnit = (fmt: Formatters) => (fmt.locale === 'fr' ? ' %' : '%')

function Kpis({ cls, data, fmt }: { cls: SchoolClass; data: Overview; fmt: Formatters }) {
  const { t } = useI18n()
  const { orgId } = classRoute.useParams()
  const { counts, kpis, attendance } = data
  const rate = kpis.attendance.rate
  const quiz = kpis.last_quiz
  const grade = gradeParts(fmt, quiz?.mean ?? null)
  const hasGrade = grade.value !== PLACEHOLDER
  return (
    <StatGrid testId="overview-kpis" label={t('overview.kpi.label')}>
      <StatCard
        testId="overview-kpi-students"
        label={t('overview.kpi.students')}
        value={formatNumber(fmt, counts.students, 0)}
        noteTone={counts.pending_requests > 0 ? 'warning' : undefined}
        note={
          counts.pending_requests > 0 ? (
            <Link data-testid="overview-kpi-pending" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId: cls.id }} search={{ tab: 'students' }}>
              {t('overview.kpi.pending', { count: counts.pending_requests })}
            </Link>
          ) : undefined
        }
      />
      <StatCard
        testId="overview-kpi-attendance"
        label={t('overview.kpi.attendance')}
        value={rate === null ? PLACEHOLDER : formatNumber(fmt, rate, 0)}
        unit={rate === null ? undefined : percentUnit(fmt)}
        aside={rate === null ? undefined : <Sparkline testId="overview-kpi-attendance-trend" label={t('overview.kpi.trend', { count: kpis.attendance.sessions })} values={attendance.sessions.map((s) => s.rate)} />}
        note={rate === null ? t('overview.kpi.attendanceNone') : t('overview.kpi.attendanceNote', { count: kpis.attendance.sessions })}
      />
      <StatCard
        testId="overview-kpi-to-grade"
        label={t('overview.kpi.toGrade')}
        value={formatNumber(fmt, kpis.to_grade.count, 0)}
        note={kpis.to_grade.assessment ? kpis.to_grade.assessment.title : t('overview.kpi.toGradeNone')}
      />
      <StatCard
        testId="overview-kpi-quiz"
        label={t('overview.kpi.quiz')}
        value={grade.value}
        unit={hasGrade ? grade.suffix : undefined}
        note={quiz ? t('overview.kpi.quizNote', { title: quiz.title, submitted: fmt.number(quiz.submitted), enrolled: fmt.number(quiz.enrolled) }) : t('overview.kpi.quizNone')}
      />
    </StatGrid>
  )
}

/* ------------------------------ Attendance chart ------------------------------ */

function AttendancePanel({ cls, data, fmt }: { cls: SchoolClass; data: Overview; fmt: Formatters }) {
  const { t } = useI18n()
  const { orgId } = classRoute.useParams()
  const { sessions, late_last, under_rate, threshold } = data.attendance
  const last = sessions.length - 1
  return (
    <Card testId="overview-attendance" as="section" aria-labelledby="overview-attendance-head-title">
      <CardHeader
        testId="overview-attendance-head"
        titleId="overview-attendance-head-title"
        title={t('overview.attendance.title')}
        action={
          <Link data-testid="overview-attendance-details" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId: cls.id }} search={{ tab: 'attendance' }} className="text-link hover:text-link-hover">
            {t('overview.attendance.details')}
          </Link>
        }
      />
      {sessions.length === 0 ? (
        <p data-testid="overview-attendance-empty" className="mt-4 text-body-sm text-fg-muted">
          {t('overview.attendance.empty')}
        </p>
      ) : (
        <BarChart
          testId="overview-attendance-chart"
          label={t('overview.attendance.chart')}
          className="mt-4"
          max={100}
          data={sessions.map((s, i) => ({
            key: `s${s.number}`,
            label: t('overview.attendance.short', { number: s.number }),
            value: s.rate ?? 0,
            display: s.rate === null ? PLACEHOLDER : formatNumber(fmt, s.rate, 0),
            srText: s.rate === null ? t('overview.attendance.barNone', { number: s.number }) : t('overview.attendance.bar', { number: s.number, rate: formatPercent(fmt, s.rate, 0) }),
            current: i === last,
          }))}
        />
      )}
      {sessions.length > 0 && (late_last > 0 || under_rate > 0) && (
        <p data-testid="overview-attendance-notes" className="mt-4 flex flex-wrap gap-x-4 gap-y-1.5 text-caption text-fg-muted">
          {late_last > 0 && (
            <span data-testid="overview-attendance-late">
              <strong data-testid="overview-attendance-late-count" className="font-bold text-fg">{fmt.number(late_last)}</strong> {t('overview.attendance.late', { count: late_last })}
            </span>
          )}
          {under_rate > 0 && (
            <span data-testid="overview-attendance-under">
              <strong data-testid="overview-attendance-under-count" className="font-bold text-fg">{fmt.number(under_rate)}</strong> {t('overview.attendance.under', { count: under_rate, threshold })}
            </span>
          )}
        </p>
      )}
    </Card>
  )
}

/* ------------------------------- À traiter ------------------------------- */

/** The 32px rounded tile of a to-do row (r10); the tones are the artboard's. */
function Tile({ testId, icon, tone }: { testId: string; icon: IconName; tone: 'warning' | 'accent' | 'neutral' }) {
  return (
    <span
      data-testid={testId}
      className={cn(
        'flex size-8 shrink-0 items-center justify-center rounded-md',
        tone === 'warning' ? 'bg-warning-subtle text-warning-fg' : tone === 'accent' ? 'bg-accent-subtle text-accent-fg-strong' : 'bg-surface-muted text-fg-muted',
      )}
    >
      <Icon testId={`${testId}-icon`} name={icon} size={16} />
    </span>
  )
}

/** "se ferme demain, 23:59": today and tomorrow in words (on the org's calendar), else the short date. */
function closingTitle(t: TranslateFn, fmt: Formatters, now: number, item: Extract<OverviewTodo, { type: 'assignment_closing' }>): string {
  const time = fmt.time(item.closes_at)
  const day = fmt.dayMonth(item.closes_at)
  if (fmt.timeZone !== null && day === fmt.dayMonth(now)) return t('overview.todo.closingToday', { title: item.title, time })
  if (fmt.timeZone !== null && day === fmt.dayMonth(now + DAY_MS)) return t('overview.todo.closingTomorrow', { title: item.title, time })
  return t('overview.todo.closingDate', { title: item.title, date: fmt.shortDate(item.closes_at, 'weekday'), time })
}

const rowClasses = 'gap-3 px-0 py-3 first:border-t-0'

function TodoPanel({ cls, todo, readOnly, fmt, now }: { cls: SchoolClass; todo: OverviewTodo[]; readOnly: boolean; fmt: Formatters; now: number }) {
  const { t } = useI18n()
  const { orgId } = classRoute.useParams()
  const [queueOpen, setQueueOpen] = useState(false)
  const closeQueue = useCallback(() => setQueueOpen(false), [])
  return (
    <Card testId="overview-todo" as="section" aria-labelledby="overview-todo-head-title">
      <CardHeader
        testId="overview-todo-head"
        titleId="overview-todo-head-title"
        title={t('overview.todo.title')}
        action={
          todo.length > 0 ? (
            <span data-testid="overview-todo-count" className="text-caption font-normal text-fg-muted">
              {t('overview.todo.count', { count: todo.length })}
            </span>
          ) : undefined
        }
      />
      {todo.length === 0 ? (
        <EmptyState testId="overview-todo-empty" icon="check" title={t('overview.todo.emptyTitle')} description={t('overview.todo.emptyText')} />
      ) : (
        <ul data-testid="overview-todo-list" className="mt-2 flex flex-col">
          {todo.map((item) => {
            switch (item.type) {
              case 'join_requests':
                return (
                  <ListRow
                    key={item.type}
                    as="li"
                    testId="overview-todo-item-join-requests"
                    className={rowClasses}
                    leading={
                      <AvatarStack
                        testId="overview-todo-requesters"
                        label={t('overview.todo.requestsAvatars')}
                        size={28}
                        max={3}
                        people={item.requesters.map((r) => ({ key: r.member_id, name: r.name }))}
                      />
                    }
                    title={t('joinQueue.title', { count: item.count })}
                    meta={<span data-testid="overview-todo-item-join-requests-code">{t('overview.todo.requestsVia', { code: item.code })}</span>}
                    trailing={
                      <Button testId="overview-todo-item-join-requests-action" variant="soft" size="sm" disabled={readOnly} onClick={() => setQueueOpen(true)}>
                        {t('overview.todo.validate')}
                      </Button>
                    }
                  />
                )
              case 'assignment_closing': {
                const id = `overview-todo-item-assignment-closing-${item.id}`
                const pct = item.enrolled > 0 ? (item.submitted / item.enrolled) * 100 : 0
                return (
                  <ListRow
                    key={`${item.type}-${item.id}`}
                    as="li"
                    testId={id}
                    className={rowClasses}
                    leading={<Tile testId={`${id}-tile`} icon="clock" tone="warning" />}
                    title={
                      <Link data-testid={`${id}-link`} to="/workspace/$orgId/classes/$classId/assignments/$assignmentId" params={{ orgId, classId: cls.id, assignmentId: item.id }} className="hover:underline">
                        {closingTitle(t, fmt, now, item)}
                      </Link>
                    }
                    meta={
                      <span data-testid={`${id}-progress`} className="mt-1.5 flex w-full items-center gap-2">
                        <ProgressBar
                          testId={`${id}-bar`}
                          label={t('overview.todo.closingBar', { title: item.title })}
                          valueText={t('overview.todo.closingBarText', { submitted: fmt.number(item.submitted), enrolled: fmt.number(item.enrolled) })}
                          value={pct}
                          className="flex-1"
                        />
                        <span data-testid={`${id}-count`} className="tabular-nums">
                          {fmt.number(item.submitted)}/{fmt.number(item.enrolled)}
                        </span>
                      </span>
                    }
                  />
                )
              }
              case 'discussion':
                return (
                  <ListRow
                    key={item.type}
                    as="li"
                    testId="overview-todo-item-discussion"
                    className={rowClasses}
                    leading={<Tile testId="overview-todo-item-discussion-tile" icon="message" tone="accent" />}
                    title={item.count >= 100 ? t('chat.unreadMany') : t('chat.unread', { count: item.count })}
                    meta={item.title ? t('overview.todo.discussionThread', { title: item.title }) : t('overview.todo.discussionSub')}
                    trailing={
                      <Link data-testid="overview-todo-item-discussion-action" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId: cls.id }} search={{ tab: 'discussion' }} className={linkClasses}>
                        {t('overview.todo.reply')}
                      </Link>
                    }
                  />
                )
              case 'draft_lab': {
                const id = `overview-todo-item-draft-lab-${item.id}`
                return (
                  <ListRow
                    key={`${item.type}-${item.id}`}
                    as="li"
                    testId={id}
                    className={rowClasses}
                    leading={<Tile testId={`${id}-tile`} icon="file" tone="neutral" />}
                    title={t('overview.todo.lab', { title: item.title })}
                    meta={t('overview.todo.labSub', { when: formatRelative(fmt, item.updated_at, now) })}
                    trailing={
                      <Link data-testid={`${id}-action`} to="/workspace/$orgId/classes/$classId/labs/$labId" params={{ orgId, classId: cls.id, labId: item.id }} className={linkClasses}>
                        {t('overview.todo.publish')}
                      </Link>
                    }
                  />
                )
              }
            }
          })}
        </ul>
      )}
      <Dialog testId="overview-join-queue-dialog" open={queueOpen} onClose={closeQueue} title={t('overview.todo.requestsDialog')} closeLabel={t('common.close')} size="lg">
        {queueOpen && <JoinQueue classId={cls.id} onEmpty={closeQueue} />}
      </Dialog>
    </Card>
  )
}

/* -------------------------------- Skeleton -------------------------------- */

function DashboardSkeleton(): ReactNode {
  const { t } = useI18n()
  return (
    <div data-testid="overview-loading" aria-busy="true" className="flex flex-col gap-4">
      <Card testId="overview-loading-hero" className="flex flex-wrap items-center gap-4 px-4.5 py-4">
        <Skeleton testId="overview-loading-hero-day" className="h-18 w-16 rounded-xl" />
        <div data-testid="overview-loading-hero-text" className="flex min-w-60 flex-1 flex-col gap-2">
          <Skeleton testId="overview-loading-hero-overline" className="h-3.5 w-48" />
          <Skeleton testId="overview-loading-hero-title" className="h-5 w-40" />
          <Skeleton testId="overview-loading-hero-meta" className="h-4 w-full max-w-md" />
        </div>
        <Skeleton testId="overview-loading-hero-action" className="h-11 w-36 rounded-lg" />
      </Card>
      <StatGrid testId="overview-loading-kpis" label={t('overview.kpi.label')}>
        {[0, 1, 2, 3].map((i) => (
          <div key={i} data-testid={`overview-loading-kpi-${i}`} className="rounded-2xl border border-border bg-surface px-3.5 py-3 md:rounded-xl md:p-4">
            <Skeleton testId={`overview-loading-kpi-${i}-label`} className="h-3.5 w-24" />
            <Skeleton testId={`overview-loading-kpi-${i}-value`} className="mt-2 h-8 w-16" />
            <Skeleton testId={`overview-loading-kpi-${i}-note`} className="mt-2.5 h-3 w-28" />
          </div>
        ))}
      </StatGrid>
      <div data-testid="overview-loading-panels" className="grid items-stretch gap-4 grid-cols-[repeat(auto-fit,minmax(min(100%,18.75rem),1fr))]">
        {['chart', 'todo'].map((p) => (
          <Card key={p} testId={`overview-loading-${p}`} as="section">
            <Skeleton testId={`overview-loading-${p}-title`} className="h-4 w-36" />
            <Skeleton testId={`overview-loading-${p}-body`} className="mt-4 h-36 w-full" />
          </Card>
        ))}
      </div>
    </div>
  )
}
