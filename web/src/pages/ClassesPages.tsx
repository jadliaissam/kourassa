import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useLocation, useNavigate, useRouter } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useState, type FormEvent, Fragment } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Breadcrumb } from '../ui/Breadcrumb'
import { buttonClasses } from '../ui/button-styles'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { MediaImage } from '../ui/MediaImage'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { Tabs } from '../ui/Tabs'
import { useToast } from '../ui/toast-context'
import {
  CLASS_DEFAULTS,
  classError,
  classesQuery,
  classQuery,
  createClass,
  orgYearsQuery,
  setClassArchived,
  settingsOf,
  updateClass,
  type ClassSettings,
  type SchoolClass,
} from '../workspace/classes-api'
import { coursesQuery } from '../workspace/courses-api'
import { useHoursInputs } from '../workspace/use-hours-inputs'
import { AttendanceTab, StartSessionButton } from './ClassAttendance'
import { ClassAbsenceLimit, ClassEmailSettings } from './ClassEmailSettings'
import { ClassAiSettings } from './ClassAiSettings'
import { HoursFields } from './ClassHoursFields'
import { ClassEngagement } from './ClassEngagement'
import { ClassRisk } from './ClassRisk'
import { StudentsTab } from './ClassStudents'
import { ClassOverview } from './ClassOverview'
import { ClassSectionNav } from './ClassSectionNav'
import { useIsPhone } from '../ui/useIsPhone'
import { GradesTab } from './ClassGrades'
import { LabsTab } from './ClassLabs'
import { AssignmentsTab } from './ClassAssignments'
import { QuizzesTab } from './ClassQuizzes'
import { AnnouncementsTab } from './ClassAnnouncements'
import { DiscussionTab } from './ClassChat'
import type { DiscussionNav, DiscussionPlace } from './discussion-nav'
import { unreadBadge } from '../app/chat-hooks'
import { ClassMedia } from '../workspace/ClassMedia'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { myOrgsQuery } from '../workspace/workspace-api'
import { overviewQuery, useRefreshOverviewOnChange, type ClassOverviewCounts } from '../workspace/overview-api'
import type { TabItem } from '../ui/Tabs'
import type { TranslateFn } from '../i18n/translate'

// The Supports tab (UX6-T02) leaves the app shell: it loads when the tab opens.
const MaterialsTab = lazy(() => import('./ClassMaterials').then((m) => ({ default: m.MaterialsTab })))

const listRoute = getRouteApi('/workspace/$orgId/')
const detailRoute = getRouteApi('/workspace/$orgId/classes/$classId')

declare module '@tanstack/history' {
  interface HistoryState {
    /** This entry was pushed from inside the phone Discussion's flow (UX3-T07): the bar's back is the browser's back. */
    chatFlow?: boolean
  }
}

/** The class page's tabs, in the artboard's order; the settings come last, pushed to the end (UX2-T02). */
const CLASS_TABS = ['overview', 'announcements', 'discussion', 'students', 'attendance', 'materials', 'quizzes', 'assignments', 'labs', 'grades', 'settings'] as const
type ClassTab = (typeof CLASS_TABS)[number]

type FieldError = ReturnType<typeof classError>

type NumField = 'default_session_minutes' | 'default_late_after_minutes' | 'qr_step_seconds'

/** The settings' number fields, their bounds (the server's) and messages. */
const NUM_FIELDS = {
  default_session_minutes: { min: 10, max: 480, error: 'class.error.sessionMinutes' },
  default_late_after_minutes: { min: 0, max: 120, error: 'class.error.lateAfter' },
  qr_step_seconds: { min: 10, max: 120, error: 'class.error.qrStep' },
} as const

