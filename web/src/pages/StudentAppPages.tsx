import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useState, type ReactNode } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { ClassTimeZone } from '../app/ClassTimeZone'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { StudentShell } from '../app/StudentShell'
import { myClassesKey, myClassesQuery, myClassQuery, mySyllabusQuery } from '../auth/student-classes-api'
import { myEngagementQuery } from '../auth/student-engagement-api'
import { myMaterialsQuery } from '../auth/student-materials-api'
import { myQuizzesQuery, myResultsQuery } from '../auth/student-quizzes-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { MediaImage } from '../ui/MediaImage'
import { Badge } from '../ui/Badge'
import { Card } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { Tabs } from '../ui/Tabs'
import { useIsPhone } from '../ui/useIsPhone'
import { useNow } from '../ui/useNow'
import { GroupChips } from './HomePage'
import { StudentAttendance } from './StudentCheckIn'
import { MyAbsences } from './Justifications'
import { ClassGradesList } from './StudentGrades'
import { MaterialsCard } from './StudentMaterials'
import { LabsCard } from './StudentLabs'
import { myPresentationsQuery } from '../auth/student-presentations-api'
import { mySurveysQuery } from '../auth/student-surveys-api'
import { StudentPollsBanner } from './StudentPollsBanner'
import { AssignmentsCard } from './StudentAssignments'
import { endsAt, myAssignmentsQuery } from '../auth/student-assignments-api'
import { mySessionsQuery } from '../auth/student-attendance-api'
import { classTodo, NOTHING_TO_DO } from '../auth/student-class-todo'
import { meQuery } from '../auth/session'
import { unreadBadge } from '../app/chat-hooks'
import { myLabsQuery } from '../auth/student-labs-api'
import { QuizzesCard } from './StudentQuizzes'
import { AnnouncementsCard } from './StudentAnnouncements'
import { myAnnouncementsQuery } from '../app/announcements-api'
import { myClassChatQuery } from '../app/chat-api'
import { ChatCard, DmCard } from './StudentChat'
import { MyBadges, MyLeaderboard } from './StudentBadges'
import { MyPoints } from './StudentPoints'
import { StudentOpenNow } from './StudentOpenNow'
import { StudentSectionNav } from './StudentSectionNav'
import { studentTabLabel, type StudentTabBadge } from './student-class-labels'
import { STUDENT_CLASS_TABS, studentClassTabOfHash, studentClassTabParam, type StudentClassTab } from './student-class-tabs'

// The Markdown renderer is a lazy chunk (never in the app shell).
const Markdown = lazy(() => import('../markdown/Markdown'))
// The Exposés tab leaves the app shell: it loads when the tab opens (PR-T03).
const StudentSurveysTab = lazy(() => import('./StudentSurveys').then((m) => ({ default: m.StudentSurveysTab })))
const StudentPresentationsTab = lazy(() => import('./StudentPresentations').then((m) => ({ default: m.StudentPresentationsTab })))

// The student app's other screens (M1-T06): the Grades tab and the student's
// class page. Spec: docs/specs/web-app.md.

/**
 * The Grades tab (M3-T17): the published grades of each class the student
 * is enrolled in; an empty state without a class.
 */
