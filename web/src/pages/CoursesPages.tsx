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
import { Breadcrumb } from '../ui/Breadcrumb'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { MediaImage } from '../ui/MediaImage'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { Tabs } from '../ui/Tabs'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { CourseClasses } from './CourseClasses'
import { CourseContent } from './CourseContent'
import { QuestionBank } from './QuestionBank'
import { ShareCourseDialog } from './ShareCourseDialog'
import { CourseMedia } from '../workspace/CourseMedia'
import { ITEM_ERRORS, uploadCourseFile } from '../workspace/items-api'
import {
  COURSE_LANGUAGES,
  courseError,
  courseQuery,
  createCourse,
  isOwner,
  canEditContent,
  saveSyllabus,
  coursesListQuery,
  SYLLABUS_MAX,
  updateCourse,
  type Course,
  type CourseInput,
} from '../workspace/courses-api'

// The Markdown editor is a lazy chunk (never in the app shell).
const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))
const Markdown = lazy(() => import('../markdown/Markdown'))

const listRoute = getRouteApi('/workspace/$orgId/courses/')
const detailRoute = getRouteApi('/workspace/$orgId/courses/$courseId')

const inputOf = (c: CourseInput): CourseInput => ({ title: c.title, description: c.description, language: c.language })

/** Title, description and teaching language: the create dialog and the course page share them. */
function CourseFields({
  testId,
  value,
  onChange,
  error,
  readOnly = false,
}: {
  testId: string
  value: CourseInput
  onChange: (v: CourseInput) => void
  error: ReturnType<typeof courseError>
  /** A collaborator reads these; only the owner changes them. */
  readOnly?: boolean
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
        readOnly={readOnly}
        value={value.title}
        error={fieldError('title')}
        onChange={(e) => onChange({ ...value, title: e.target.value })}
      />
      <Textarea
        testId={`${testId}-description`}
        label={t('course.field.description')}
        hint={t('course.field.descriptionHint')}
        maxLength={5000}
        readOnly={readOnly}
        value={value.description}
        error={fieldError('description')}
        onChange={(e) => onChange({ ...value, description: e.target.value })}
      />
      <Select
        testId={`${testId}-language`}
        label={t('course.field.language')}
        hint={t('course.field.languageHint')}
        value={value.language}
        disabled={readOnly}
        error={fieldError('language')}
        onChange={(e) => onChange({ ...value, language: e.target.value as CourseInput['language'] })}
        options={COURSE_LANGUAGES.map((l) => ({ value: l, label: t(`course.language.${l}`) }))}
      />
    </>
  )
}

export function CoursesPage() {
  const { t } = useI18n()
  const { orgId } = listRoute.useParams()
  const [creating, setCreating] = useState(false)
  const [list, setList] = useState<'mine' | 'shared'>('mine')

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
      <Tabs
        testId="courses-lists"
        label={t('courses.list.tabs')}
        value={list}
        onChange={(id) => setList(id === 'shared' ? 'shared' : 'mine')}
        tabs={[
          { id: 'mine', label: t('courses.list.mine'), content: <CoursesTable orgId={orgId} shared={false} /> },
          { id: 'shared', label: t('courses.list.shared'), content: <CoursesTable orgId={orgId} shared /> },
        ]}
      />
      <CreateCourseModal orgId={orgId} open={creating} onClose={() => setCreating(false)} />
    </ProfessorShell>
  )
}