/** Title, course and semester: the create dialog and the settings form share them. */
function LinkFields({ testId, value, onChange, error }: { testId: string; value: ClassSettings; onChange: (v: ClassSettings) => void; error: FieldError }) {
  const { t } = useI18n()
  const courses = useInfiniteQuery(coursesQuery)
  const years = useQuery(orgYearsQuery)
  // Every course is offered (a professor has few): the next pages load in turn.
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = courses
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage()
  }, [hasNextPage, isFetchingNextPage, fetchNextPage])
  const fieldError = (f: keyof ClassSettings) => (error?.field === f ? t(error.key) : undefined)
  const courseOptions = (courses.data?.pages.flatMap((p) => p.courses) ?? []).map((c) => ({ value: c.id, label: c.title }))
  const semesterOptions = (years.data ?? []).flatMap((y) => y.semesters.map((s) => ({ value: s.id, label: `${y.label} · ${s.label}` })))
  return (
    <>
      <Input
        testId={`${testId}-title`}
        label={t('class.field.title')}
        hint={t('class.field.titleHint')}
        required
        maxLength={200}
        value={value.title}
        error={fieldError('title')}
        onChange={(e) => onChange({ ...value, title: e.target.value })}
      />
      <Select
        testId={`${testId}-course`}
        label={t('class.field.course')}
        required
        placeholder={t('class.field.coursePick')}
        value={value.course_id}
        error={fieldError('course_id')}
        onChange={(e) => onChange({ ...value, course_id: e.target.value })}
        options={courseOptions}
      />
      <Select
        testId={`${testId}-semester`}
        label={t('class.field.semester')}
        hint={semesterOptions.length === 0 && years.isSuccess ? t('class.field.noSemester') : undefined}
        required
        placeholder={t('class.field.semesterPick')}
        value={value.semester_id}
        error={fieldError('semester_id')}
        onChange={(e) => onChange({ ...value, semester_id: e.target.value })}
        options={semesterOptions}
      />
    </>
  )
}

