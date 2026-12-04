// A section's or chapter's own page (UX6-T08): the same page for both. The
// breadcrumb is Courses > course (> section, for a chapter) > this one; a back
// link returns to the outline; the body is CourseChapter. A section of another
// course, or a deleted one, is "introuvable", with the back link.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Breadcrumb } from '../ui/Breadcrumb'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { courseQuery } from '../workspace/courses-api'
import { useCourseAccess } from '../workspace/course-access'
import { flattenOutline } from '../workspace/outline'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { deleteSection, sectionReleasesQuery, sectionsKey, sectionsQuery, type Section } from '../workspace/sections-api'
import { CourseChapter } from './CourseChapter'

const route = getRouteApi('/workspace/$orgId/courses/$courseId/sections/$sectionId')

export function CourseSectionPage() {
  const { t } = useI18n()
  const { orgId, courseId, sectionId } = route.useParams()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const toast = useToast()
  const course = useQuery(courseQuery(courseId))
  const outline = useQuery(sectionsQuery(courseId))
  const { owner } = useCourseAccess(courseId)
  const [deleting, setDeleting] = useState<Section | null>(null)
  const nodes = flattenOutline(outline.data ?? [])
  const at = nodes.findIndex((n) => n.section.id === sectionId)
  const node = nodes[at]
  const toOutline = () => void navigate({ to: '/workspace/$orgId/courses/$courseId', params: { orgId, courseId }, replace: true })
  const open = (id: string) => void navigate({ to: '/workspace/$orgId/courses/$courseId/sections/$sectionId', params: { orgId, courseId, sectionId: id } })
  const remove = useMutation({
    mutationFn: (s: Section) => deleteSection(qc, courseId, s.id),
    onSuccess: () => {
      setDeleting(null)
      toast.push({ kind: 'success', message: t('outline.deleted') })
      toOutline()
    },
    // Gone already (another tab) or failed: say so, and show the outline as it is.
    onError: () => void qc.invalidateQueries({ queryKey: sectionsKey(courseId) }),
  })
  // The classes whose students see (or will see) it: the confirmation names them (owner only).
  const releasing = useQuery({ ...sectionReleasesQuery(courseId, deleting?.id ?? ''), enabled: owner && deleting !== null }).data ?? []
  const releasedIn = releasing.length > 0 ? ' ' + t('outline.deleteReleased', { classes: releasing.map((c) => `${c.title} (${c.org_name})`).join(', ') }) : ''
  const base = `/workspace/${encodeURIComponent(orgId)}/courses`
  const crumbs = [
    { id: 'courses', label: t('workspace.courses.title'), href: base },
    ...(course.data ? [{ id: 'course', label: course.data.title, href: `${base}/${encodeURIComponent(courseId)}` }] : []),
    ...(node?.parent
      ? [{ id: 'section', label: t('courseContent.where', { n: node.number, title: node.parent.title }), href: `${base}/${encodeURIComponent(courseId)}/sections/${encodeURIComponent(node.parent.id)}` }]
      : []),
    ...(node ? [{ id: 'current', label: node.parent ? node.section.title : t('courseContent.where', { n: node.number, title: node.section.title }) }] : []),
  ]
  const missing = (testId: string, title: string) => <EmptyState testId={testId} icon="fileText" title={title} />
  return (
    <ProfessorShell orgId={orgId} active="courses">
      <Breadcrumb
        testId="section-crumbs"
        label={t('course.breadcrumb')}
        items={crumbs}
        className="mb-3"
        onNavigate={(c) => {
          if (c.id === 'courses') void navigate({ to: '/workspace/$orgId/courses', params: { orgId } })
          else if (c.id === 'course') toOutline()
          else if (node?.parent) open(node.parent.id)
        }}
      />
      <BackLink testId="section-back" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId }}>
        {t('section.backToOutline')}
      </BackLink>
      {course.isPending || outline.isPending ? (
        <SkeletonText testId="section-loading" lines={6} />
      ) : course.isError ? (
        isApiError(course.error) && course.error.status === 404 ? (
          missing('course-missing', t('course.missing'))
        ) : (
          <FormError testId="section-error" message={t(errorMessageKey(course.error))} />
        )
      ) : outline.isError ? (
        isApiError(outline.error) && outline.error.status === 404 ? (
          missing('section-missing', t('section.missing'))
        ) : (
          <FormError testId="section-error" message={t(errorMessageKey(outline.error))} />
        )
      ) : !node ? (
        missing('section-missing', t('section.missing'))
      ) : (
        <CourseChapter
          key={node.section.id}
          courseId={courseId}
          node={node}
          sectionCount={outline.data.length}
          prev={nodes[at - 1]}
          next={nodes[at + 1]}
          onSelect={open}
          onDelete={() => setDeleting(node.section)}
        />
      )}
      <ConfirmModal
        testId="outline-delete"
        open={deleting !== null}
        title={deleting ? t(deleting.parent_id ? 'outline.deleteChapter' : 'outline.deleteSection', { title: deleting.title }) : ''}
        body={
          (deleting && !deleting.parent_id && (deleting.chapters?.length ?? 0) > 0 ? t('outline.deleteBodyChapters', { count: deleting.chapters!.length }) : t('outline.deleteBody')) +
          releasedIn +
          ' ' +
          t('outline.deleteUnlocks')
        }
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting)}
        error={
          remove.isError
            ? t(
                errorMessageKey(remove.error, {
                  not_found: 'outline.error.gone',
                  used_by_classes: 'outline.error.usedByClasses',
                }),
              )
            : undefined
        }
        onClose={() => {
          setDeleting(null)
          remove.reset()
        }}
      />
    </ProfessorShell>
  )
}
