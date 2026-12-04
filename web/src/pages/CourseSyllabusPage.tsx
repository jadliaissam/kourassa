// The syllabus page (UX6-T08, from the card of M2-T01): a back link to the
// outline, the title, the classes whose students always see it, the save
// state, then the Markdown editor with the live "Aperçu étudiant" side by
// side. The data, the route and the save rules are M2-T01's: Markdown up to
// SYLLABUS_MAX characters, saved with the button, read only for `read` and
// `copy` collaborators, no image upload for an editor.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useState, type FormEvent } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Breadcrumb } from '../ui/Breadcrumb'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { courseClassesQuery, courseQuery, saveSyllabus, SYLLABUS_MAX, isOwner, type Course } from '../workspace/courses-api'
import { ITEM_ERRORS, uploadCourseFile } from '../workspace/items-api'
import { useCourseAccess } from '../workspace/course-access'
import { readingMinutes } from '../workspace/reading-time'
import { ProfessorShell } from '../workspace/ProfessorShell'

const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))
const Markdown = lazy(() => import('../markdown/Markdown'))
const route = getRouteApi('/workspace/$orgId/courses/$courseId/syllabus')

export function CourseSyllabusPage() {
  const { t } = useI18n()
  const { orgId, courseId } = route.useParams()
  const navigate = useNavigate()
  const course = useQuery(courseQuery(courseId))
  const base = `/workspace/${encodeURIComponent(orgId)}/courses`
  return (
    <ProfessorShell orgId={orgId} active="courses">
      <Breadcrumb
        testId="syllabus-crumbs"
        label={t('course.breadcrumb')}
        items={[
          { id: 'courses', label: t('workspace.courses.title'), href: base },
          ...(course.data ? [{ id: 'course', label: course.data.title, href: `${base}/${encodeURIComponent(courseId)}` }] : []),
          { id: 'current', label: t('syllabus.title') },
        ]}
        className="mb-3"
        onNavigate={(c) => void navigate(c.id === 'courses' ? { to: '/workspace/$orgId/courses', params: { orgId } } : { to: '/workspace/$orgId/courses/$courseId', params: { orgId, courseId } })}
      />
      <BackLink testId="syllabus-back" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId }}>
        {t('section.backToOutline')}
      </BackLink>
      {course.isPending ? (
        <SkeletonText testId="syllabus-page-loading" lines={6} />
      ) : course.isError ? (
        isApiError(course.error) && course.error.status === 404 ? (
          <EmptyState testId="course-missing" icon="fileText" title={t('course.missing')} />
        ) : (
          <FormError testId="syllabus-page-error" message={t(errorMessageKey(course.error))} />
        )
      ) : (
        <Syllabus key={course.data.id} course={course.data} />
      )}
    </ProfessorShell>
  )
}

function Syllabus({ course }: { course: Course }) {
  const { t } = useI18n()
  const owner = isOwner(course)
  const { canEdit } = useCourseAccess(course.id)
  const queryClient = useQueryClient()
  const toast = useToast()
  const classes = useQuery({ ...courseClassesQuery(course.id), enabled: owner }).data ?? []
  const saved = course.syllabus_md ?? ''
  const [draft, setDraft] = useState(saved)
  const dirty = draft !== saved
  const save = useMutation({
    mutationFn: () => saveSyllabus(queryClient, course.id, draft),
    onSuccess: (c) => {
      setDraft(c.syllabus_md ?? '')
      toast.push({ kind: 'success', message: t('syllabus.saved') })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (canEdit && dirty && !save.isPending) save.mutate()
  }
  const head = (
    <header data-testid="syllabus-heading" className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 rounded-3xl border border-border bg-surface px-5 py-4 max-md:rounded-2xl max-md:px-4">
      <div data-testid="syllabus-heading-text" className="flex min-w-0 flex-col gap-1.5">
        <h1 data-testid="syllabus-title" className="font-display text-title-2">
          {t('syllabus.title')}
        </h1>
        <div data-testid="syllabus-visible" className="flex flex-wrap items-center gap-x-2 gap-y-1 text-caption text-fg-muted">
          <span data-testid="syllabus-visible-text">{t('syllabus.alwaysVisible')}</span>
          {classes.map((c) => (
            <span key={c.id} data-testid={`syllabus-class-${c.id}`} dir="auto" className="rounded-pill bg-accent-subtle px-2.5 py-0.5 text-micro font-semibold text-accent">
              {c.title}
            </span>
          ))}
        </div>
      </div>
      {canEdit && (
        <span data-testid="syllabus-state" role="status" data-dirty={dirty || undefined} className="text-body-sm text-fg-muted">
          {save.isPending ? t('courseContent.autosave.saving') : dirty ? t('syllabus.unsaved') : t('syllabus.upToDate')}
        </span>
      )}
    </header>
  )
  if (!canEdit) {
    // `read` and `copy` collaborators: the rendered text, no editor.
    return (
      <section data-testid="syllabus-readonly" aria-labelledby="syllabus-title" className="flex flex-col gap-4">
        {head}
        <div data-testid="syllabus-ro-card" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
          <p data-testid="syllabus-ro-hint" className="text-sm text-fg-muted">
            {t('course.syllabus.readOnly')}
          </p>
          <Suspense fallback={<SkeletonText testId="syllabus-ro-loading" lines={6} />}>
            <Markdown testId="syllabus-rendered" source={saved} />
          </Suspense>
        </div>
      </section>
    )
  }
  return (
    <form data-testid="syllabus-form" onSubmit={submit} className="flex flex-col gap-4">
      {head}
      <div data-testid="syllabus-card" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-4 shadow-sm sm:p-5">
        <p data-testid="syllabus-hint" className="text-sm text-fg-muted">
          {t('syllabus.hint')} · {t('courseContent.reading', { minutes: readingMinutes(draft) })}
        </p>
        <Suspense fallback={<SkeletonText testId="syllabus-loading" lines={6} />}>
          <MarkdownEditor
            testId="syllabus"
            label={t('syllabus.label')}
            value={draft}
            maxLength={SYLLABUS_MAX}
            error={save.isError ? t(errorMessageKey(save.error, { invalid_syllabus: 'syllabus.error' })) : undefined}
            onChange={setDraft}
            // Uploads to a course are its owner's: an editor writes text only.
            onImage={owner ? async (file) => (await uploadCourseFile(course.id, file, true)).url : undefined}
            imageError={(err) => t(errorMessageKey(err, ITEM_ERRORS))}
          />
        </Suspense>
        <div data-testid="syllabus-actions" className="flex justify-end gap-2">
          <Button testId="syllabus-reset" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setDraft(saved)}>
            {t('common.cancel')}
          </Button>
          <Button testId="syllabus-save" type="submit" disabled={!dirty} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      </div>
    </form>
  )
}