export function ClassesPage() {
  const { t } = useI18n()
  const { orgId } = listRoute.useParams()
  const classes = useInfiniteQuery(classesQuery)
  const courses = useInfiniteQuery(coursesQuery)
  const orgName = useQuery(myOrgsQuery).data?.find((o) => o.id === orgId)?.name
  const [creating, setCreating] = useState(false)
  const rows = classes.data?.pages.flatMap((p) => p.classes) ?? []
  // A class needs a course: until one exists, the page points to the courses.
  const noCourse = courses.isSuccess && courses.data.pages[0]?.courses.length === 0

  return (
    <ProfessorShell orgId={orgId} active="classes">
      <PageHeader
        testId="classes-header"
        title={t('workspace.classes.title')}
        description={orgName}
        actions={
          <Button testId="classes-new" disabled={noCourse} onClick={() => setCreating(true)}>
            <Icon testId="classes-new-icon" name="plus" className="size-4" />
            {t('class.new')}
          </Button>
        }
      />
      {classes.isPending ? (
        <SkeletonText testId="classes-loading" lines={4} />
      ) : classes.isError ? (
        <FormError testId="classes-error" message={t(errorMessageKey(classes.error))} />
      ) : (
        <Table<SchoolClass>
          testId="classes-table"
          caption={t('workspace.classes.title')}
          rows={rows}
          rowKey={(c) => c.id}
          empty={
            <EmptyState
              testId="classes-empty"
              icon="classes"
              title={t('workspace.classes.empty')}
              description={noCourse ? t('class.needCourse') : t('workspace.classes.emptyHint')}
              action={
                noCourse ? (
                  <Link data-testid="classes-to-courses" to="/workspace/$orgId/courses" params={{ orgId }} className={buttonClasses('secondary', 'sm')}>
                    {t('course.new')}
                  </Link>
                ) : undefined
              }
            />
          }
          columns={[
            {
              key: 'title',
              header: t('class.field.title'),
              cell: (c) => (
                <span data-testid={`classes-title-${c.id}`} className="inline-flex items-center gap-2">
                <MediaImage testId={`classes-logo-${c.id}`} url={c.media?.logo_url} queryKey={classesQuery.queryKey} lazy className="size-7" />
                <Link
                  data-testid={`classes-link-${c.id}`}
                  to="/workspace/$orgId/classes/$classId"
                  params={{ orgId, classId: c.id }}
                  className="font-medium text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                >
                  {c.title}
                </Link>
                {c.archived_at && (
                  <Badge testId={`classes-archived-${c.id}`}>{t('class.archived')}</Badge>
                )}
                </span>
              ),
            },
            { key: 'course', header: t('class.field.course'), cell: (c) => <span data-testid={`classes-course-${c.id}`}>{c.course_title}</span> },
            { key: 'semester', header: t('class.field.semester'), cell: (c) => <span data-testid={`classes-semester-${c.id}`}>{c.semester_label}</span> },
            {
              key: 'code',
              header: t('class.joinCode'),
              cell: (c) => (
                <code data-testid={`classes-code-${c.id}`} dir="ltr" className="font-mono text-sm tracking-widest">
                  {c.join_code}
                </code>
              ),
            },
          ]}
        />
      )}
      {classes.hasNextPage && (
        <div data-testid="classes-more" className="mt-4 flex justify-center">
          <Button testId="classes-load-more" variant="secondary" loading={classes.isFetchingNextPage} onClick={() => void classes.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
      <CreateClassModal orgId={orgId} open={creating} onClose={() => setCreating(false)} />
    </ProfessorShell>
  )
}

function CreateClassModal({ orgId, open, onClose }: { orgId: string; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const toast = useToast()
  const blank = (): ClassSettings => ({ title: '', course_id: '', semester_id: '', ...CLASS_DEFAULTS })
  const [draft, setDraft] = useState<ClassSettings>(blank)
  const create = useMutation({
    mutationFn: () => createClass(queryClient, draft),
    // Owner rule: after a create, the list without filters.
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('class.created') })
      close()
      void navigate({ to: '/workspace/$orgId', params: { orgId } })
    },
  })
  const err = classError(create.error)
  const hours = useHoursInputs(setDraft)

  function close() {
    setDraft(blank())
    hours.reset()
    create.reset()
    onClose()
  }

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (hours.submit(e.currentTarget) && !create.isPending) create.mutate()
  }

  return (
    <Modal
      testId="class-create"
      open={open}
      onClose={close}
      title={t('class.new')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="class-create-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="class-create-submit" type="submit" form="class-create-form" loading={create.isPending}>
            {t('common.create')}
          </Button>
        </>
      }
    >
      <form id="class-create-form" data-testid="class-create-form" onSubmit={submit} className="flex flex-col gap-4">
        <LinkFields testId="class-new" value={draft} onChange={setDraft} error={err} />
        <HoursFields testId="class-new" value={draft} hours={hours} serverError={err} />
        <p data-testid="class-create-hint" className="text-sm text-fg-muted">
          {t('class.createHint')}
        </p>
        {err && err.field === null && <FormError testId="class-create-error" message={t(err.key)} />}
      </form>
    </Modal>
  )
}

/** "S1 · 2026–2027": the semester and its year, as the header's pill draws them (the year's label alone when the semester's year is not known yet). */
function semesterPill(cls: SchoolClass, years: { label: string; semesters: { id: string }[] }[] | undefined): string {
  const year = years?.find((y) => y.semesters.some((s) => s.id === cls.semester_id))?.label
  return year ? `${cls.semester_label} · ${year.replace(/(\d{4})\s*-\s*(\d{4})/, '$1–$2')}` : cls.semester_label
}

/**
 * The tab counts as the artboard draws them (UX2-T02): the Discussion's unread
 * messages (accent pill), the students (a plain count), the copies to grade on
 * Devoirs (the alert pill). Nothing before the overview is read, nothing at 0,
 * and nothing if the read failed: the tabs work without their counts.
 */
function tabBadge(t: TranslateFn, count: (n: number) => string, id: ClassTab, counts: ClassOverviewCounts | undefined): TabItem['badge'] {
  if (!counts) return undefined
  if (id === 'discussion') return unreadBadge(t, counts.unread)
  if (id === 'students' && counts.students > 0) {
    return { text: count(counts.students), label: t('class.tabCount.students', { count: counts.students }), tone: 'muted' }
  }
  if (id === 'assignments' && counts.to_grade > 0) {
    return { text: count(counts.to_grade), label: t('class.tabCount.toGrade', { count: counts.to_grade }), tone: 'warning' }
  }
  return undefined
}

