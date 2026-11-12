import { useQuery } from '@tanstack/react-query'
import { lazy, Suspense, useState } from 'react'
import { Link, useParams } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { StudentShell } from '../app/StudentShell'
import { myClassQuery, mySyllabusQuery } from '../auth/student-classes-api'
import { myMaterialsQuery } from '../auth/student-materials-api'
import { myQuizzesQuery, myResultsQuery } from '../auth/student-quizzes-api'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { EmptyState } from '../ui/EmptyState'
import { Icon, type IconName } from '../ui/Icon'
import { cn } from '../ui/cn'
import { SkeletonText } from '../ui/Skeleton'
import { GroupChips } from './HomePage'
import { StudentAttendance } from './StudentCheckIn'
import { MyAbsences } from './Justifications'
import { MaterialsCard } from './StudentMaterials'
import { QuizzesCard } from './StudentQuizzes'

// The Markdown renderer is a lazy chunk (never in the app shell).
const Markdown = lazy(() => import('../markdown/Markdown'))

// The student app's other screens (M1-T06): the Grades tab and the student's
// class page. Spec: docs/specs/web-app.md.

/** The Grades tab: an empty state until grades exist (M3). */
export function GradesPage() {
  const { t } = useI18n()
  return (
    <StudentShell testId="grades-shell" activeId="grades">
      <PageHeader testId="grades-header" title={t('nav.grades')} />
      <div data-testid="grades-card" className="rounded-lg border border-border bg-surface">
        <EmptyState testId="grades-empty" icon="grades" title={t('grades.emptyTitle')} description={t('grades.emptyDescription')} />
      </div>
    </StudentShell>
  )
}

/** The sections beside the materials (M2-T07): attendance (M1-T13); grades (M3) come later. */
const SECTIONS: {
  id: 'attendance' | 'grades'
  icon: IconName
}[] = [
  { id: 'attendance', icon: 'calendar' },
  { id: 'grades', icon: 'grades' },
]

/**
 * The student's class page: header (title, professor, groups, status) and
 * its sections. A pending request shows only the header and a note; a class
 * that is not (or no longer) theirs is not found. Live through the classes
 * query's prefix (membership.changed).
 */
export function StudentClassPage() {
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
  const contentLoading = syllabus.isLoading || materials.isLoading || quizzes.isLoading || results.isLoading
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
            <p data-testid="student-class-pending" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
              {t('studentClass.pending')}
            </p>
          ) : (
            <>
              {contentLoading ? (
                <SkeletonText testId="student-class-content-loading" lines={4} />
              ) : (
                <>
                  <QuizzesCard classId={classId} data={quizzes} results={results} readOnly={cls.data.read_only} />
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
                  <section key={s.id} data-testid={`student-class-section-${s.id}`} className="rounded-2xl border border-border bg-surface shadow-sm">
                    <h2 data-testid={`student-class-section-${s.id}-title`} className="border-b border-border px-4 py-3 font-semibold">
                      {t(`studentClass.section.${s.id}`)}
                    </h2>
                    {s.id === 'attendance' ? (
                      <div data-testid="student-class-section-attendance-body" className="p-4">
                        <StudentAttendance classId={classId} />
                        <MyAbsences classId={classId} readOnly={cls.data.read_only} />
                      </div>
                    ) : (
                      <p data-testid={`student-class-section-${s.id}-soon`} className="flex flex-col items-center gap-3 px-4 py-10 text-sm text-fg-muted">
                        <span
                          data-testid={`student-class-section-${s.id}-icon-wrap`}
                          className="grid size-12 place-items-center rounded-full bg-brand-subtle text-accent"
                        >
                          <Icon testId={`student-class-section-${s.id}-icon`} name={s.icon} />
                        </span>
                        {t('studentClass.soon')}
                      </p>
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
