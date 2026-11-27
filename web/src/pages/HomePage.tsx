import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { Link } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { StudentShell } from '../app/StudentShell'
import { meQuery } from '../auth/session'
import { myClassesKey, myClassesQuery, type MyClass } from '../auth/student-classes-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { buttonClasses } from '../ui/button-styles'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { MediaImage } from '../ui/MediaImage'
import { SkeletonText } from '../ui/Skeleton'

/**
 * The student's Classes tab (M1-T06): their classes as cards (group, status),
 * each opening the class page, and "+ Join a class". Live: membership.changed
 * refetches them (M1-T05). Spec: docs/specs/web-app.md.
 */
export function HomePage() {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  const classes = useQuery(myClassesQuery)
  useBadgeExpiry(classes.data, classes.dataUpdatedAt)
  return (
    <StudentShell testId="home-shell" activeId="classes">
      <PageHeader testId="home-header" title={t('home.title')} actions={classes.data?.length ? <JoinLink testId="home-join" /> : undefined} />
      <MediaImage testId="home-org-banner" url={me?.active_org_banner_url} queryKey={meQuery.queryKey} banner className="mb-4" />
      {me && !me.email_verified && (
        <p data-testid="home-verify" role="status" className="mb-4 rounded-lg bg-brand-subtle px-3 py-2 text-sm text-accent">
          {t('student.verifyBanner')}{' '}
          <Link data-testid="home-verify-link" to="/verify-email" className="font-medium underline-offset-2 hover:underline">
            {t('student.verifyNow')}
          </Link>
        </p>
      )}
      {classes.isPending ? (
        <SkeletonText testId="home-loading" lines={3} />
      ) : classes.isError ? (
        <FormError testId="home-error" message={t(errorMessageKey(classes.error))} />
      ) : classes.data.length === 0 ? (
        <div data-testid="home-classes-card" className="rounded-lg border border-border bg-surface">
          <EmptyState
            testId="home-classes-empty"
            icon="classes"
            title={t('home.noClasses')}
            description={t('home.noClassesHint')}
            action={<JoinLink testId="home-join" />}
          />
        </div>
      ) : (
        <ul data-testid="home-class-list" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {byOpenQuiz(classes.data).map((c) => (
            <ClassCard key={c.member_id} c={c} />
          ))}
        </ul>
      )}
    </StudentShell>
  )
}

/** Classes with a quiz open or a lab in progress first (M3-T10, M4-T09b); otherwise the server's order. */
function byOpenQuiz(list: MyClass[]): MyClass[] {
  const open = (c: MyClass) => ((c.open_quizzes?.length ?? 0) + (c.open_labs?.length ?? 0) > 0 ? 0 : 1)
  return [...list].sort((a, b) => open(a) - open(b))
}

/**
 * Reads the classes again when the first open quiz or lab in progress ends
 * for the student: the class topic says when a quiz closes for everyone, not
 * when this student's extension ends (nor a lab's due date before the
 * sweeper, nor a reopen's end).
 */
function useBadgeExpiry(list: MyClass[] | undefined, readAt: number) {
  const qc = useQueryClient()
  const next = Math.min(
    ...(list ?? []).flatMap((c) => [
      ...(c.open_quizzes ?? []).map((q) => Date.parse(q.closes_at)),
      // A lab's due date or the student's reopen (M4-T09b): no event says it ended.
      ...(c.open_labs ?? []).flatMap((l) => (l.closes_at ? [Date.parse(l.closes_at)] : [])),
    ]),
  )
  useEffect(() => {
    if (!Number.isFinite(next)) return
    // setTimeout holds at most ~24.8 days; a close further away is read again on the next visit.
    const id = window.setTimeout(() => void qc.invalidateQueries({ queryKey: myClassesKey }), Math.min(Math.max(next - Date.now(), 0) + 1_000, 2 ** 31 - 1))
    return () => window.clearTimeout(id)
    // Set again after every read: one that came a little early (this device's clock ahead) waits for the next close.
  }, [next, readAt, qc])
}

function JoinLink({ testId }: { testId: string }) {
  const { t } = useI18n()
  return (
    <Link data-testid={testId} to="/join" className={buttonClasses('primary', 'md')}>
      <Icon testId={`${testId}-icon`} name="plus" />
      {t('home.join')}
    </Link>
  )
}