export function ClassPage() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId, classId } = detailRoute.useParams()
  const search = detailRoute.useSearch()
  const tab: ClassTab = search.tab ?? 'overview'
  // The bell's link to a report (M8-T04b): the Discussion tab's "Signalements", once per navigation (its history key).
  const navKey = useLocation({ select: (l) => l.state.__TSR_key ?? l.state.key ?? '' })
  const reportsLink = search.chat === 'reports' ? navKey : null
  const navigate = useNavigate()
  const router = useRouter()
  // The phone Discussion's place lives in the URL (UX3-T07): a step into the flow is a history entry, so back and reload work.
  const discussionNav: DiscussionNav = {
    chat: search.chat,
    thread: search.thread,
    report: search.report,
    preview: search.preview,
    go: (next: DiscussionPlace, how) =>
      void navigate({
        to: '/workspace/$orgId/classes/$classId',
        params: { orgId, classId },
        search: { tab: 'discussion', ...next },
        replace: how === 'replace',
        state: how === 'push' ? { chatFlow: true } : router.state.location.state.chatFlow ? { chatFlow: true } : {},
      }),
    back: (fallback) => {
      if (router.state.location.state.chatFlow) router.history.back()
      else void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'discussion', ...fallback }, replace: true })
    },
  }
  const cls = useQuery(classQuery(classId))
  const years = useQuery(orgYearsQuery)
  // The counts on the tabs, the student count and the room: one read (UX2-T01s), kept right by useRefreshOverviewOnChange.
  const overview = useQuery(overviewQuery(classId))
  useRefreshOverviewOnChange(classId)
  const counts = overview.data?.counts
  const readOnly = cls.data ? cls.data.archived_at !== null : false
  // On a phone the tab row gives way to the section nav and its sheet (UX2-T04).
  const phone = useIsPhone()
  const goTab = (id: string) =>
    void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: id === 'overview' ? undefined : (id as ClassTab) }, replace: true })
  const contentOf = (c: SchoolClass, id: ClassTab) =>
    id === 'overview' ? (
      <Fragment key={c.id}>
        <MediaImage testId="class-cover" url={c.media?.banner_url} queryKey={classQuery(c.id).queryKey} banner className="mb-4" />
        <ClassOverview cls={c} readOnly={readOnly} />
      </Fragment>
    ) : id === 'settings' ? (
      <SettingsTab key={c.id} cls={c} orgId={orgId} readOnly={readOnly || Boolean(overview.data?.read_only)} />
    ) : id === 'announcements' ? (
      <AnnouncementsTab key={c.id} classId={c.id} readOnly={c.archived_at !== null} />
    ) : id === 'discussion' ? (
      <DiscussionTab key={c.id} cls={c} reportsLink={reportsLink} nav={discussionNav} onExit={() => goTab('overview')} />
    ) : id === 'students' ? (
      <StudentsTab key={c.id} classId={c.id} />
    ) : id === 'attendance' ? (
      <AttendanceTab key={c.id} cls={c} />
    ) : id === 'materials' ? (
      <Suspense fallback={<SkeletonText testId="materials-chunk-loading" lines={4} />}>
        <MaterialsTab key={c.id} classId={c.id} readOnly={c.archived_at !== null} />
      </Suspense>
    ) : id === 'quizzes' ? (
      <QuizzesTab key={c.id} classId={c.id} readOnly={c.archived_at !== null} />
    ) : id === 'assignments' ? (
      <AssignmentsTab key={c.id} classId={c.id} readOnly={c.archived_at !== null} />
    ) : id === 'labs' ? (
      <LabsTab key={c.id} classId={c.id} readOnly={c.archived_at !== null} />
    ) : (
      <GradesTab key={c.id} classId={c.id} readOnly={c.archived_at !== null} />
    )
  return (
    <ProfessorShell orgId={orgId} active="classes">
      {cls.isPending ? (
        <>
          <BackLink testId="class-back" to="/workspace/$orgId" params={{ orgId }}>
            {t('workspace.classes.title')}
          </BackLink>
          <SkeletonText testId="class-loading" lines={4} />
        </>
      ) : cls.isError ? (
        <>
          <BackLink testId="class-back" to="/workspace/$orgId" params={{ orgId }}>
            {t('workspace.classes.title')}
          </BackLink>
          {isApiError(cls.error) && cls.error.status === 404 ? (
            <EmptyState testId="class-missing" icon="classes" title={t('class.missing')} />
          ) : (
            <FormError testId="class-error" message={t(errorMessageKey(cls.error))} />
          )}
        </>
      ) : (
        <>
          <PageHeader
            testId="class-header"
            breadcrumb={
              <Breadcrumb
                testId="class-crumbs"
                label={t('class.breadcrumb')}
                items={[
                  { id: 'classes', label: t('workspace.classes.title'), href: `/workspace/${encodeURIComponent(orgId)}` },
                  { id: 'class', label: cls.data.title },
                ]}
                onNavigate={() => void navigate({ to: '/workspace/$orgId', params: { orgId } })}
              />
            }
            title={cls.data.title}
            logo={<MediaImage testId="class-header-logo" url={cls.data.media?.logo_url} queryKey={classQuery(classId).queryKey} className="size-10" />}
            metaSize="md"
            titleSize="lg"
            align="end"
            meta={[
              <Badge key="semester" testId="class-header-semester" tone="accent" className="min-h-6.5 px-2.5 text-caption">
                {semesterPill(cls.data, years.data)}
              </Badge>,
              <span key="course" data-testid="class-header-course">
                {cls.data.course_title}
              </span>,
              counts && (
                <span key="students" data-testid="class-header-students" className="inline-flex items-center gap-1.5">
                  <Icon testId="class-header-students-icon" name="users" size={15} />
                  {t('class.studentsCount', { count: counts.students })}
                </span>
              ),
              overview.data?.room && (
                <span key="room" data-testid="class-header-room" className="inline-flex items-center gap-1.5">
                  <Icon testId="class-header-room-icon" name="mapPin" size={15} />
                  {overview.data.room}
                </span>
              ),
            ].filter(Boolean)}
            actions={
              // Owner rule: after a create, the list without filters: the Attendance tab's sessions.
              <div data-testid="class-header-start" className="w-full md:w-auto">
              <StartSessionButton
                className="w-full md:w-auto"
                cls={cls.data}
                readOnly={readOnly || Boolean(overview.data?.read_only)}
                onStarted={() => void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'attendance' }, replace: true })}
              />
              </div>
            }
          />
          {cls.data.archived_at && <ArchivedBanner cls={cls.data} />}
          {phone ? (
            <>
              <ClassSectionNav
                active={tab}
                counts={counts}
                hrefFor={(id) => `/workspace/${encodeURIComponent(orgId)}/classes/${encodeURIComponent(classId)}${id === 'overview' ? '' : `?tab=${id}`}`}
                onSelect={goTab}
              />
              <div key={tab} data-testid={`class-phone-panel-${tab}`} className="animate-step-in motion-reduce:animate-none">
                {contentOf(cls.data, tab)}
              </div>
            </>
          ) : (
          <Tabs
            testId="class-tabs"
            // Its change navigates: Enter or Space selects, the arrows only move the focus.
            activation="manual"
            label={t('class.tabs')}
            value={tab}
            onChange={goTab}
            tabs={CLASS_TABS.map((id) => ({
              id,
              label: t(`class.tab.${id}`),
              badge: tabBadge(t, (n) => fmt.number(n), id, counts),
              // The settings tab is pushed to the end of the row, with its icon (D8).
              ...(id === 'settings' ? { end: true, icon: 'settings' as const } : {}),
              content: contentOf(cls.data, id),
            }))}
          />
          )}
        </>
      )}
    </ProfessorShell>
  )
}

