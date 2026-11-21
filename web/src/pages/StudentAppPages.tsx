import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useState } from 'react'
import { Link, useLocation, useParams } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { ClassTimeZone } from '../app/ClassTimeZone'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { StudentShell } from '../app/StudentShell'
import { myClassesQuery, myClassQuery, mySyllabusQuery } from '../auth/student-classes-api'
import { myEngagementQuery } from '../auth/student-engagement-api'
import { myMaterialsQuery } from '../auth/student-materials-api'
import { myQuizzesQuery, myResultsQuery } from '../auth/student-quizzes-api'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { cn } from '../ui/cn'
import { SkeletonText } from '../ui/Skeleton'
import { GroupChips } from './HomePage'
import { StudentAttendance } from './StudentCheckIn'
import { MyAbsences } from './Justifications'
import { ClassGradesList } from './StudentGrades'
import { MaterialsCard } from './StudentMaterials'
import { LabsCard } from './StudentLabs'
import { AssignmentsCard } from './StudentAssignments'
import { myAssignmentsQuery } from '../auth/student-assignments-api'
import { myLabsQuery } from '../auth/student-labs-api'
import { QuizzesCard } from './StudentQuizzes'
import { AnnouncementsCard } from './StudentAnnouncements'
import { myAnnouncementsQuery } from '../app/announcements-api'
import { myClassChatQuery } from '../app/chat-api'
import { ChatCard, DmCard } from './StudentChat'
import { MyBadges, MyLeaderboard } from './StudentBadges'
import { MyPoints } from './StudentPoints'

// The Markdown renderer is a lazy chunk (never in the app shell).
const Markdown = lazy(() => import('../markdown/Markdown'))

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
        <div data-testid="grades-card" className="rounded-lg border border-border bg-surface">
          <EmptyState testId="grades-empty" icon="grades" title={t('grades.emptyTitle')} description={t('grades.emptyDescription')} />
        </div>
      ) : (
        <div data-testid="grades-classes" className="flex flex-col gap-4">
          {active.map((c) => (
            <section
              key={c.class_id}
              id={`grades-class-${c.class_id}`}
              data-testid={`grades-class-${c.class_id}`}
              className="scroll-mt-20 rounded-2xl border border-border bg-surface shadow-sm">
              <h2 data-testid={`grades-class-${c.class_id}-title`} className="border-b border-border px-4 py-3 font-semibold">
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
            </section>
          ))}
        </div>
      )}
    </StudentShell>
  )
}

/** The sections beside the materials (M2-T07): attendance (M1-T13) and grades (M3-T17). */
const SECTIONS: { id: 'attendance' | 'grades' }[] = [{ id: 'attendance' }, { id: 'grades' }]

/**
 * The student's class page: header (title, professor, groups, status) and
 * its sections. A pending request shows only the header and a note; a class
 * that is not (or no longer) theirs is not found. Live through the classes
 * query's prefix (membership.changed).
 */
export function StudentClassPage() {
  // The class's dates in its org's zone (M7-T09), the shell's included.
  const { classId } = useParams({ from: '/home/classes/$classId' })
  return (
    <ClassTimeZone classId={classId}>
      <StudentClassPageIn />
    </ClassTimeZone>
  )
}