export function GradesPage() {
  const { t } = useI18n()
  const classes = useQuery(myClassesQuery)
  const active = (classes.data ?? []).filter((c) => c.status === 'active')
  // The bell's link to one class's grades (M7-T01b): #grades-class-{id},
  // scrolled to once the classes are drawn.
  const hash = useLocation({ select: (l) => l.hash })
  const drawn = classes.isSuccess
  useEffect(() => {
    if (drawn && hash) document.getElementById(hash)?.scrollIntoView?.({ block: 'start' })
  }, [drawn, hash])
  return (
    <StudentShell testId="grades-shell" activeId="grades">
      <PageHeader testId="grades-header" title={t('nav.grades')} />
      {classes.isPending ? (
        <SkeletonText testId="grades-loading" lines={4} />
      ) : classes.isError ? (
        <FormError testId="grades-error" message={t(errorMessageKey(classes.error))} />
      ) : active.length === 0 ? (
        <Card testId="grades-card" padding="none">
          <EmptyState testId="grades-empty" icon="grades" title={t('grades.emptyTitle')} description={t('grades.emptyDescription')} />
        </Card>
      ) : (
        <div data-testid="grades-classes" className="flex flex-col gap-4">
          {active.map((c) => (
            <Card key={c.class_id} id={`grades-class-${c.class_id}`} testId={`grades-class-${c.class_id}`} as="section" padding="none" className="scroll-mt-20">
              <h2 data-testid={`grades-class-${c.class_id}-title`} className="border-b border-divider px-4 py-3 text-heading text-fg md:px-4.5">
                <Link data-testid={`grades-class-${c.class_id}-link`} to="/home/classes/$classId" params={{ classId: c.class_id }} dir="auto" className="hover:underline">
                  {c.title}
                </Link>
              </h2>
              <div data-testid={`grades-class-${c.class_id}-body`} className="p-4">
                {/* Each class's dates in its own org's zone (M7-T09). */}
                <TimeZoneProvider timeZone={c.timezone}>
                  <ClassGradesList classId={c.class_id} testId={`grades-${c.class_id}`} />
                </TimeZoneProvider>
              </div>
            </Card>
          ))}
        </div>
      )}
    </StudentShell>
  )
}

/**
 * The student's class page: header (title, professor, groups, status) and
 * its content in tabs (`?tab=`, docs/specs/web-app.md). A pending request
 * shows only the header and a note; a class that is not (or no longer)
 * theirs is not found. Live through the classes query's prefix
 * (membership.changed).
 */
export function StudentClassPage() {
  // The class's dates in its org's zone (M7-T09), the shell's included.
  const { classId } = useParams({ from: '/home/classes/$classId' })
  return (
    <ClassTimeZone classId={classId}>
      <StudentClassPageIn key={classId} classId={classId} />
    </ClassTimeZone>
  )
}

function StudentClassPageIn({ classId }: { classId: string }) {
  const { t } = useI18n()
  const cls = useQuery(myClassQuery(classId))
  const back = (
    <Link data-testid="student-class-back" to="/home" className="inline-flex items-center gap-1 text-sm text-fg-muted hover:text-fg">
      <Icon testId="student-class-back-icon" name="arrowBack" className="size-4 rtl:-scale-x-100" />
      {t('nav.classes')}
    </Link>
  )
  return (
    <StudentShell testId="student-class-shell" activeId="classes">
      <div data-testid="student-class-top" className="mb-2">
        {back}
      </div>
      {cls.isPending ? (
        <SkeletonText testId="student-class-loading" lines={4} />
      ) : cls.isError ? (
        isApiError(cls.error) && cls.error.status === 404 ? (
          <PageHeader testId="student-class-missing" title={t('studentClass.missing')} description={t('studentClass.missingHint')} />
        ) : (
          <FormError testId="student-class-error" message={t(errorMessageKey(cls.error))} />
        )
      ) : (
        <>
          <PageHeader
            testId="student-class-header"
            title={cls.data.title}
            logo={<MediaImage testId="student-class-logo" url={cls.data.media?.logo_url} queryKey={myClassesKey} className="size-10" />}
            description={cls.data.professor_name}
            actions={
              <Badge testId="student-class-status" tone={cls.data.status === 'active' ? 'success' : 'warning'}>
                {cls.data.status === 'active' ? t('home.classActive') : t('home.classPending')}
              </Badge>
            }
          />
          <div data-testid="student-class-groups-row" className="mb-4 empty:hidden">
            <GroupChips testId="student-class-groups" groups={cls.data.groups} />
          </div>
          {cls.data.read_only && cls.data.status === 'active' && (
            <p data-testid="student-class-read-only" role="status" className="mb-4 rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
              {t('studentClass.readOnly')}
            </p>
          )}
          {cls.data.status === 'pending' ? (
            <>
              <MediaImage testId="student-class-banner" url={cls.data.media?.banner_url} queryKey={myClassesKey} banner className="mb-4" />
              <p data-testid="student-class-pending" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
                {t('studentClass.pending')}
              </p>
            </>
          ) : (
            <ClassContent classId={classId} readOnly={cls.data.read_only} banner={cls.data.media?.banner_url} />
          )}
        </>
      )}
    </StudentShell>
  )
}