/** The class's configuration (UX2-T02, D8): the cards that sat on the Overview, moved as they were. */
function SettingsTab({ cls, orgId, readOnly }: { cls: SchoolClass; orgId: string; readOnly: boolean }) {
  return (
    <div data-testid="class-settings" className="grid items-start gap-6 xl:grid-cols-2">
      <SettingsForm cls={cls} />
      <ClassMedia cls={cls} orgId={orgId} readOnly={readOnly} />
      <ClassEmailSettings cls={cls} />
      <ClassAbsenceLimit cls={cls} />
      <ClassAiSettings cls={cls} />
      <ClassEngagement cls={cls} />
      <ClassRisk cls={cls} />
      {!cls.archived_at && <ArchiveCard cls={cls} />}
    </div>
  )
}

function SettingsForm({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const saved = settingsOf(cls)
  const [draft, setDraft] = useState(saved)
  const hours = useHoursInputs(setDraft)
  // Text that is not an allocation counts as a change, so that saving says why.
  const dirty = JSON.stringify(draft) !== JSON.stringify(saved) || hours.invalid
  // Owner rule: after an edit, the item's detail page (this one).
  const save = useMutation({
    mutationFn: () => updateClass(queryClient, cls.id, draft),
    onSuccess: (c) => {
      setDraft(settingsOf(c))
      setNumText({})
      hours.reset()
      toast.push({ kind: 'success', message: t('class.saved') })
    },
  })
  const err = classError(save.error)
  // The number fields as typed: an emptied field is an error, never a silent 0.
  const [numText, setNumText] = useState<Partial<Record<NumField, string>>>({})
  const [numError, setNumError] = useState<NumField | null>(null)
  const fieldError = (f: keyof ClassSettings) =>
    numError === f ? t(NUM_FIELDS[f as NumField].error) : err?.field === f ? t(err.key) : undefined
  const num = (f: NumField) => (
    <Input
      testId={`class-${f.replaceAll('_', '-')}`}
      label={t(`class.field.${f}`)}
      type="number"
      inputMode="numeric"
      min={NUM_FIELDS[f].min}
      max={NUM_FIELDS[f].max}
      required
      value={numText[f] ?? String(draft[f])}
      error={fieldError(f)}
      onChange={(e) => {
        const text = e.target.value
        setNumText({ ...numText, [f]: text })
        setNumError(null)
        if (/^\d+$/.test(text)) setDraft({ ...draft, [f]: Number(text) })
      }}
    />
  )

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const bad = (Object.keys(NUM_FIELDS) as NumField[]).find((f) => {
      const text = numText[f]
      return text !== undefined && (!/^\d+$/.test(text) || Number(text) < NUM_FIELDS[f].min || Number(text) > NUM_FIELDS[f].max)
    })
    if (bad) return setNumError(bad)
    if (!hours.submit(e.currentTarget)) return
    if (dirty && !save.isPending && cls.archived_at === null) save.mutate()
  }

  return (
    <form data-testid="class-form" onSubmit={submit} className="flex flex-col gap-5 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="class-form-title" className="text-base font-semibold">
        {t('class.settings')}
      </h2>
      <LinkFields testId="class" value={draft} onChange={setDraft} error={err} />
      <fieldset data-testid="class-join-settings" className="flex flex-col gap-3">
        <legend data-testid="class-join-settings-legend" className="mb-2 text-sm font-medium">
          {t('class.joinSettings')}
        </legend>
        <Checkbox testId="class-join-enabled" label={t('class.field.join_enabled')} checked={draft.join_enabled} onChange={(e) => setDraft({ ...draft, join_enabled: e.target.checked })} />
        <Checkbox
          testId="class-join-auto-approve"
          label={t('class.field.join_auto_approve')}
          hint={t('class.field.join_auto_approveHint')}
          checked={draft.join_auto_approve}
          onChange={(e) => setDraft({ ...draft, join_auto_approve: e.target.checked })}
        />
      </fieldset>
      <fieldset data-testid="class-attendance-settings" className="flex flex-col gap-3">
        <legend data-testid="class-attendance-settings-legend" className="mb-2 text-sm font-medium">
          {t('class.attendanceSettings')}
        </legend>
        <div data-testid="class-attendance-numbers" className="grid gap-4 sm:grid-cols-3">
          {num('default_session_minutes')}
          {num('default_late_after_minutes')}
          {num('qr_step_seconds')}
        </div>
        <Checkbox
          testId="class-projector-show-names"
          label={t('class.field.projector_show_names')}
          checked={draft.projector_show_names}
          onChange={(e) => setDraft({ ...draft, projector_show_names: e.target.checked })}
        />
      </fieldset>
      <HoursFields testId="class" value={draft} hours={hours} serverError={err} disabled={cls.archived_at !== null} />
      <Select
        testId="class-grade-release"
        label={t('class.field.grade_release')}
        value={draft.grade_release}
        onChange={(e) => setDraft({ ...draft, grade_release: e.target.value as ClassSettings['grade_release'] })}
        options={[
          { value: 'manual', label: t('class.gradeRelease.manual') },
          { value: 'auto', label: t('class.gradeRelease.auto') },
        ]}
      />
      {err && err.field === null && <FormError testId="class-save-error" message={t(err.key)} />}
      <div data-testid="class-actions" className="flex justify-end gap-2">
        <Button
          testId="class-reset"
          variant="ghost"
          disabled={!dirty || save.isPending}
          onClick={() => {
            setDraft(saved)
            setNumText({})
            setNumError(null)
            hours.reset()
          }}
        >
          {t('common.cancel')}
        </Button>
        <Button testId="class-save" type="submit" disabled={!dirty || cls.archived_at !== null} loading={save.isPending}>
          {t('common.save')}
        </Button>
      </div>
    </form>
  )
}