function StudentClassPageIn() {
  // A private result of the discussion's search opens the DM card below it.
  const [dmSignal, setDmSignal] = useState(0)
  const { t } = useI18n()
  const { classId } = useParams({ from: '/home/classes/$classId' })
  const cls = useQuery(myClassQuery(classId))
  // The syllabus and the materials, for an active member only (a pending
  // one would get 404s). The page draws them together, so nothing above the
  // materials list appears late and pushes it down (M2-T10a;
  // docs/perf/reader.md, CLS). The cards get these results: no second
  // observer, no second fetch on mount. isLoading, not isPending: a disabled
  // query is pending forever but never loading.
  const active = cls.data?.status === 'active'
  const syllabus = useQuery({ ...mySyllabusQuery(classId), enabled: active })
  const materials = useQuery({ ...myMaterialsQuery(classId), enabled: active })
  // The quizzes to take (M3-T07) come first: drawn with the rest, never pushing it down.
  const quizzes = useQuery({ ...myQuizzesQuery(classId), enabled: active })
  const results = useQuery({ ...myResultsQuery(classId), enabled: active })
  // The labs too (M4-T02a): their card sits above the materials, drawn with them.
  const labs = useQuery({ ...myLabsQuery(classId), enabled: active })
  // Assignments (M5-T02a): loaded with the rest, so the card never pushes the page down.
  const assignments = useQuery({ ...myAssignmentsQuery(classId), enabled: active })
  // The announcements (M7-T02b) come first, drawn with the rest.
  const announcements = useInfiniteQuery({ ...myAnnouncementsQuery(classId), enabled: active })
  // The discussion (M8-T01b), under the announcements: its channel list is read with the rest.
  const chat = useQuery({ ...myClassChatQuery(classId), enabled: active })
  // "Mes points" (M11-T01b): drawn with the rest (never pushing it down); nothing while the class has points off.
  const points = useQuery({ ...myEngagementQuery(classId), enabled: active })
  const contentLoading =
    chat.isLoading ||
    points.isLoading ||
    syllabus.isLoading || materials.isLoading || quizzes.isLoading || results.isLoading || labs.isLoading || assignments.isLoading || announcements.isLoading
  // The bell's link to an announcement (M7-T02b): #announcements, scrolled to
  // once the content is drawn.
  const hash = useLocation({ select: (l) => l.hash })
  const drawn = active && !contentLoading
  useEffect(() => {
    if (drawn && hash) document.getElementById(hash)?.scrollIntoView?.({ block: 'start' })
  }, [drawn, hash])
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
              <p data-testid="student-class-pending" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
                {t('studentClass.pending')}
              </p>
              {cls.data.ai_notice && <AiNotice className="mt-4" />}
            </>
          ) : (
            <>
              {cls.data.ai_notice && <AiNotice className="mb-4" />}
              {contentLoading ? (
                <SkeletonText testId="student-class-content-loading" lines={4} />
              ) : (
                <>
                  <MyPoints data={points} />
                  <MyBadges data={points} />
                  <MyLeaderboard classId={classId} active={active && points.data?.enabled === true} readOnly={cls.data.read_only} />
                  <AnnouncementsCard data={announcements} />
                  <ChatCard
                    classId={classId}
                    data={chat}
                    onOpenDm={() => {
                      setDmSignal((n) => n + 1)
                      requestAnimationFrame(() => document.getElementById('private')?.scrollIntoView?.({ block: 'start' }))
                    }}
                  />
                  <DmCard classId={classId} data={chat} openSignal={dmSignal} />
                  <QuizzesCard classId={classId} data={quizzes} results={results} readOnly={cls.data.read_only} />
                  <LabsCard classId={classId} data={labs} />
                  <AssignmentsCard classId={classId} data={assignments} readOnly={cls.data.read_only} />
                  <SyllabusCard markdown={syllabus.data?.syllabus_md} />
                  <MaterialsCard classId={classId} data={materials} readOnly={cls.data.read_only} />
                </>
              )}
              {/* Attendance and grades mount at once: their data loads alongside,
                  never after the syllabus and the materials. They stay out of the
                  layout until those settle; drawn earlier, they would jump down
                  when the skeleton above is replaced (Lighthouse CLS 0.39). */}
              <div data-testid="student-class-sections" className={cn('grid gap-4 lg:grid-cols-2', contentLoading && 'hidden')}>
                {SECTIONS.map((s) => (
                  <section
                    key={s.id}
                    id={s.id}
                    data-testid={`student-class-section-${s.id}`}
                    className="scroll-mt-20 rounded-2xl border border-border bg-surface shadow-sm"
                  >
                    <h2 data-testid={`student-class-section-${s.id}-title`} className="border-b border-border px-4 py-3 font-semibold">
                      {t(`studentClass.section.${s.id}`)}
                    </h2>
                    {s.id === 'attendance' ? (
                      <div data-testid="student-class-section-attendance-body" className="p-4">
                        <StudentAttendance classId={classId} />
                        <MyAbsences classId={classId} readOnly={cls.data.read_only} />
                      </div>
                    ) : (
                      <div data-testid="student-class-section-grades-body" className="p-4">
                        <ClassGradesList classId={classId} testId="student-class-grades" />
                      </div>
                    )}
                  </section>
                ))}
              </div>
            </>
          )}
        </>
      )}
    </StudentShell>
  )
}

/** The class's AI notice (M9-T07): the professor may use an AI assistant; the grade stays theirs. */
function AiNotice({ className }: { className: string }) {
  const { t } = useI18n()
  return (
    <p data-testid="student-class-ai-notice" className={cn('flex items-start gap-2 rounded-lg bg-brand-subtle px-3 py-2 text-sm text-fg', className)}>
      <Icon testId="student-class-ai-notice-icon" name="info" className="mt-0.5 size-4 shrink-0 text-accent" />
      <span data-testid="student-class-ai-notice-text">{t('studentClass.aiNotice')}</span>
    </p>
  )
}

/**
 * The course syllabus (M2-T01), above the materials; nothing while it is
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
      className="group mb-4 rounded-2xl border border-border bg-surface shadow-sm"
      open={open}
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary
        data-testid="student-class-syllabus-title"
        className="flex min-h-12 cursor-pointer list-none items-center gap-2 px-4 py-3 font-semibold [&::-webkit-details-marker]:hidden"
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