/** The tabs whose panel stays mounted once opened: they hold what the student is typing (a submission, a check-in code). */
const KEPT: readonly StudentClassTab[] = ['assignments', 'attendance']

/** An active member's class: the tabs the class has, and the one on show. */
function ClassContent({ classId, readOnly, banner }: { classId: string; readOnly: boolean; banner?: string | null }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const navigate = useNavigate()
  const phone = useIsPhone()
  // A private result of the discussion's search opens the DM card below it.
  const [dmSignal, setDmSignal] = useState(0)
  // What decides the tabs, their badges and the overview is read together
  // (a pending member would get 404s, so this component is an active
  // member's only), so the tabs and the content appear once, with nothing
  // appearing late above and pushing it down (M2-T10a; docs/perf/reader.md,
  // CLS). The cards get these results: no second observer, no second fetch on
  // mount.
  const syllabus = useQuery(mySyllabusQuery(classId))
  const materials = useQuery(myMaterialsQuery(classId))
  const quizzes = useQuery(myQuizzesQuery(classId))
  const results = useQuery(myResultsQuery(classId))
  const labs = useQuery(myLabsQuery(classId))
  const assignments = useQuery(myAssignmentsQuery(classId))
  const presentations = useQuery(myPresentationsQuery(classId))
  const surveys = useQuery(mySurveysQuery(classId))
  const announcements = useInfiniteQuery(myAnnouncementsQuery(classId))
  const chat = useQuery(myClassChatQuery(classId))
  // "Mes points" (M11-T01b); nothing while the class has points off.
  const points = useQuery(myEngagementQuery(classId))
  // The open check-in sessions: the attendance badge and the overview's list.
  const sessions = useQuery(mySessionsQuery(classId))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const loading = [chat, points, syllabus, materials, quizzes, results, labs, assignments, presentations, surveys, announcements, sessions].some((q) => q.isLoading)
  // Latched: a later read of a list that had failed (a refocus, a tab mounting
  // its own observer) never swaps the tabs back for the skeleton, which would
  // lose what is typed, and for the attendance would loop.
  const [ready, setReady] = useState(false)
  if (!ready && !loading) setReady(true)

  const search = useSearch({ from: '/home/classes/$classId' })
  const hash = useLocation({ select: (l) => l.hash })
  const requested = search.tab ?? studentClassTabOfHash(hash) ?? 'overview'

  // Which tabs the class has now (they follow the data live).
  const channels = chat.data?.channels ?? []
  const classChannel = channels.find((c) => c.kind === 'class' && c.enabled)
  const dm = chat.data?.dm_enabled ? channels.find((c) => c.kind === 'dm') : undefined
  const dmCard = Boolean(chat.data?.dm_enabled && (dm || (chat.data.read_only === '' && !impersonating)))
  const has: Record<StudentClassTab, boolean> = {
    overview: true,
    discussion: Boolean(classChannel) || dmCard,
    course: true,
    quizzes: quizzes.isError || Boolean(quizzes.data?.quizzes.length) || Boolean(results.data?.length),
    assignments: !assignments.isError && Boolean(assignments.data?.length),
    labs: labs.isError || Boolean(labs.data?.length),
    // Not for a class without the feature (404); kept while open, so an unassignment's link still lands here.
    presentations: (presentations.isError && !(isApiError(presentations.error) && presentations.error.status === 404)) || Boolean(presentations.data?.length) || (requested === 'presentations' && presentations.data !== undefined),
    // Open surveys only; a class without the feature answers 404.
    surveys: (surveys.isError && !(isApiError(surveys.error) && surveys.error.status === 404)) || Boolean(surveys.data?.length) || (requested === 'surveys' && surveys.data !== undefined),
    attendance: true,
    grades: true,
  }
  const ids = STUDENT_CLASS_TABS.filter((id) => has[id])
  const tab: StudentClassTab = ids.includes(requested) ? requested : 'overview'

  // The bell's link to an announcement or the attendance (M7-T02b, M7-T07):
  // scrolled to once its tab is drawn.
  useEffect(() => {
    if (ready && hash) document.getElementById(hash)?.scrollIntoView?.({ block: 'start' })
  }, [ready, hash, tab])

  // Deadlines pass while the page is open: the badges follow.
  const now = useNow([...(assignments.data ?? []).map(endsAt), ...(labs.data ?? []).map((l) => l.extension_until)])
  const todo = readOnly
    ? NOTHING_TO_DO
    : classTodo({ sessions: sessions.data, quizzes: quizzes.data?.quizzes, assignments: assignments.data, labs: labs.data }, now)
  const badges: Partial<Record<StudentClassTab, StudentTabBadge>> = {
    discussion: unreadBadge(t, (classChannel?.unread ?? 0) + (dm?.unread ?? 0)),
  }
  for (const id of ['quizzes', 'assignments', 'labs', 'attendance'] as const) {
    const count = todo[id].length
    if (count > 0) badges[id] = { text: fmt.number(count), label: t('studentClass.tabCount.todo', { count }) }
  }

  // The kept panels the student has opened.
  const [opened, setOpened] = useState<readonly StudentClassTab[]>([])
  if (ready && KEPT.includes(tab) && !opened.includes(tab)) setOpened([...opened, tab])
  const kept = (id: StudentClassTab) => opened.includes(id) && has[id]

  if (!ready) return <SkeletonText testId="student-class-content-loading" lines={4} />

  const goTab = (id: string) =>
    void navigate({ to: '/home/classes/$classId', params: { classId }, search: { tab: studentClassTabParam(id) }, replace: true })

  const contentOf = (id: StudentClassTab) => {
    switch (id) {
      case 'overview':
        return (
          <>
            <MediaImage testId="student-class-banner" url={banner} queryKey={myClassesKey} banner className="mb-4" />
            <AnnouncementsCard data={announcements} />
            <StudentOpenNow classId={classId} todo={todo} />
            <MyPoints data={points} />
            <MyBadges data={points} />
            <MyLeaderboard classId={classId} active={points.data?.enabled === true} readOnly={readOnly} />
          </>
        )
      case 'discussion':
        // Mounted only while its tab shows: nothing is marked read behind another tab.
        return (
          <>
            <ChatCard
              classId={classId}
              data={chat}
              onOpenDm={() => {
                setDmSignal((n) => n + 1)
                requestAnimationFrame(() => document.getElementById('private')?.scrollIntoView?.({ block: 'start' }))
              }}
            />
            <DmCard classId={classId} data={chat} openSignal={dmSignal} />
          </>
        )
      case 'course':
        return (
          <>
            <SyllabusCard markdown={syllabus.data?.syllabus_md} />
            <MaterialsCard classId={classId} data={materials} readOnly={readOnly} />
          </>
        )
      case 'quizzes':
        return <QuizzesCard classId={classId} data={quizzes} results={results} readOnly={readOnly} />
      case 'assignments':
        return <AssignmentsCard classId={classId} data={assignments} readOnly={readOnly} />
      case 'labs':
        return <LabsCard classId={classId} data={labs} />
      case 'presentations':
        return (
          <Suspense fallback={<SkeletonText testId="student-presentations-chunk-loading" lines={4} />}>
            <StudentPresentationsTab classId={classId} data={presentations} readOnly={readOnly || impersonating} />
          </Suspense>
        )
      case 'surveys':
        return (
          <Suspense fallback={<SkeletonText testId="student-surveys-chunk-loading" lines={4} />}>
            <StudentSurveysTab classId={classId} data={surveys} readOnly={readOnly || impersonating} />
          </Suspense>
        )
      case 'attendance':
        return (
          <Section id="attendance">
            <StudentAttendance classId={classId} />
            <MyAbsences classId={classId} readOnly={readOnly} />
          </Section>
        )
      case 'grades':
        return (
          <Section id="grades">
            <ClassGradesList classId={classId} testId="student-class-grades" />
          </Section>
        )
    }
  }

  return (
    <div data-testid="student-class-sections">
      <StudentPollsBanner surveys={tab === 'surveys' ? undefined : surveys.data} onOpen={() => goTab('surveys')} />
      {phone ? (
        <>
          <StudentSectionNav
            tabs={ids}
            active={tab}
            badges={badges}
            hrefFor={(id) => `/home/classes/${encodeURIComponent(classId)}${id === 'overview' ? '' : `?tab=${id}`}`}
            onSelect={goTab}
          />
          {ids
            .filter((id) => id === tab || kept(id))
            .map((id) => (
              <div key={id} data-testid={`student-class-phone-panel-${id}`} hidden={id !== tab} className="animate-step-in pt-4 motion-reduce:animate-none">
                {contentOf(id)}
              </div>
            ))}
        </>
      ) : (
        <Tabs
          testId="student-class-tabs"
          // Its change navigates: Enter or Space selects, the arrows only move the focus.
          activation="manual"
          label={t('class.tabs')}
          value={tab}
          onChange={goTab}
          tabs={ids.map((id) => {
            const badge = badges[id]
            return {
              id,
              label: studentTabLabel(t, id),
              badge: badge && { ...badge, tone: id === 'discussion' ? ('accent' as const) : ('warning' as const) },
              keepMounted: kept(id),
              content: contentOf(id),
            }
          })}
        />
      )}
    </div>
  )
}

