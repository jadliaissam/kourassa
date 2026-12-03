// The course's content tab (UX6-T08, CourseContent): the outline page, which
// shows the structure only, then the card of the syllabus. The content of a
// section is on its own page (CourseSectionPage), the syllabus on its page too.
import { getRouteApi, Link } from '@tanstack/react-router'
import { useI18n } from '../i18n/i18n-context'
import { Icon } from '../ui/Icon'
import { useCourseAccess } from '../workspace/course-access'
import { CourseOutline } from './CourseOutline'

const route = getRouteApi('/workspace/$orgId/courses/$courseId')

export function CourseContent({ courseId }: { courseId: string }) {
  return (
    <div data-testid="course-content" className="flex flex-col gap-4">
      <CourseOutline courseId={courseId} />
      <SyllabusLink courseId={courseId} />
    </div>
  )
}

/** The syllabus card: "Vide" while it is not written, and the way to its page. */
function SyllabusLink({ courseId }: { courseId: string }) {
  const { t } = useI18n()
  const { orgId } = route.useParams()
  const { course } = useCourseAccess(courseId)
  const empty = !(course?.syllabus_md ?? '').trim()
  return (
    <section data-testid="syllabus-card" aria-labelledby="syllabus-card-title" className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-border bg-surface px-5 py-5 sm:px-6">
      <div data-testid="syllabus-card-text" className="flex min-w-0 flex-1 basis-80 flex-col gap-1">
        <div data-testid="syllabus-card-heading" className="flex flex-wrap items-center gap-2.5">
          <h2 data-testid="syllabus-card-title" id="syllabus-card-title" className="font-display text-title-3">
            {t('syllabus.title')}
          </h2>
          {course && empty && (
            <span data-testid="syllabus-card-empty" title={t('syllabus.emptyTip')} className="inline-flex h-6 items-center rounded-pill bg-warning-subtle px-2.5 text-micro font-semibold text-warning-fg">
              {t('outline.emptyPill')}
            </span>
          )}
        </div>
        <p data-testid="syllabus-card-hint" className="text-body-sm text-fg-muted">
          {t('syllabus.cardHint')}
        </p>
      </div>
      <Link
        data-testid="syllabus-open"
        to="/workspace/$orgId/courses/$courseId/syllabus"
        params={{ orgId, courseId }}
        className="inline-flex min-h-10 items-center gap-2 rounded-xl border border-border px-4 text-body-sm font-semibold hover:border-accent hover:bg-row-selected hover:text-accent focus-visible:outline-2 focus-visible:outline-ring"
      >
        {t('syllabus.open')}
        <Icon testId="syllabus-open-icon" name="chevronRight" size={15} mirror />
      </Link>
    </section>
  )
}
