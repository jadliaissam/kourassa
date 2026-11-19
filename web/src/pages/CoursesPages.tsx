import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useState, type FormEvent } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { Tabs } from '../ui/Tabs'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { CourseOutline } from './CourseOutline'
import { QuestionBank } from './QuestionBank'
import { ITEM_ERRORS, uploadCourseFile } from '../workspace/items-api'
import {
  COURSE_LANGUAGES,
  courseError,
  courseQuery,
  coursesQuery,
  createCourse,
  saveSyllabus,
  SYLLABUS_MAX,
  updateCourse,
  type Course,
  type CourseInput,
} from '../workspace/courses-api'

// The Markdown editor is a lazy chunk (never in the app shell).
const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))

const listRoute = getRouteApi('/workspace/$orgId/courses/')
const detailRoute = getRouteApi('/workspace/$orgId/courses/$courseId')

const inputOf = (c: CourseInput): CourseInput => ({ title: c.title, description: c.description, language: c.language })

/** Title, description and teaching language: the create dialog and the course page share them. */
function CourseFields({
  testId,
  value,
  onChange,
  error,
}: {
  testId: string
  value: CourseInput
  onChange: (v: CourseInput) => void
  error: ReturnType<typeof courseError>
}) {
  const { t } = useI18n()
  const fieldError = (f: keyof CourseInput) => (error?.field === f ? t(error.key) : undefined)
  return (
    <>
      <Input
        testId={`${testId}-title`}
        label={t('course.field.title')}
        required
        maxLength={200}
        value={value.title}
        error={fieldError('title')}
        onChange={(e) => onChange({ ...value, title: e.target.value })}
      />
      <Textarea
        testId={`${testId}-description`}
        label={t('course.field.description')}
        hint={t('course.field.descriptionHint')}
        maxLength={5000}
        value={value.description}
        error={fieldError('description')}
        onChange={(e) => onChange({ ...value, description: e.target.value })}
      />
      <Select
        testId={`${testId}-language`}
        label={t('course.field.language')}
        hint={t('course.field.languageHint')}
        value={value.language}
        error={fieldError('language')}
        onChange={(e) => onChange({ ...value, language: e.target.value as CourseInput['language'] })}
        options={COURSE_LANGUAGES.map((l) => ({ value: l, label: t(`course.language.${l}`) }))}
      />
    </>
  )
}

export function CoursesPage() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId } = listRoute.useParams()
  const courses = useInfiniteQuery(coursesQuery)
  const [creating, setCreating] = useState(false)
  const rows = courses.data?.pages.flatMap((p) => p.courses) ?? []

  return (
    <ProfessorShell orgId={orgId} active="courses">
      <PageHeader
        testId="courses-header"
        title={t('workspace.courses.title')}
        description={t('workspace.courses.description')}
        actions={
          <Button testId="courses-new" onClick={() => setCreating(true)}>
            <Icon testId="courses-new-icon" name="plus" className="size-4" />
            {t('course.new')}
          </Button>
        }
      />
      {courses.isPending ? (
        <SkeletonText testId="courses-loading" lines={4} />
      ) : courses.isError ? (
        <FormError testId="courses-error" message={t(errorMessageKey(courses.error))} />
      ) : (
        <Table<Course>
          testId="courses-table"
          caption={t('workspace.courses.title')}
          rows={rows}
          rowKey={(c) => c.id}
          empty={<EmptyState testId="courses-empty" icon="grades" title={t('workspace.courses.empty')} description={t('workspace.courses.emptyHint')} />}
          columns={[
            {
              key: 'title',
              header: t('course.field.title'),
              cell: (c) => (
                <Link
                  data-testid={`courses-link-${c.id}`}
                  to="/workspace/$orgId/courses/$courseId"
                  params={{ orgId, courseId: c.id }}
                  className="font-medium text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                >
                  {c.title}
                </Link>
              ),
            },
            {
              key: 'language',
              header: t('course.field.language'),
              cell: (c) => (
                <Badge testId={`courses-language-${c.id}`} tone="neutral">
                  {t(`course.language.${c.language}`)}
                </Badge>
              ),
            },
            {
              key: 'updated',
              header: t('course.col.updated'),
              cell: (c) => (
                <span data-testid={`courses-updated-${c.id}`} className="whitespace-nowrap tabular-nums text-fg-muted">
                  {fmt.dateTime(c.updated_at)}
                </span>
              ),
            },
          ]}
        />
      )}
      {courses.hasNextPage && (
        <div data-testid="courses-more" className="mt-4 flex justify-center">
          <Button testId="courses-load-more" variant="secondary" loading={courses.isFetchingNextPage} onClick={() => void courses.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
      <CreateCourseModal orgId={orgId} open={creating} onClose={() => setCreating(false)} />
    </ProfessorShell>
  )
}

function CreateCourseModal({ orgId, open, onClose }: { orgId: string; open: boolean; onClose: () => void }) {
  const { t, locale } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const toast = useToast()
  const blank = (): CourseInput => ({ title: '', description: '', language: locale })
  const [draft, setDraft] = useState<CourseInput>(blank)
  const create = useMutation({
    mutationFn: () => createCourse(queryClient, draft),
    // Owner rule: after a create, the list without filters.
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('course.created') })
      close()
      void navigate({ to: '/workspace/$orgId/courses', params: { orgId } })
    },
  })
  const err = courseError(create.error)

  function close() {
    setDraft(blank())
    create.reset()
    onClose()
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!create.isPending) create.mutate()
  }

  return (
    <Modal
      testId="course-create"
      open={open}
      onClose={close}
      title={t('course.new')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="course-create-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="course-create-submit" type="submit" form="course-create-form" loading={create.isPending}>
            {t('common.create')}
          </Button>
        </>
      }
    >
      <form id="course-create-form" data-testid="course-create-form" onSubmit={submit} className="flex flex-col gap-4">
        <CourseFields testId="course-new" value={draft} onChange={setDraft} error={err} />
        {err && err.field === null && <FormError testId="course-create-error" message={t(err.key)} />}
      </form>
    </Modal>
  )
}