/** An archived class: read-only, with its purge date and "Désarchiver" (M1-T22). */
function ArchivedBanner({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const toast = useToast()
  const restore = useMutation({
    mutationFn: () => setClassArchived(queryClient, cls.id, false),
    onSuccess: () => toast.push({ kind: 'success', message: t('class.unarchived') }),
  })
  const err = classError(restore.error)
  return (
    <div
      data-testid="class-archived"
      role="status"
      className="mb-6 flex flex-wrap items-center gap-3 rounded-2xl border border-warning/40 bg-warning-subtle p-4 text-sm text-warning-fg animate-fade-in motion-reduce:animate-none"
    >
      <Icon testId="class-archived-icon" name="archive" className="size-5 shrink-0" />
      <p data-testid="class-archived-message" className="min-w-0 flex-1">
        {t('class.archivedBody', { date: fmt.date(cls.purge_at ?? cls.archived_at ?? '', 'long') })}
      </p>
      {err && <FormError testId="class-unarchive-error" message={t(err.key)} />}
      <Button testId="class-unarchive" variant="secondary" size="sm" loading={restore.isPending} onClick={() => restore.mutate()}>
        {t('class.unarchive')}
      </Button>
    </div>
  )
}

/** Archive the class, after a confirmation (M1-T22). */
function ArchiveCard({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [confirming, setConfirming] = useState(false)
  const archive = useMutation({
    mutationFn: () => setClassArchived(queryClient, cls.id, true),
    onSuccess: () => {
      setConfirming(false)
      toast.push({ kind: 'success', message: t('class.archivedToast') })
    },
  })
  const err = classError(archive.error)
  return (
    <section data-testid="class-archive-card" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="class-archive-title" className="text-base font-semibold">
        {t('class.archive')}
      </h2>
      <p data-testid="class-archive-hint" className="text-sm text-fg-muted">
        {t('class.archiveHint')}
      </p>
      <div data-testid="class-archive-actions" className="flex justify-end">
        <Button testId="class-archive" variant="secondary" size="sm" onClick={() => setConfirming(true)}>
          {t('class.archive')}
        </Button>
      </div>
      <ConfirmModal
        testId="class-archive-confirm"
        open={confirming}
        title={t('class.archive')}
        body={t('class.archiveBody')}
        confirmLabel={t('class.archive')}
        pending={archive.isPending}
        onConfirm={() => archive.mutate()}
        onClose={() => {
          setConfirming(false)
          archive.reset()
        }}
      />
      {err && <FormError testId="class-archive-error" message={t(err.key)} />}
    </section>
  )
}
