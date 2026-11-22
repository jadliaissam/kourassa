// The course's "Classes liées" tab (UX6-T04, owner only): the owner's classes
// that use the course, in any of their orgs, with the semester and the
// students; each links to its class.
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Badge } from '../ui/Badge'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { ListRowContent } from '../ui/ListRow'
import { listRowClasses } from '../ui/list-row-styles'
import { SkeletonText } from '../ui/Skeleton'
import { courseClassesQuery } from '../workspace/courses-api'

export function CourseClasses({ courseId }: { courseId: string }) {
  const { t } = useI18n()
  const classes = useQuery(courseClassesQuery(courseId))
  if (classes.isPending) return <SkeletonText testId="course-classes-loading" lines={3} />
  if (classes.isError) return <FormError testId="course-classes-error" message={t(errorMessageKey(classes.error))} />
  if (classes.data.length === 0) return <EmptyState testId="course-classes-empty" icon="users" title={t('courseClasses.emptyTitle')} description={t('courseClasses.emptyHint')} />
  return (
    <section data-testid="course-classes" aria-label={t('course.tab.classes')} className="overflow-hidden rounded-3xl border border-border bg-surface max-md:rounded-2xl">
      <ul data-testid="course-classes-list" className="flex flex-col [&>li:first-child>a]:border-t-0">
        {classes.data.map((c) => (
          <li key={c.id} data-testid={`course-class-${c.id}`}>
            <Link
              data-testid={`course-class-${c.id}-link`}
              to="/workspace/$orgId/classes/$classId"
              params={{ orgId: c.org_id, classId: c.id }}
              className={listRowClasses('entity', true)}
            >
              <ListRowContent
                testId={`course-class-${c.id}-row`}
                leading={<Icon testId={`course-class-${c.id}-icon`} name="users" size={18} className="text-fg-muted" />}
                title={<span data-testid={`course-class-${c.id}-title`} dir="auto">{c.title}</span>}
                badges={c.archived ? <Badge testId={`course-class-${c.id}-archived`}>{t('courseClasses.archived')}</Badge> : undefined}
                meta={
                  <>
                    <span data-testid={`course-class-${c.id}-semester`} dir="auto">
                      {c.semester_label} · {c.org_name}
                    </span>
                    <span data-testid={`course-class-${c.id}-students`}>{t('courseClasses.students', { count: c.students })}</span>
                  </>
                }
                chevron
              />
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}