export function CoursePage() {
  const { t } = useI18n()
  const { orgId, courseId } = detailRoute.useParams()
  const course = useQuery(courseQuery(courseId))
  return (
    <ProfessorShell orgId={orgId} active="courses">
      <BackLink testId="course-back" to="/workspace/$orgId/courses" params={{ orgId }}>
        {t('workspace.courses.title')}
      </BackLink>
      {course.isPending ? (
        <SkeletonText testId="course-loading" lines={4} />
      ) : course.isError ? (
        isApiError(course.error) && course.error.status === 404 ? (
          <EmptyState testId="course-missing" icon="grades" title={t('course.missing')} />
        ) : (
          <FormError testId="course-error" message={t(errorMessageKey(course.error))} />
        )
      ) : (
        <CourseDetail key={course.data.id} course={course.data} />
      )}
    </ProfessorShell>
  )
}

function CourseDetail({ course }: { course: Course }) {
  const { t } = useI18n()
  const { orgId } = detailRoute.useParams()
  const search = detailRoute.useSearch()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const toast = useToast()
  const saved = inputOf(course)
  const [draft, setDraft] = useState(saved)
  const dirty = JSON.stringify(draft) !== JSON.stringify(saved)
  // Owner rule: after an edit, the item's detail page (this one).
  const save = useMutation({
    mutationFn: () => updateCourse(queryClient, course.id, draft),
    onSuccess: (c) => {
      setDraft(inputOf(c))
      toast.push({ kind: 'success', message: t('course.saved') })
    },
  })
  const err = courseError(save.error)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (dirty && !save.isPending) save.mutate()
  }

  const content = (
    <>
      <form data-testid="course-form" onSubmit={submit} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
        <CourseFields testId="course" value={draft} onChange={setDraft} error={err} />
        {err && err.field === null && <FormError testId="course-save-error" message={t(err.key)} />}
        <div data-testid="course-actions" className="flex justify-end gap-2">
          <Button testId="course-reset" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setDraft(saved)}>
            {t('common.cancel')}
          </Button>
          <Button testId="course-save" type="submit" disabled={!dirty} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      </form>
      <CourseOutline courseId={course.id} />
      <SyllabusCard course={course} />
    </>
  )
  return (
    <>
      <PageHeader testId="course-header" title={course.title} />
      <Tabs
        testId="course-tabs"
        // Its change navigates: Enter or Space selects, the arrows only move the focus.
        activation="manual"
        label={t('course.tabs')}
        value={search.tab ?? 'content'}
        onChange={(id) =>
          void navigate({ to: '/workspace/$orgId/courses/$courseId', params: { orgId, courseId: course.id }, search: { tab: id === 'questions' ? 'questions' : undefined }, replace: true })
        }
        tabs={[
          // Kept mounted: the course's and the syllabus' unsaved text survives a look at the bank.
          { id: 'content', label: t('course.tab.content'), content, keepMounted: true },
          { id: 'questions', label: t('course.tab.questions'), content: <QuestionBank orgId={orgId} courseId={course.id} courseLanguage={course.language} filter={{ tag: search.tag, kind: search.kind, retired: search.retired }} /> },
        ]}
      />
    </>
  )
}

/** The syllabus (M2-T01): edited in Markdown; every linked class's students read it. */
function SyllabusCard({ course }: { course: Course }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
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
    if (dirty && !save.isPending) save.mutate()
  }
  return (
    <form data-testid="syllabus-form" onSubmit={submit} className="mt-6 flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="syllabus-heading">
        <h2 data-testid="syllabus-title" className="text-base font-semibold">
          {t('syllabus.title')}
        </h2>
        <p data-testid="syllabus-hint" className="text-sm text-fg-muted">
          {t('syllabus.hint')}
        </p>
      </div>
      <Suspense fallback={<SkeletonText testId="syllabus-loading" lines={6} />}>
        <MarkdownEditor
          testId="syllabus"
          label={t('syllabus.label')}
          value={draft}
          maxLength={SYLLABUS_MAX}
          error={save.isError ? t(errorMessageKey(save.error, { invalid_syllabus: 'syllabus.error' })) : undefined}
          onChange={setDraft}
          onImage={async (file) => (await uploadCourseFile(course.id, file, true)).url}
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
    </form>
  )
}