/** The professor's own courses, or (shared) the colleagues' courses shared with them, with the owner and the access. */
function CoursesTable({ orgId, shared }: { orgId: string; shared: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const courses = useInfiniteQuery(coursesListQuery(shared))
  const rows = courses.data?.pages.flatMap((p) => p.courses) ?? []
  // Ids and test ids of the own list are unchanged; the shared list's carry `shared-`.
  const p = shared ? 'courses-shared' : 'courses'
  return (
    <div data-testid={`${p}-list`} className="mt-4">
      {courses.isPending ? (
        <SkeletonText testId={`${p}-loading`} lines={4} />
      ) : courses.isError ? (
        <FormError testId={`${p}-error`} message={t(errorMessageKey(courses.error))} />
      ) : (
        <Table<Course>
          testId={`${p}-table`}
          caption={t(shared ? 'courses.list.shared' : 'workspace.courses.title')}
          rows={rows}
          rowKey={(c) => c.id}
          empty={
            shared ? (
              <EmptyState testId="courses-shared-empty" icon="fileText" title={t('courses.shared.empty')} description={t('courses.shared.emptyHint')} />
            ) : (
              <EmptyState testId="courses-empty" icon="fileText" title={t('workspace.courses.empty')} description={t('workspace.courses.emptyHint')} />
            )
          }
          columns={[
            {
              key: 'title',
              header: t('course.field.title'),
              cell: (c) => (
                <span data-testid={`${p}-title-${c.id}`} className="inline-flex items-center gap-2">
                  <MediaImage testId={`${p}-logo-${c.id}`} url={c.logo_url} queryKey={coursesListQuery(shared).queryKey} lazy className="size-7" />
                  <Link
                    data-testid={`${p}-link-${c.id}`}
                    to="/workspace/$orgId/courses/$courseId"
                    params={{ orgId, courseId: c.id }}
                    className="font-medium text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                  >
                    {c.title}
                  </Link>
                </span>
              ),
            },
            ...(shared
              ? [
                  {
                    key: 'owner',
                    header: t('course.col.owner'),
                    cell: (c: Course) => (
                      <span data-testid={`courses-shared-owner-${c.id}`} dir="auto">
                        {c.owner?.display_name}
                      </span>
                    ),
                  },
                  {
                    key: 'access',
                    header: t('course.col.access'),
                    cell: (c: Course) => (
                      <Badge testId={`courses-shared-access-${c.id}`} tone="brand">
                        {t(`course.access.${c.access ?? 'read'}`)}
                      </Badge>
                    ),
                  },
                ]
              : []),
            {
              key: 'language',
              header: t('course.field.language'),
              cell: (c) => (
                <Badge testId={`${p}-language-${c.id}`} tone="neutral">
                  {t(`course.language.${c.language}`)}
                </Badge>
              ),
            },
            {
              key: 'updated',
              header: t('course.col.updated'),
              cell: (c) => (
                <span data-testid={`${p}-updated-${c.id}`} className="whitespace-nowrap tabular-nums text-fg-muted">
                  {fmt.dateTime(c.updated_at)}
                </span>
              ),
            },
          ]}
        />
      )}
      {courses.hasNextPage && (
        <div data-testid={`${p}-more`} className="mt-4 flex justify-center">
          <Button testId={`${p}-load-more`} variant="secondary" loading={courses.isFetchingNextPage} onClick={() => void courses.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
    </div>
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
      {!course.isSuccess && (
        <BackLink testId="course-back" to="/workspace/$orgId/courses" params={{ orgId }}>
          {t('workspace.courses.title')}
        </BackLink>
      )}
      {course.isPending ? (
        <SkeletonText testId="course-loading" lines={4} />
      ) : course.isError ? (
        isApiError(course.error) && course.error.status === 404 ? (
          <EmptyState testId="course-missing" icon="fileText" title={t('course.missing')} />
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
  const owner = isOwner(course)
  const [sharing, setSharing] = useState(false)
  const [info, setInfo] = useState(false)
  const saved = inputOf(course)
  const [draft, setDraft] = useState(saved)
  const dirty = JSON.stringify(draft) !== JSON.stringify(saved)
  // Owner rule: after an edit, the item's detail page (this one).
  const save = useMutation({
    mutationFn: () => updateCourse(queryClient, course.id, draft),
    onSuccess: (c) => {
      setDraft(inputOf(c))
      setInfo(false)
      toast.push({ kind: 'success', message: t('course.saved') })
    },
  })
  const err = courseError(save.error)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (owner && dirty && !save.isPending) save.mutate()
  }

  const content = (
    <>
      <MediaImage testId="course-cover" url={course.banner_url} queryKey={courseQuery(course.id).queryKey} banner className="mt-4" />
      <CourseContent courseId={course.id} />
      <SyllabusCard course={course} />
      <CourseMedia course={course} />
    </>
  )
  const language = t(`course.language.${course.language}`)
  return (
    <>
      <PageHeader
        testId="course-header"
        title={course.title}
        logo={<MediaImage testId="course-header-logo" url={course.logo_url} queryKey={courseQuery(course.id).queryKey} className="size-10" />}
        breadcrumb={
          <Breadcrumb
            testId="course-crumbs"
            label={t('course.breadcrumb')}
            items={[
              { id: 'courses', label: t('workspace.courses.title'), href: `/workspace/${encodeURIComponent(orgId)}/courses` },
              { id: 'course', label: course.title },
            ]}
            onNavigate={() => void navigate({ to: '/workspace/$orgId/courses', params: { orgId } })}
          />
        }
        description={[course.description.trim().split('\n')[0], language, owner && course.class_count ? t('course.usedBy', { count: course.class_count }) : ''].filter(Boolean).join(' · ')}
        actions={
          <>
            <Button testId="course-info-open" variant="secondary" onClick={() => setInfo(true)}>
              <Icon testId="course-info-open-icon" name="pencil" className="size-4" />
              {t('course.info.open')}
            </Button>
            {owner && (
              <Button testId="course-share" variant="secondary" onClick={() => setSharing(true)}>
                <Icon testId="course-share-icon" name="userPlus" className="size-4" />
                {t('share.open')}
              </Button>
            )}
          </>
        }
      />
      <Modal
        testId="course-info"
        open={info}
        onClose={() => {
          setInfo(false)
          setDraft(saved)
          save.reset()
        }}
        title={t('course.info.title')}
        closeLabel={t('common.close')}
        busy={save.isPending}
        footer={
          owner ? (
            <>
              <Button
                testId="course-reset"
                variant="ghost"
                disabled={save.isPending}
                onClick={() => {
                  setInfo(false)
                  setDraft(saved)
                  save.reset()
                }}
              >
                {t('common.cancel')}
              </Button>
              <Button testId="course-save" type="submit" form="course-form" disabled={!dirty} loading={save.isPending}>
                {t('common.save')}
              </Button>
            </>
          ) : undefined
        }
      >
        <form id="course-form" data-testid="course-form" onSubmit={submit} className="flex flex-col gap-4">
          <CourseFields testId="course" value={draft} onChange={setDraft} error={err} readOnly={!owner} />
          {err && err.field === null && <FormError testId="course-save-error" message={t(err.key)} />}
          {!owner && (
            <p data-testid="course-owner-only" className="text-sm text-fg-muted">
              {t('course.ownerOnlyHint')}
            </p>
          )}
        </form>
      </Modal>
      {!owner && (
        <p data-testid="course-shared-by" role="status" className="mb-4 flex flex-wrap items-center gap-2 rounded-xl bg-brand-subtle px-3 py-2 text-sm text-accent">
          <Icon testId="course-shared-by-icon" name="info" className="size-4 shrink-0" />
          <span data-testid="course-shared-by-text" dir="auto">{t('course.sharedBy', { name: course.owner?.display_name ?? '', access: t(`course.access.${course.access ?? 'read'}`) })}</span>
        </p>
      )}
      {owner && <ShareCourseDialog courseId={course.id} open={sharing} onClose={() => setSharing(false)} />}
      <Tabs
        testId="course-tabs"
        // Its change navigates: Enter or Space selects, the arrows only move the focus.
        activation="manual"
        label={t('course.tabs')}
        value={search.tab ?? 'content'}
        onChange={(id) =>
          void navigate({ to: '/workspace/$orgId/courses/$courseId', params: { orgId, courseId: course.id }, search: { tab: id === 'questions' || id === 'classes' ? id : undefined }, replace: true })
        }
        tabs={[
          // Kept mounted: the course's and the syllabus' unsaved text survives a look at the bank.
          { id: 'content', label: t('course.tab.content'), content, keepMounted: true },
          {
            id: 'questions',
            label: t('course.tab.questions'),
            badge: course.question_count === undefined ? undefined : { text: String(course.question_count), label: t('course.tab.count', { count: course.question_count }), tone: 'muted' },
            content: <QuestionBank orgId={orgId} courseId={course.id} courseLanguage={course.language} filter={{ tag: search.tag, kind: search.kind, retired: search.retired, untagged: search.untagged, unused: search.unused }} />,
          },
          ...(owner
            ? [
                {
                  id: 'classes',
                  label: t('course.tab.classes'),
                  badge: course.class_count === undefined ? undefined : { text: String(course.class_count), label: t('course.tab.count', { count: course.class_count }), tone: 'muted' as const },
                  content: <CourseClasses courseId={course.id} />,
                },
              ]
            : []),
        ]}
      />
    </>
  )
}

/** The syllabus (M2-T01): edited in Markdown; every linked class's students read it. */
function SyllabusCard({ course }: { course: Course }) {
  const { t } = useI18n()
  const owner = isOwner(course)
  const canEdit = canEditContent(course)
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
    if (canEdit && dirty && !save.isPending) save.mutate()
  }
  if (!canEdit) {
    // `read` and `copy` collaborators: the rendered text, no editor.
    return (
      <section data-testid="syllabus-readonly" aria-labelledby="syllabus-title" className="mt-6 flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
        <div data-testid="syllabus-ro-heading">
          <h2 data-testid="syllabus-ro-title" id="syllabus-title" className="text-base font-semibold">
            {t('syllabus.title')}
          </h2>
          <p data-testid="syllabus-ro-hint" className="text-sm text-fg-muted">
            {t('course.syllabus.readOnly')}
          </p>
        </div>
        <Suspense fallback={<SkeletonText testId="syllabus-ro-loading" lines={6} />}>
          <Markdown testId="syllabus-rendered" source={saved} />
        </Suspense>
      </section>
    )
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
          layout="stacked"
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
    </form>
  )
}