/** One class: title, status, professor and the student's groups; opens the class page. */
function ClassCard({ c }: { c: MyClass }) {
  const { t } = useI18n()
  const id = c.class_id
  return (
    <li data-testid={`home-class-${id}`} className="animate-step-in motion-reduce:animate-none">
      <Link
        data-testid={`home-class-link-${id}`}
        to="/home/classes/$classId"
        params={{ classId: id }}
        className="flex h-full flex-col gap-2 rounded-2xl border border-border bg-surface p-4 shadow-sm transition-[box-shadow,translate] duration-150 ease-out hover:shadow-md focus-visible:shadow-md motion-safe:hover:-translate-y-0.5 motion-reduce:transition-none"
      >
        <MediaImage testId={`home-class-banner-${id}`} url={c.media?.banner_url} queryKey={myClassesKey} banner lazy className="aspect-[4/1] rounded-lg" />
        <span data-testid={`home-class-head-${id}`} className="flex items-start justify-between gap-2">
          <span data-testid={`home-class-name-${id}`} className="flex min-w-0 items-center gap-2">
            <MediaImage testId={`home-class-logo-${id}`} url={c.media?.logo_url} queryKey={myClassesKey} lazy className="size-8" />
            <span data-testid={`home-class-title-${id}`} className="min-w-0 font-semibold">
              {c.title}
            </span>
          </span>
          <Badge testId={`home-class-status-${id}`} tone={c.status === 'active' ? 'success' : 'warning'}>
            {c.status === 'active' ? t('home.classActive') : t('home.classPending')}
          </Badge>
        </span>
        <span data-testid={`home-class-professor-${id}`} className="text-sm text-fg-muted">
          {c.professor_name}
        </span>
        <GroupChips testId={`home-class-groups-${id}`} groups={c.groups} />
        {/* Its row is kept for an active class, badge or not: a badge that comes
            with a refetch or a live event moves nothing (CLS). */}
        {c.status === 'active' && (
          <span data-testid={`home-class-quiz-row-${id}`} className="flex h-6 min-w-0 items-center gap-2 overflow-hidden">
            {/* Each class's times in its own org's zone (M7-T09). */}
            <TimeZoneProvider timeZone={c.timezone}>
              <OpenQuizBadge id={id} open={c.open_quizzes ?? []} />
              <OpenLabBadge id={id} open={c.open_labs ?? []} />
            </TimeZoneProvider>
          </span>
        )}
      </Link>
    </li>
  )
}

/** "Quiz ouvert · jusqu'à 18:00" (M3-T10); nothing when no quiz is open. */
function OpenQuizBadge({ id, open }: { id: string; open: { id: string; closes_at: string }[] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const first = open[0]
  if (!first) return null
  // Today: the time; later (an extension, a long window): the date and time.
  const sameDay = fmt.date(first.closes_at) === fmt.date(new Date())
  const until = sameDay ? fmt.time(first.closes_at) : fmt.dateTime(first.closes_at)
  return (
    <span data-testid={`home-class-quiz-${id}`} className="inline-flex h-6 items-center gap-1.5 truncate rounded-full bg-brand-subtle px-2.5 text-xs font-medium text-accent">
      <Icon testId={`home-class-quiz-${id}-icon`} name="clock" className="size-3.5" />
      {open.length === 1 ? t('home.quizOpen', { until }) : t('home.quizzesOpen', { count: open.length, until })}
    </span>
  )
}

/** "TP en cours · jusqu'à 18:00" (M4-T09b); nothing when no lab is in progress for the student. */
function OpenLabBadge({ id, open }: { id: string; open: { id: string; closes_at: string | null }[] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const first = open[0]
  if (!first) return null
  // The dated ones come first: the first one's end, if any.
  const until = first.closes_at ? (fmt.date(first.closes_at) === fmt.date(new Date()) ? fmt.time(first.closes_at) : fmt.dateTime(first.closes_at)) : null
  const label = open.length === 1 ? (until ? t('home.labOpenUntil', { until }) : t('home.labOpen')) : until ? t('home.labsOpenUntil', { count: open.length, until }) : t('home.labsOpen', { count: open.length })
  return (
    <span data-testid={`home-class-lab-${id}`} className="inline-flex h-6 min-w-0 items-center gap-1.5 rounded-full bg-success-subtle px-2.5 text-xs font-medium text-success-fg">
      <Icon testId={`home-class-lab-${id}-icon`} name="clock" className="size-3.5 shrink-0" />
      <span data-testid={`home-class-lab-${id}-label`} className="truncate">
        {label}
      </span>
    </span>
  )
}

/** The student's groups in a class (cours, TD, TP); nothing when there are none. */
export function GroupChips({ testId, groups }: { testId: string; groups: MyClass['groups'] }) {
  const { t } = useI18n()
  if (groups.length === 0) return null
  return (
    <span data-testid={testId} className="flex flex-wrap gap-1.5">
      {groups.map((g) => (
        <span
          key={g.id}
          data-testid={`${testId}-${g.id}`}
          className="rounded-full bg-surface-muted px-2 py-0.5 text-xs text-fg-muted"
          title={t(`students.kind.${g.kind}`)}
        >
          <span data-testid={`${testId}-${g.id}-kind`} className="sr-only">
            {t(`students.kind.${g.kind}`)}{' '}
          </span>
          {g.name}
        </span>
      ))}
    </span>
  )
}