/** The attendance's and the grades' card, with the anchor of the bell's links. */
function Section({ id, children }: { id: 'attendance' | 'grades'; children: ReactNode }) {
  const { t } = useI18n()
  return (
    <Card id={id} testId={`student-class-section-${id}`} as="section" padding="none" className="scroll-mt-20">
      <h2 data-testid={`student-class-section-${id}-title`} className="border-b border-divider px-4 py-3 text-heading text-fg md:px-4.5">
        {t(`studentClass.section.${id}`)}
      </h2>
      <div data-testid={`student-class-section-${id}-body`} className="p-4">
        {children}
      </div>
    </Card>
  )
}

/**
 * The course syllabus (M2-T01), above the materials (the Course tab); nothing while it is
 * empty. Folded by default (M2-T10a): on a phone the materials list stays
 * near the top, and the Markdown renderer loads only when it opens.
 */
function SyllabusCard({ markdown }: { markdown: string | undefined }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  if (!markdown?.trim()) return null
  return (
    <details
      data-testid="student-class-syllabus"
      className="group mb-4 rounded-2xl border border-border bg-surface"
      open={open}
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary
        data-testid="student-class-syllabus-title"
        className="flex min-h-12 cursor-pointer list-none items-center gap-2 px-4 py-3 text-heading text-fg [&::-webkit-details-marker]:hidden"
      >
        <span data-testid="student-class-syllabus-label" className="min-w-0 flex-1">
          {t('syllabus.studentTitle')}
        </span>
        <Icon
          testId="student-class-syllabus-chevron"
          name="chevronDown"
          className="size-4 shrink-0 text-fg-muted transition-transform motion-safe:group-open:rotate-180 motion-reduce:transition-none"
        />
      </summary>
      {open && (
        <div data-testid="student-class-syllabus-body" className="border-t border-border p-4">
          <Suspense fallback={<SkeletonText testId="student-class-syllabus-loading" lines={4} />}>
            <Markdown testId="student-class-syllabus-content" source={markdown} />
          </Suspense>
        </div>
      )}
    </details>
  )
}
