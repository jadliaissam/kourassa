// Professor projects & internships screens (M12-T01b):
// - /workspace/$orgId/projects: list with state/kind filters, cursor pagination, create modal.
// - /workspace/$orgId/projects/$projectId: overview/edit, state transitions, delete, student links.
// Spec: docs/specs/projects.md.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { meQuery } from '../auth/session'
import { formatBytes } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge, StatusPill, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { Menu, MenuItem } from '../ui/Menu'
import { Modal } from '../ui/Modal'
import { SearchField } from '../ui/SearchField'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { wallClock } from '../workspace/attendance-api'
import { orgYearsQuery } from '../workspace/classes-api'
import { MeetingSections } from '../workspace/MeetingSections'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { ProjectChatCard } from '../workspace/ProjectChatCard'
import {
  createProject,
  createProjectMeeting,
  createProjectMilestone,
  deleteProject,
  deleteProjectMeeting,
  deleteProjectMilestone,
  FEEDBACK_STATUSES,
  linkProjectStudent,
  MAX_PROJECT_MEETINGS,
  MAX_PROJECT_MILESTONES,
  MAX_PROJECT_REPORTS,
  MAX_PROJECT_STUDENTS,
  MAX_REPORT_FEEDBACK,
  MAX_REPORT_FEEDBACK_COMMENT,
  MEETING_STATES,
  meetingError,
  MILESTONE_STATUSES,
  milestoneError,
  postProjectReportFeedback,
  PROJECT_KINDS,
  PROJECT_STATES,
  PROJECT_STUDENT_QUERY_MIN,
  projectError,
  projectMeetingsQuery,
  projectMilestonesQuery,
  projectQuery,
  projectReportFileUrl,
  projectReportsQuery,
  projectsQuery,
  reorderProjectMilestones,
  REPORT_FEEDBACK_TONES,
  reportError,
  reportFeedbackError,
  searchProjectStudentsQuery,
  unlinkProjectStudent,
  updateProject,
  updateProjectMeeting,
  updateProjectMilestone,
  type MeetingField,
  type MeetingState,
  type MilestoneField,
  type MilestoneStatus,
  type Project,
  type ProjectField,
  type ProjectKind,
  type ProjectMeeting,
  type ProjectMilestone,
  type ProjectReport,
  type ProjectState,
  type LinkedStudent,
  type ReportFeedbackStatus,
  type StudentOption,
} from '../workspace/projects-api'

const listRoute = getRouteApi('/workspace/$orgId/projects/')
const detailRoute = getRouteApi('/workspace/$orgId/projects/$projectId')

const KIND_TONE: Record<ProjectKind, BadgeTone> = {
  pfe: 'accent',
  internship: 'cyan',
  project: 'blue',
}

const STATE_TONE: Record<ProjectState, BadgeTone> = {
  active: 'success',
  completed: 'neutral',
  archived: 'warning',
}

interface ProjectFormValues {
  title: string
  kind: ProjectKind
  description_md: string
  company_name: string
  external_supervisor: string
  semester_id: string
  starts_on: string
  ends_on: string
}

function emptyForm(): ProjectFormValues {
  return {
    title: '',
    kind: 'pfe',
    description_md: '',
    company_name: '',
    external_supervisor: '',
    semester_id: '',
    starts_on: '',
    ends_on: '',
  }
}

function formFromProject(p: Project): ProjectFormValues {
  return {
    title: p.title,
    kind: p.kind,
    description_md: p.description_md,
    company_name: p.company_name,
    external_supervisor: p.external_supervisor,
    semester_id: p.semester_id ?? '',
    starts_on: p.starts_on ?? '',
    ends_on: p.ends_on ?? '',
  }
}

function ProjectFields({
  testId,
  value,
  onChange,
  disabled,
  errorField,
  errorText,
  showSemesters,
}: {
  testId: string
  value: ProjectFormValues
  onChange: (next: ProjectFormValues) => void
  disabled?: boolean
  errorField: ProjectField | null
  errorText?: string
  showSemesters: boolean
}) {
  const { t } = useI18n()
  const years = useQuery({ ...orgYearsQuery, enabled: showSemesters })
  const semesterOptions = (years.data ?? []).flatMap((y) =>
    y.semesters.map((s) => ({ value: s.id, label: `${y.label} · ${s.label}` })),
  )
  const kindOptions = PROJECT_KINDS.map((k) => ({ value: k, label: t(`projects.kind.${k}`) }))
  const errFor = (f: ProjectField) => (errorField === f ? errorText : undefined)

  return (
    <div data-testid={`${testId}-fields`} className="grid gap-4 sm:grid-cols-2">
      <div data-testid={`${testId}-title-wrap`} className="sm:col-span-2">
        <Input
          testId={`${testId}-title`}
          label={t('projects.field.title')}
          required
          maxLength={200}
          disabled={disabled}
          value={value.title}
          error={errFor('title')}
          onChange={(e) => onChange({ ...value, title: e.target.value })}
        />
      </div>
      <Select
        testId={`${testId}-kind`}
        label={t('projects.field.kind')}
        required
        disabled={disabled}
        value={value.kind}
        options={kindOptions}
        error={errFor('kind')}
        onChange={(e) => onChange({ ...value, kind: e.target.value as ProjectKind })}
      />
      <Select
        testId={`${testId}-semester`}
        label={t('projects.field.semester')}
        placeholder={t('projects.field.semesterNone')}
        disabled={disabled}
        value={value.semester_id}
        options={semesterOptions}
        error={errFor('semester_id')}
        onChange={(e) => onChange({ ...value, semester_id: e.target.value })}
      />
      <Input
        testId={`${testId}-company`}
        label={t('projects.field.company')}
        maxLength={200}
        disabled={disabled}
        value={value.company_name}
        error={errFor('company_name')}
        onChange={(e) => onChange({ ...value, company_name: e.target.value })}
      />
      <Input
        testId={`${testId}-external-supervisor`}
        label={t('projects.field.externalSupervisor')}
        maxLength={200}
        disabled={disabled}
        value={value.external_supervisor}
        error={errFor('external_supervisor')}
        onChange={(e) => onChange({ ...value, external_supervisor: e.target.value })}
      />
      <Input
        testId={`${testId}-starts`}
        label={t('projects.field.startsOn')}
        type="date"
        dir="ltr"
        disabled={disabled}
        value={value.starts_on}
        max={value.ends_on || undefined}
        onChange={(e) => onChange({ ...value, starts_on: e.target.value })}
      />
      <Input
        testId={`${testId}-ends`}
        label={t('projects.field.endsOn')}
        type="date"
        dir="ltr"
        disabled={disabled}
        value={value.ends_on}
        min={value.starts_on || undefined}
        error={errFor('dates')}
        onChange={(e) => onChange({ ...value, ends_on: e.target.value })}
      />
      <div data-testid={`${testId}-description-wrap`} className="sm:col-span-2">
        <Textarea
          testId={`${testId}-description`}
          label={t('projects.field.description')}
          rows={4}
          maxLength={50000}
          disabled={disabled}
          value={value.description_md}
          error={errFor('description_md')}
          onChange={(e) => onChange({ ...value, description_md: e.target.value })}
        />
      </div>
    </div>
  )
}

function ProjectDates({ testId, startsOn, endsOn }: { testId: string; startsOn: string | null; endsOn: string | null }) {
  const fmt = useFormat()
  if (!startsOn && !endsOn) return null
  const text =
    startsOn && endsOn
      ? `${fmt.date(startsOn, 'medium')} – ${fmt.date(endsOn, 'medium')}`
      : startsOn
        ? fmt.date(startsOn, 'medium')
        : fmt.date(endsOn!, 'medium')
  return (
    <span data-testid={testId} className="whitespace-nowrap tabular-nums">
      {text}
    </span>
  )
}

/** The student search with one action per result. */
function StudentPicker({
  testId,
  excludeIds,
  actionLabel,
  pending,
  onPick,
}: {
  /** Prefix: parts are `${testId}-student-search`, `-student-option-{id}`, `-student-link-{id}`… */
  testId: string
  excludeIds: ReadonlySet<string>
  actionLabel: string
  pending?: boolean
  onPick: (student: StudentOption) => void
}) {
  const { t } = useI18n()
  const [query, setQuery] = useState('')
  const trimmed = query.trim()
  const tooShort = trimmed.length > 0 && trimmed.length < PROJECT_STUDENT_QUERY_MIN
  const options = useQuery({ ...searchProjectStudentsQuery(query), enabled: !tooShort })
  const available = (options.data ?? []).filter((o) => !excludeIds.has(o.id))

  return (
    <div data-testid={`${testId}-student-search-wrap`} className="flex flex-col gap-3">
      <SearchField
        testId={`${testId}-student-search`}
        label={t('projects.students.search')}
        placeholder={t('projects.students.search')}
        variant="bordered"
        value={query}
        onChange={setQuery}
        // Enter in the search must not submit a surrounding form.
        onKeyDown={(e) => {
          if (e.key === 'Enter') e.preventDefault()
        }}
      />
      {tooShort ? (
        <p data-testid={`${testId}-student-search-hint`} className="text-caption text-fg-muted">
          {t('projects.students.searchHint')}
        </p>
      ) : options.isPending ? (
        <SkeletonText testId={`${testId}-student-search-loading`} lines={2} />
      ) : options.isError ? (
        <FormError testId={`${testId}-student-search-error`} message={t(projectError(options.error).key)} />
      ) : available.length === 0 ? (
        <p data-testid={`${testId}-student-search-empty`} className="text-caption text-fg-muted">
          {t('projects.students.searchEmpty')}
        </p>
      ) : (
        <ul data-testid={`${testId}-student-options`} className="divide-y divide-divider rounded-lg border border-border">
          {available.map((o) => (
            <li
              key={o.id}
              data-testid={`${testId}-student-option-${o.id}`}
              className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
            >
              <div data-testid={`${testId}-student-option-info-${o.id}`} className="min-w-0">
                <p data-testid={`${testId}-student-option-name-${o.id}`} dir="auto" className="text-body-sm font-medium text-fg">
                  {o.display_name}
                </p>
                <p data-testid={`${testId}-student-option-meta-${o.id}`} className="text-caption text-fg-muted">
                  {[o.email, o.institutional_id].filter(Boolean).join(' · ')}
                </p>
              </div>
              <Button
                testId={`${testId}-student-link-${o.id}`}
                variant="secondary"
                size="sm"
                loading={pending}
                onClick={() => onPick(o)}
              >
                {actionLabel}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export function ProjectsPage() {
  const { t } = useI18n()
  const { orgId } = listRoute.useParams()
  const { state, kind } = listRoute.useSearch()
  const navigate = useNavigate()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const list = useInfiniteQuery(projectsQuery({ state, kind }))
  const [createOpen, setCreateOpen] = useState(false)

  const items = list.data?.pages.flatMap((p) => p.projects) ?? []
  const setSearch = (next: { state?: ProjectState; kind?: ProjectKind }) =>
    void navigate({ to: '/workspace/$orgId/projects', params: { orgId }, search: next })

  return (
    <ProfessorShell orgId={orgId} active="projects">
      <PageHeader
        testId="projects-header"
        title={t('projects.title')}
        description={t('projects.description')}
        actions={
          <Button
            testId="projects-new"
            variant="primary"
            disabled={impersonating}
            onClick={() => setCreateOpen(true)}
          >
            <Icon testId="projects-new-icon" name="plus" size={16} />
            {t('projects.new')}
          </Button>
        }
      />

      <div data-testid="projects-filters" className="mb-4 flex flex-col gap-2">
        <ChipRow testId="projects-state-filter" label={t('projects.filter.state')}>
          <FilterChip
            testId="projects-state-all"
            pressed={!state}
            onClick={() => setSearch({ kind })}
          >
            {t('projects.filter.allStates')}
          </FilterChip>
          {PROJECT_STATES.map((s) => (
            <FilterChip
              key={s}
              testId={`projects-state-${s}`}
              pressed={state === s}
              onClick={() => setSearch({ state: state === s ? undefined : s, kind })}
            >
              {t(`projects.state.${s}`)}
            </FilterChip>
          ))}
        </ChipRow>

        <ChipRow testId="projects-kind-filter" label={t('projects.filter.kind')}>
          <FilterChip
            testId="projects-kind-all"
            pressed={!kind}
            onClick={() => setSearch({ state })}
          >
            {t('projects.filter.allKinds')}
          </FilterChip>
          {PROJECT_KINDS.map((k) => (
            <FilterChip
              key={k}
              testId={`projects-kind-${k}`}
              pressed={kind === k}
              onClick={() => setSearch({ state, kind: kind === k ? undefined : k })}
            >
              {t(`projects.kind.${k}`)}
            </FilterChip>
          ))}
        </ChipRow>
      </div>

      {list.isPending ? (
        <SkeletonText testId="projects-loading" lines={4} />
      ) : list.isError ? (
        <FormError testId="projects-error" message={t(projectError(list.error).key)} />
      ) : items.length === 0 ? (
        <Card testId="projects-empty-card">
          <EmptyState
            testId="projects-empty"
            icon="folder"
            title={t('projects.empty')}
            description={t('projects.emptyHint')}
          />
        </Card>
      ) : (
        <div data-testid="projects-list-wrap" className="flex flex-col gap-3">
          <ul data-testid="projects-list" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {items.map((p) => (
              <li key={p.id} data-testid={`projects-item-${p.id}`}>
                <Card testId={`projects-card-${p.id}`} className="flex h-full flex-col gap-2">
                  <div data-testid={`projects-card-head-${p.id}`} className="flex items-start justify-between gap-2">
                    <Link
                      data-testid={`projects-link-${p.id}`}
                      to="/workspace/$orgId/projects/$projectId"
                      params={{ orgId, projectId: p.id }}
                      dir="auto"
                      className="font-semibold text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                    >
                      {p.title}
                    </Link>
                    <StatusPill testId={`projects-item-state-${p.id}`} tone={STATE_TONE[p.state]}>
                      {t(`projects.state.${p.state}`)}
                    </StatusPill>
                  </div>
                  <div data-testid={`projects-card-badges-${p.id}`} className="flex flex-wrap items-center gap-1.5">
                    <Badge testId={`projects-item-kind-${p.id}`} tone={KIND_TONE[p.kind]} shape="tag">
                      {t(`projects.kind.${p.kind}`)}
                    </Badge>
                    {p.semester_label && (
                      <Badge testId={`projects-item-semester-${p.id}`} tone="neutral" shape="tag">
                        {p.semester_label}
                      </Badge>
                    )}
                  </div>
                  {(p.company_name || p.starts_on || p.ends_on) && (
                    <div data-testid={`projects-card-meta-${p.id}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 text-caption text-fg-muted">
                      {p.company_name && (
                        <span data-testid={`projects-item-company-${p.id}`} dir="auto">
                          {p.company_name}
                        </span>
                      )}
                      <ProjectDates testId={`projects-item-dates-${p.id}`} startsOn={p.starts_on} endsOn={p.ends_on} />
                    </div>
                  )}
                  <div data-testid={`projects-item-students-${p.id}`} className="mt-auto pt-1 text-caption text-fg-muted">
                    {p.students.length === 0
                      ? t('projects.students.empty')
                      : p.students.map((s) => s.display_name).join(' · ')}
                  </div>
                </Card>
              </li>
            ))}
          </ul>
          {list.hasNextPage && (
            <Button
              testId="projects-load-more"
              variant="secondary"
              size="sm"
              className="self-start"
              loading={list.isFetchingNextPage}
              onClick={() => void list.fetchNextPage()}
            >
              {t('pagination.showMore')}
            </Button>
          )}
        </div>
      )}

      <CreateProjectModal
        open={createOpen}
        orgId={orgId}
        onClose={() => setCreateOpen(false)}
      />
    </ProfessorShell>
  )
}

function CreateProjectModal({ open, orgId, onClose }: { open: boolean; orgId: string; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const navigate = useNavigate()
  const [form, setForm] = useState<ProjectFormValues>(emptyForm)
  const [students, setStudents] = useState<StudentOption[]>([])

  const create = useMutation({
    mutationFn: (v: ProjectFormValues) =>
      createProject(qc, {
        org_id: orgId,
        title: v.title,
        kind: v.kind,
        description_md: v.description_md,
        company_name: v.company_name,
        external_supervisor: v.external_supervisor,
        semester_id: v.semester_id || null,
        starts_on: v.starts_on || null,
        ends_on: v.ends_on || null,
        student_ids: students.length > 0 ? students.map((s) => s.id) : undefined,
      }),
    onSuccess: (project) => {
      toast.push({ kind: 'success', message: t('projects.created') })
      setForm(emptyForm())
      setStudents([])
      onClose()
      void navigate({ to: '/workspace/$orgId/projects/$projectId', params: { orgId, projectId: project.id } })
    },
  })

  const err = create.isError ? projectError(create.error) : null
  const errText = err ? t(err.key) : undefined

  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate(form)
  }

  return (
    <Modal
      testId="project-create-modal"
      open={open}
      title={t('projects.createTitle')}
      closeLabel={t('common.close')}
      size="lg"
      onClose={() => {
        create.reset()
        onClose()
      }}
    >
      <form data-testid="project-create-form" onSubmit={submit} className="flex flex-col gap-4">
        <ProjectFields
          testId="project-create"
          value={form}
          onChange={setForm}
          errorField={err?.field ?? null}
          errorText={errText}
          showSemesters={open}
        />
        <div data-testid="project-create-students" className="flex flex-col gap-2">
          <p data-testid="project-create-students-label" className="text-body-sm font-medium text-fg">
            {t('projects.students.optional', { max: MAX_PROJECT_STUDENTS })}
          </p>
          {students.length > 0 && (
            <ul data-testid="project-create-students-list" className="flex flex-col gap-1.5">
              {students.map((s) => (
                <li
                  key={s.id}
                  data-testid={`project-create-student-${s.id}`}
                  className="flex items-center justify-between gap-2 rounded-lg border border-border bg-surface-muted px-3 py-1.5"
                >
                  <span data-testid={`project-create-student-name-${s.id}`} dir="auto" className="min-w-0 truncate text-body-sm text-fg">
                    {s.display_name}
                  </span>
                  <Button
                    testId={`project-create-student-remove-${s.id}`}
                    variant="ghost"
                    size="sm"
                    aria-label={t('projects.students.removeNamed', { name: s.display_name })}
                    onClick={() => setStudents((prev) => prev.filter((x) => x.id !== s.id))}
                  >
                    {t('projects.students.unlink')}
                  </Button>
                </li>
              ))}
            </ul>
          )}
          {students.length >= MAX_PROJECT_STUDENTS ? (
            <p data-testid="project-create-students-limit" className="text-body-sm text-fg-muted">
              {t('projects.students.limitReached')}
            </p>
          ) : (
            <StudentPicker
              testId="project-create"
              excludeIds={new Set(students.map((s) => s.id))}
              actionLabel={t('projects.students.add')}
              onPick={(s) =>
                setStudents((prev) =>
                  prev.length >= MAX_PROJECT_STUDENTS || prev.some((x) => x.id === s.id) ? prev : [...prev, s],
                )
              }
            />
          )}
        </div>
        {err && err.field === null && <FormError testId="project-create-error" message={errText!} />}
        <div data-testid="project-create-actions" className="flex justify-end gap-2">
          <Button
            testId="project-create-cancel"
            variant="secondary"
            onClick={() => {
              create.reset()
              onClose()
            }}
          >
            {t('projects.cancel')}
          </Button>
          <Button testId="project-create-submit" type="submit" variant="primary" loading={create.isPending}>
            {t('projects.createSubmit')}
          </Button>
        </div>
      </form>
    </Modal>
  )
}

const MILESTONE_TONE: Record<MilestoneStatus, BadgeTone> = {
  todo: 'neutral',
  in_progress: 'accent',
  done: 'success',
}

function isMilestoneOverdue(m: ProjectMilestone): boolean {
  return m.status !== 'done' && m.due_at !== null && new Date(m.due_at).getTime() < Date.now()
}

interface MilestoneFormValues {
  title: string
  description_md: string
  due_at: string
  status: MilestoneStatus
}

function emptyMilestoneForm(): MilestoneFormValues {
  return { title: '', description_md: '', due_at: '', status: 'todo' }
}

function milestoneFormFromItem(m: ProjectMilestone, tz: string | null): MilestoneFormValues {
  return {
    title: m.title,
    description_md: m.description_md,
    due_at: m.due_at && tz ? wallClock(m.due_at, tz) : '',
    status: m.status,
  }
}

function ProjectMilestonesCard({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const tz = useTimeZone()
  const qc = useQueryClient()
  const toast = useToast()

  const list = useQuery(projectMilestonesQuery(projectId))
  const [createOpen, setCreateOpen] = useState(false)
  const [createForm, setCreateForm] = useState<MilestoneFormValues>(emptyMilestoneForm)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editForm, setEditForm] = useState<MilestoneFormValues>(emptyMilestoneForm)
  const [deleting, setDeleting] = useState<ProjectMilestone | null>(null)

  const create = useMutation({
    mutationFn: (v: MilestoneFormValues) =>
      createProjectMilestone(qc, projectId, {
        title: v.title,
        description_md: v.description_md,
        due_at: v.due_at ? v.due_at : null,
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.milestones.created') })
      setCreateForm(emptyMilestoneForm())
      setCreateOpen(false)
    },
  })

  const saveEdit = useMutation({
    mutationFn: ({ id, v }: { id: string; v: MilestoneFormValues }) =>
      updateProjectMilestone(qc, projectId, id, {
        title: v.title,
        description_md: v.description_md,
        due_at: v.due_at ? v.due_at : null,
        status: v.status,
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.milestones.saved') })
      setEditingId(null)
    },
  })

  const reorder = useMutation({
    mutationFn: (ids: string[]) => reorderProjectMilestones(qc, projectId, ids),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.milestones.reordered') })
    },
  })

  const remove = useMutation({
    mutationFn: (id: string) => deleteProjectMilestone(qc, projectId, id),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.milestones.deleted') })
      setDeleting(null)
    },
  })

  const milestones = list.data ?? []
  const atLimit = milestones.length >= MAX_PROJECT_MILESTONES
  const statusOptions = MILESTONE_STATUSES.map((s) => ({ value: s, label: t(`projects.milestones.status.${s}`) }))
  const createErr = create.isError ? milestoneError(create.error) : null
  const editErr = saveEdit.isError ? milestoneError(saveEdit.error) : null
  const zoneLabel = tz ?? 'UTC'

  const move = (index: number, delta: -1 | 1) => {
    const next = [...milestones]
    const target = index + delta
    if (target < 0 || target >= next.length) return
    const item = next[index]!
    next[index] = next[target]!
    next[target] = item
    reorder.mutate(next.map((m) => m.id))
  }

  const errFor = (err: { field: MilestoneField | null; key: Parameters<typeof t>[0] } | null, field: MilestoneField) =>
    err?.field === field ? t(err.key) : undefined

  return (
    <Card testId="project-milestones-card" as="section">
      <CardHeader
        testId="project-milestones-header"
        title={t('projects.milestones.title')}
        action={
          <div data-testid="project-milestones-header-actions" className="flex items-center gap-2">
            <Badge testId="project-milestones-count" tone="neutral">
              {t('projects.milestones.count', { count: milestones.length, max: MAX_PROJECT_MILESTONES })}
            </Badge>
            {!readOnly && !atLimit && (
              <Button
                testId="project-milestone-add-toggle"
                variant="secondary"
                size="sm"
                icon="plus"
                onClick={() => {
                  create.reset()
                  setCreateOpen((o) => !o)
                }}
              >
                {t('projects.milestones.add')}
              </Button>
            )}
          </div>
        }
        className="mb-4"
      />

      {!readOnly && atLimit && (
        <p data-testid="project-milestones-limit" className="mb-3 text-body-sm text-fg-muted">
          {t('projects.milestones.limitReached')}
        </p>
      )}

      {createOpen && !readOnly && (
        <form
          data-testid="project-milestone-create-form"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate(createForm)
          }}
          className="mb-4 flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4"
        >
          <div data-testid="project-milestone-create-fields" className="grid gap-3 sm:grid-cols-2">
            <Input
              testId="project-milestone-create-title"
              label={t('projects.milestones.field.title')}
              required
              maxLength={200}
              value={createForm.title}
              error={errFor(createErr, 'title')}
              onChange={(e) => setCreateForm({ ...createForm, title: e.target.value })}
            />
            <Input
              testId="project-milestone-create-due"
              type="datetime-local"
              dir="ltr"
              label={t('projects.milestones.field.dueAt', { zone: zoneLabel })}
              hint={t('projects.milestones.field.dueAtHint')}
              value={createForm.due_at}
              disabled={tz === null}
              error={errFor(createErr, 'due_at')}
              onChange={(e) => setCreateForm({ ...createForm, due_at: e.target.value })}
            />
            <div data-testid="project-milestone-create-description-wrap" className="sm:col-span-2">
              <Textarea
                testId="project-milestone-create-description"
                label={t('projects.milestones.field.description')}
                rows={3}
                maxLength={10000}
                value={createForm.description_md}
                error={errFor(createErr, 'description_md')}
                onChange={(e) => setCreateForm({ ...createForm, description_md: e.target.value })}
              />
            </div>
          </div>
          {createErr && createErr.field === null && (
            <FormError testId="project-milestone-create-error" message={t(createErr.key)} />
          )}
          <div data-testid="project-milestone-create-actions" className="flex justify-end gap-2">
            <Button
              testId="project-milestone-create-cancel"
              variant="secondary"
              size="sm"
              onClick={() => {
                create.reset()
                setCreateOpen(false)
              }}
            >
              {t('projects.milestones.cancel')}
            </Button>
            <Button testId="project-milestone-create-submit" type="submit" variant="primary" size="sm" loading={create.isPending}>
              {t('projects.milestones.create')}
            </Button>
          </div>
        </form>
      )}

      {reorder.isError && (
        <div data-testid="project-milestones-reorder-error-wrap" className="mb-3">
          <FormError testId="project-milestones-reorder-error" message={t(milestoneError(reorder.error).key)} />
        </div>
      )}

      {list.isPending ? (
        <SkeletonText testId="project-milestones-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="project-milestones-error" message={t(milestoneError(list.error).key)} />
      ) : milestones.length === 0 ? (
        <div data-testid="project-milestones-empty" className="text-body-sm text-fg-muted">
          <p data-testid="project-milestones-empty-title">{t('projects.milestones.empty')}</p>
          <p data-testid="project-milestones-empty-hint" className="mt-1 text-caption">
            {t('projects.milestones.emptyHint')}
          </p>
        </div>
      ) : (
        <ul data-testid="project-milestones-list" className="divide-y divide-divider">
          {milestones.map((m, idx) => {
            const isEditing = editingId === m.id && !readOnly
            const overdue = isMilestoneOverdue(m)
            return (
              <li key={m.id} data-testid={`project-milestone-${m.id}`} className="py-3 first:pt-0 last:pb-0">
                {isEditing ? (
                  <form
                    data-testid={`project-milestone-edit-form-${m.id}`}
                    onSubmit={(e) => {
                      e.preventDefault()
                      saveEdit.mutate({ id: m.id, v: editForm })
                    }}
                    className="flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4"
                  >
                    <div data-testid={`project-milestone-edit-fields-${m.id}`} className="grid gap-3 sm:grid-cols-2">
                      <Input
                        testId={`project-milestone-edit-title-${m.id}`}
                        label={t('projects.milestones.field.title')}
                        required
                        maxLength={200}
                        value={editForm.title}
                        error={errFor(editErr, 'title')}
                        onChange={(e) => setEditForm({ ...editForm, title: e.target.value })}
                      />
                      <Select
                        testId={`project-milestone-edit-status-${m.id}`}
                        label={t('projects.milestones.field.status')}
                        value={editForm.status}
                        options={statusOptions}
                        error={errFor(editErr, 'status')}
                        onChange={(e) => setEditForm({ ...editForm, status: e.target.value as MilestoneStatus })}
                      />
                      <div data-testid={`project-milestone-edit-due-wrap-${m.id}`} className="sm:col-span-2">
                        <Input
                          testId={`project-milestone-edit-due-${m.id}`}
                          type="datetime-local"
                          dir="ltr"
                          label={t('projects.milestones.field.dueAt', { zone: zoneLabel })}
                          hint={t('projects.milestones.field.dueAtHint')}
                          value={editForm.due_at}
                          disabled={tz === null}
                          error={errFor(editErr, 'due_at')}
                          onChange={(e) => setEditForm({ ...editForm, due_at: e.target.value })}
                        />
                      </div>
                      <div data-testid={`project-milestone-edit-description-wrap-${m.id}`} className="sm:col-span-2">
                        <Textarea
                          testId={`project-milestone-edit-description-${m.id}`}
                          label={t('projects.milestones.field.description')}
                          rows={3}
                          maxLength={10000}
                          value={editForm.description_md}
                          error={errFor(editErr, 'description_md')}
                          onChange={(e) => setEditForm({ ...editForm, description_md: e.target.value })}
                        />
                      </div>
                    </div>
                    {editErr && editErr.field === null && (
                      <FormError testId={`project-milestone-edit-error-${m.id}`} message={t(editErr.key)} />
                    )}
                    <div data-testid={`project-milestone-edit-actions-${m.id}`} className="flex justify-end gap-2">
                      <Button
                        testId={`project-milestone-edit-cancel-${m.id}`}
                        variant="secondary"
                        size="sm"
                        onClick={() => {
                          saveEdit.reset()
                          setEditingId(null)
                        }}
                      >
                        {t('projects.milestones.cancel')}
                      </Button>
                      <Button
                        testId={`project-milestone-edit-save-${m.id}`}
                        type="submit"
                        variant="primary"
                        size="sm"
                        loading={saveEdit.isPending}
                      >
                        {t('projects.milestones.save')}
                      </Button>
                    </div>
                  </form>
                ) : (
                  <div data-testid={`project-milestone-row-${m.id}`} className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
                    <div data-testid={`project-milestone-info-${m.id}`} className="min-w-0 flex-1 space-y-1">
                      <div data-testid={`project-milestone-head-${m.id}`} className="flex flex-wrap items-center gap-2">
                        <span data-testid={`project-milestone-title-${m.id}`} dir="auto" className="font-medium text-fg">
                          {m.title}
                        </span>
                        <StatusPill testId={`project-milestone-status-${m.id}`} tone={MILESTONE_TONE[m.status]}>
                          {t(`projects.milestones.status.${m.status}`)}
                        </StatusPill>
                        {overdue && (
                          <Badge testId={`project-milestone-overdue-${m.id}`} tone="danger" shape="tag">
                            {t('projects.milestones.overdue')}
                          </Badge>
                        )}
                      </div>
                      {m.due_at && (
                        <p data-testid={`project-milestone-due-${m.id}`} className="text-caption tabular-nums text-fg-muted">
                          {t('projects.milestones.dueAt', { date: fmt.dateTime(m.due_at) })}
                        </p>
                      )}
                      {m.description_md && (
                        <p data-testid={`project-milestone-description-${m.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                          {m.description_md}
                        </p>
                      )}
                    </div>
                    {!readOnly && (
                      <div data-testid={`project-milestone-actions-${m.id}`} className="flex shrink-0 flex-wrap items-center gap-1.5">
                        <Button
                          testId={`project-milestone-up-${m.id}`}
                          variant="secondary"
                          size="sm"
                          disabled={idx === 0 || reorder.isPending}
                          aria-label={t('projects.milestones.moveUp')}
                          onClick={() => move(idx, -1)}
                        >
                          {t('projects.milestones.moveUp')}
                        </Button>
                        <Button
                          testId={`project-milestone-down-${m.id}`}
                          variant="secondary"
                          size="sm"
                          disabled={idx === milestones.length - 1 || reorder.isPending}
                          aria-label={t('projects.milestones.moveDown')}
                          onClick={() => move(idx, 1)}
                        >
                          {t('projects.milestones.moveDown')}
                        </Button>
                        <Button
                          testId={`project-milestone-edit-${m.id}`}
                          variant="secondary"
                          size="sm"
                          onClick={() => {
                            saveEdit.reset()
                            setEditForm(milestoneFormFromItem(m, tz))
                            setEditingId(m.id)
                          }}
                        >
                          {t('projects.milestones.edit')}
                        </Button>
                        <Button
                          testId={`project-milestone-delete-${m.id}`}
                          variant="danger"
                          size="sm"
                          onClick={() => {
                            remove.reset()
                            setDeleting(m)
                          }}
                        >
                          {t('projects.milestones.delete')}
                        </Button>
                      </div>
                    )}
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}

      <ConfirmModal
        testId="project-milestone-delete-modal"
        open={deleting !== null}
        title={t('projects.milestones.deleteConfirmTitle')}
        body={t('projects.milestones.deleteConfirmBody')}
        confirmLabel={t('projects.milestones.deleteConfirmSubmit')}
        pending={remove.isPending}
        error={remove.isError ? t(milestoneError(remove.error).key) : undefined}
        onConfirm={() => deleting && remove.mutate(deleting.id)}
        onClose={() => {
          remove.reset()
          setDeleting(null)
        }}
      />
    </Card>
  )
}

const MEETING_TONE: Record<MeetingState, BadgeTone> = {
  scheduled: 'accent',
  held: 'success',
  cancelled: 'neutral',
}

interface MeetingFormValues {
  title: string
  scheduled_at: string
  location: string
  agenda_md: string
  minutes_md: string
  state: MeetingState
}

function emptyMeetingForm(): MeetingFormValues {
  return { title: '', scheduled_at: '', location: '', agenda_md: '', minutes_md: '', state: 'scheduled' }
}

function meetingFormFromItem(m: ProjectMeeting, tz: string | null): MeetingFormValues {
  return {
    title: m.title,
    scheduled_at: tz ? wallClock(m.scheduled_at, tz) : '',
    location: m.location,
    agenda_md: m.agenda_md,
    minutes_md: m.minutes_md,
    state: m.state,
  }
}

function ProjectMeetingsCard({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const tz = useTimeZone()
  const qc = useQueryClient()
  const toast = useToast()

  const list = useQuery(projectMeetingsQuery(projectId))
  const [createOpen, setCreateOpen] = useState(false)
  const [createForm, setCreateForm] = useState<MeetingFormValues>(emptyMeetingForm)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editForm, setEditForm] = useState<MeetingFormValues>(emptyMeetingForm)
  const [deleting, setDeleting] = useState<ProjectMeeting | null>(null)

  const create = useMutation({
    mutationFn: (v: MeetingFormValues) =>
      createProjectMeeting(qc, projectId, {
        title: v.title,
        scheduled_at: v.scheduled_at,
        location: v.location,
        agenda_md: v.agenda_md,
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.meetings.created') })
      setCreateForm(emptyMeetingForm())
      setCreateOpen(false)
    },
  })

  const saveEdit = useMutation({
    mutationFn: ({ id, v }: { id: string; v: MeetingFormValues }) =>
      updateProjectMeeting(qc, projectId, id, {
        title: v.title,
        scheduled_at: v.scheduled_at,
        location: v.location,
        agenda_md: v.agenda_md,
        minutes_md: v.minutes_md,
        state: v.state,
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.meetings.saved') })
      setEditingId(null)
    },
  })

  const remove = useMutation({
    mutationFn: (id: string) => deleteProjectMeeting(qc, projectId, id),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.meetings.deleted') })
      setDeleting(null)
    },
  })

  const meetings = list.data ?? []
  const atLimit = meetings.length >= MAX_PROJECT_MEETINGS
  const stateOptions = MEETING_STATES.map((s) => ({ value: s, label: t(`projects.meetings.state.${s}`) }))
  const createErr = create.isError ? meetingError(create.error) : null
  const editErr = saveEdit.isError ? meetingError(saveEdit.error) : null
  const zoneLabel = tz ?? 'UTC'

  const errFor = (err: { field: MeetingField | null; key: Parameters<typeof t>[0] } | null, field: MeetingField) =>
    err?.field === field ? t(err.key) : undefined

  return (
    <Card testId="project-meetings-card" as="section">
      <CardHeader
        testId="project-meetings-header"
        title={t('projects.meetings.title')}
        action={
          <div data-testid="project-meetings-header-actions" className="flex items-center gap-2">
            <Badge testId="project-meetings-count" tone="neutral">
              {t('projects.meetings.count', { count: meetings.length, max: MAX_PROJECT_MEETINGS })}
            </Badge>
            {!readOnly && !atLimit && (
              <Button
                testId="project-meeting-add-toggle"
                variant="secondary"
                size="sm"
                icon="plus"
                onClick={() => {
                  create.reset()
                  setCreateOpen((o) => !o)
                }}
              >
                {t('projects.meetings.add')}
              </Button>
            )}
          </div>
        }
        className="mb-4"
      />

      {!readOnly && atLimit && (
        <p data-testid="project-meetings-limit" className="mb-3 text-body-sm text-fg-muted">
          {t('projects.meetings.limitReached')}
        </p>
      )}

      {createOpen && !readOnly && (
        <form
          data-testid="project-meeting-create-form"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate(createForm)
          }}
          className="mb-4 flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4"
        >
          <div data-testid="project-meeting-create-fields" className="grid gap-3 sm:grid-cols-2">
            <Input
              testId="project-meeting-create-title"
              label={t('projects.meetings.field.title')}
              required
              maxLength={200}
              value={createForm.title}
              error={errFor(createErr, 'title')}
              onChange={(e) => setCreateForm({ ...createForm, title: e.target.value })}
            />
            <Input
              testId="project-meeting-create-scheduled"
              type="datetime-local"
              dir="ltr"
              required
              label={t('projects.meetings.field.scheduledAt', { zone: zoneLabel })}
              value={createForm.scheduled_at}
              disabled={tz === null}
              error={errFor(createErr, 'scheduled_at')}
              onChange={(e) => setCreateForm({ ...createForm, scheduled_at: e.target.value })}
            />
            <div data-testid="project-meeting-create-location-wrap" className="sm:col-span-2">
              <Input
                testId="project-meeting-create-location"
                label={t('projects.meetings.field.location')}
                maxLength={200}
                value={createForm.location}
                error={errFor(createErr, 'location')}
                onChange={(e) => setCreateForm({ ...createForm, location: e.target.value })}
              />
            </div>
            <div data-testid="project-meeting-create-agenda-wrap" className="sm:col-span-2">
              <Textarea
                testId="project-meeting-create-agenda"
                label={t('projects.meetings.field.agenda')}
                rows={3}
                maxLength={10000}
                value={createForm.agenda_md}
                error={errFor(createErr, 'agenda_md')}
                onChange={(e) => setCreateForm({ ...createForm, agenda_md: e.target.value })}
              />
            </div>
          </div>
          {createErr && createErr.field === null && (
            <FormError testId="project-meeting-create-error" message={t(createErr.key)} />
          )}
          <div data-testid="project-meeting-create-actions" className="flex justify-end gap-2">
            <Button
              testId="project-meeting-create-cancel"
              variant="secondary"
              size="sm"
              onClick={() => {
                create.reset()
                setCreateOpen(false)
              }}
            >
              {t('projects.meetings.cancel')}
            </Button>
            <Button testId="project-meeting-create-submit" type="submit" variant="primary" size="sm" loading={create.isPending}>
              {t('projects.meetings.create')}
            </Button>
          </div>
        </form>
      )}

      {list.isPending ? (
        <SkeletonText testId="project-meetings-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="project-meetings-error" message={t(meetingError(list.error).key)} />
      ) : meetings.length === 0 ? (
        <div data-testid="project-meetings-empty" className="text-body-sm text-fg-muted">
          <p data-testid="project-meetings-empty-title">{t('projects.meetings.empty')}</p>
          <p data-testid="project-meetings-empty-hint" className="mt-1 text-caption">
            {t('projects.meetings.emptyHint')}
          </p>
        </div>
      ) : (
        <MeetingSections testId="project-meetings-list" meetings={meetings}>
          {(m, lapsed) => {
            const isEditing = editingId === m.id && !readOnly
            return (
              <li key={m.id} data-testid={`project-meeting-${m.id}`} className="py-3 first:pt-0 last:pb-0">
                {isEditing ? (
                  <form
                    data-testid={`project-meeting-edit-form-${m.id}`}
                    onSubmit={(e) => {
                      e.preventDefault()
                      saveEdit.mutate({ id: m.id, v: editForm })
                    }}
                    className="flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4"
                  >
                    <div data-testid={`project-meeting-edit-fields-${m.id}`} className="grid gap-3 sm:grid-cols-2">
                      <Input
                        testId={`project-meeting-edit-title-${m.id}`}
                        label={t('projects.meetings.field.title')}
                        required
                        maxLength={200}
                        value={editForm.title}
                        error={errFor(editErr, 'title')}
                        onChange={(e) => setEditForm({ ...editForm, title: e.target.value })}
                      />
                      <Select
                        testId={`project-meeting-edit-state-${m.id}`}
                        label={t('projects.meetings.field.state')}
                        value={editForm.state}
                        options={stateOptions}
                        error={errFor(editErr, 'state')}
                        onChange={(e) => setEditForm({ ...editForm, state: e.target.value as MeetingState })}
                      />
                      <Input
                        testId={`project-meeting-edit-scheduled-${m.id}`}
                        type="datetime-local"
                        dir="ltr"
                        required
                        label={t('projects.meetings.field.scheduledAt', { zone: zoneLabel })}
                        value={editForm.scheduled_at}
                        disabled={tz === null}
                        error={errFor(editErr, 'scheduled_at')}
                        onChange={(e) => setEditForm({ ...editForm, scheduled_at: e.target.value })}
                      />
                      <Input
                        testId={`project-meeting-edit-location-${m.id}`}
                        label={t('projects.meetings.field.location')}
                        maxLength={200}
                        value={editForm.location}
                        error={errFor(editErr, 'location')}
                        onChange={(e) => setEditForm({ ...editForm, location: e.target.value })}
                      />
                      <div data-testid={`project-meeting-edit-agenda-wrap-${m.id}`} className="sm:col-span-2">
                        <Textarea
                          testId={`project-meeting-edit-agenda-${m.id}`}
                          label={t('projects.meetings.field.agenda')}
                          rows={3}
                          maxLength={10000}
                          value={editForm.agenda_md}
                          error={errFor(editErr, 'agenda_md')}
                          onChange={(e) => setEditForm({ ...editForm, agenda_md: e.target.value })}
                        />
                      </div>
                      <div data-testid={`project-meeting-edit-minutes-wrap-${m.id}`} className="sm:col-span-2">
                        <Textarea
                          testId={`project-meeting-edit-minutes-${m.id}`}
                          label={t('projects.meetings.field.minutes')}
                          rows={4}
                          maxLength={20000}
                          value={editForm.minutes_md}
                          error={errFor(editErr, 'minutes_md')}
                          onChange={(e) => setEditForm({ ...editForm, minutes_md: e.target.value })}
                        />
                      </div>
                    </div>
                    {editErr && editErr.field === null && (
                      <FormError testId={`project-meeting-edit-error-${m.id}`} message={t(editErr.key)} />
                    )}
                    <div data-testid={`project-meeting-edit-actions-${m.id}`} className="flex justify-end gap-2">
                      <Button
                        testId={`project-meeting-edit-cancel-${m.id}`}
                        variant="secondary"
                        size="sm"
                        onClick={() => {
                          saveEdit.reset()
                          setEditingId(null)
                        }}
                      >
                        {t('projects.meetings.cancel')}
                      </Button>
                      <Button
                        testId={`project-meeting-edit-save-${m.id}`}
                        type="submit"
                        variant="primary"
                        size="sm"
                        loading={saveEdit.isPending}
                      >
                        {t('projects.meetings.save')}
                      </Button>
                    </div>
                  </form>
                ) : (
                  <div data-testid={`project-meeting-row-${m.id}`} className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
                    <div data-testid={`project-meeting-info-${m.id}`} className="min-w-0 flex-1 space-y-1.5">
                      <div data-testid={`project-meeting-head-${m.id}`} className="flex flex-wrap items-center gap-2">
                        <span data-testid={`project-meeting-title-${m.id}`} dir="auto" className="font-medium text-fg">
                          {m.title}
                        </span>
                        <StatusPill testId={`project-meeting-state-${m.id}`} tone={MEETING_TONE[m.state]}>
                          {t(`projects.meetings.state.${m.state}`)}
                        </StatusPill>
                        {lapsed && (
                          <Badge testId={`project-meeting-lapsed-${m.id}`} tone="warning" shape="tag">
                            {t('projects.meetings.datePassed')}
                          </Badge>
                        )}
                      </div>
                      <div data-testid={`project-meeting-meta-${m.id}`} className="flex flex-wrap gap-x-4 gap-y-1 text-caption text-fg-muted">
                        <span data-testid={`project-meeting-scheduled-${m.id}`} className="tabular-nums">
                          {t('projects.meetings.scheduledAt', { date: fmt.dateTime(m.scheduled_at) })}
                        </span>
                        {m.location && (
                          <span data-testid={`project-meeting-location-${m.id}`} dir="auto">
                            {t('projects.meetings.location', { location: m.location })}
                          </span>
                        )}
                      </div>
                      {m.agenda_md && (
                        <div data-testid={`project-meeting-agenda-wrap-${m.id}`} className="space-y-0.5 pt-1">
                          <p data-testid={`project-meeting-agenda-label-${m.id}`} className="text-caption font-medium text-fg-muted">
                            {t('projects.meetings.agendaLabel')}
                          </p>
                          <p data-testid={`project-meeting-agenda-${m.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                            {m.agenda_md}
                          </p>
                        </div>
                      )}
                      {m.minutes_md && (
                        <div data-testid={`project-meeting-minutes-wrap-${m.id}`} className="space-y-0.5 pt-1">
                          <p data-testid={`project-meeting-minutes-label-${m.id}`} className="text-caption font-medium text-fg-muted">
                            {t('projects.meetings.minutesLabel')}
                          </p>
                          <p data-testid={`project-meeting-minutes-${m.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                            {m.minutes_md}
                          </p>
                        </div>
                      )}
                    </div>
                    {!readOnly && (
                      <div data-testid={`project-meeting-actions-${m.id}`} className="flex shrink-0 flex-wrap items-center gap-1.5">
                        <Button
                          testId={`project-meeting-edit-${m.id}`}
                          variant="secondary"
                          size="sm"
                          onClick={() => {
                            saveEdit.reset()
                            setEditForm(meetingFormFromItem(m, tz))
                            setEditingId(m.id)
                          }}
                        >
                          {t('projects.meetings.edit')}
                        </Button>
                        <Button
                          testId={`project-meeting-delete-${m.id}`}
                          variant="danger"
                          size="sm"
                          onClick={() => {
                            remove.reset()
                            setDeleting(m)
                          }}
                        >
                          {t('projects.meetings.delete')}
                        </Button>
                      </div>
                    )}
                  </div>
                )}
              </li>
            )
          }}
        </MeetingSections>
      )}

      <ConfirmModal
        testId="project-meeting-delete-modal"
        open={deleting !== null}
        title={t('projects.meetings.deleteConfirmTitle')}
        body={t('projects.meetings.deleteConfirmBody')}
        confirmLabel={t('projects.meetings.deleteConfirmSubmit')}
        pending={remove.isPending}
        error={remove.isError ? t(meetingError(remove.error).key) : undefined}
        onConfirm={() => deleting && remove.mutate(deleting.id)}
        onClose={() => {
          remove.reset()
          setDeleting(null)
        }}
      />
    </Card>
  )
}

interface FeedbackDraft {
  /** Empty until the professor chooses a verdict. */
  status: ReportFeedbackStatus | ''
  comment: string
}

const EMPTY_FEEDBACK: FeedbackDraft = { status: '', comment: '' }

function ReportFeedbackForm({
  projectId,
  report,
  draft,
  onDraft,
  onSaved,
  onCancel,
}: {
  projectId: string
  report: ProjectReport
  draft: FeedbackDraft
  onDraft: (next: FeedbackDraft) => void
  onSaved: () => void
  onCancel: () => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const { status, comment } = draft
  const [statusError, setStatusError] = useState<string | null>(null)
  const [clientError, setClientError] = useState<string | null>(null)
  const select = useRef<HTMLSelectElement>(null)
  useEffect(() => select.current?.focus(), [])

  const mutation = useMutation({
    mutationFn: (verdict: ReportFeedbackStatus) =>
      postProjectReportFeedback(qc, projectId, report.id, {
        status: verdict,
        comment_md: comment.trim() ? comment : undefined,
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.reports.feedback.saved') })
      onSaved()
    },
  })

  const err = mutation.isError ? reportFeedbackError(mutation.error) : null

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (mutation.isPending) return
    if (status === '') {
      setStatusError(t('projects.reports.feedback.error.statusRequired'))
      return
    }
    if (status === 'commented' && comment.trim() === '') {
      setClientError(t('projects.reports.feedback.error.commentRequired'))
      return
    }
    setClientError(null)
    mutation.mutate(status)
  }

  return (
    <form
      data-testid={`project-report-feedback-form-${report.id}`}
      noValidate
      onSubmit={onSubmit}
      className="mt-2 flex flex-col gap-2.5 rounded-lg border border-border bg-surface-muted p-3"
    >
      <div
        data-testid={`project-report-feedback-form-fields-${report.id}`}
        className="grid gap-2.5 sm:grid-cols-[minmax(10rem,14rem)_1fr]"
      >
        <Select
          ref={select}
          testId={`project-report-feedback-status-select-${report.id}`}
          label={t('projects.reports.feedback.statusLabel')}
          placeholder={t('projects.reports.feedback.statusPlaceholder')}
          value={status}
          options={FEEDBACK_STATUSES.map((s) => ({ value: s, label: t(`projects.reports.feedback.status.${s}`) }))}
          error={statusError ?? (err?.field === 'status' ? t(err.key) : undefined)}
          onChange={(e) => {
            onDraft({ status: e.target.value as ReportFeedbackStatus | '', comment })
            setStatusError(null)
            setClientError(null)
            if (mutation.isError) mutation.reset()
          }}
        />
        <Textarea
          testId={`project-report-feedback-comment-input-${report.id}`}
          label={
            status === 'commented'
              ? t('projects.reports.feedback.commentRequiredLabel')
              : t('projects.reports.feedback.commentLabel')
          }
          placeholder={t('projects.reports.feedback.commentPlaceholder')}
          dir="auto"
          rows={2}
          maxLength={MAX_REPORT_FEEDBACK_COMMENT}
          value={comment}
          error={clientError ?? (err?.field === 'comment_md' ? t(err.key) : undefined)}
          onChange={(e) => {
            onDraft({ status, comment: e.target.value })
            if (clientError) setClientError(null)
            if (mutation.isError) mutation.reset()
          }}
        />
      </div>
      {err && err.field === null && (
        <FormError testId={`project-report-feedback-error-${report.id}`} message={t(err.key)} />
      )}
      <div data-testid={`project-report-feedback-form-actions-${report.id}`} className="flex justify-end gap-2">
        <Button testId={`project-report-feedback-cancel-${report.id}`} variant="ghost" size="sm" onClick={onCancel}>
          {t('projects.cancel')}
        </Button>
        <Button
          testId={`project-report-feedback-submit-${report.id}`}
          type="submit"
          variant="secondary"
          size="sm"
          loading={mutation.isPending}
        >
          {t('projects.reports.feedback.submit')}
        </Button>
      </div>
    </form>
  )
}

function ProjectReportsCard({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const list = useQuery(projectReportsQuery(projectId))
  const reports = list.data ?? []
  // One feedback form at a time; a draft stays when another report is opened.
  const [openId, setOpenId] = useState<string | null>(null)
  const [drafts, setDrafts] = useState<Record<string, FeedbackDraft>>({})
  // The report whose "give feedback" button takes the focus back when its form closes.
  const refocus = useRef<string | null>(null)

  const closeForm = (reportId: string) => {
    setDrafts((prev) => ({ ...prev, [reportId]: EMPTY_FEEDBACK }))
    // A save that ends after another form was opened leaves that one, and the focus, alone.
    setOpenId((current) => {
      if (current !== reportId) return current
      refocus.current = reportId
      return null
    })
  }

  return (
    <Card testId="project-reports-card" as="section">
      <CardHeader
        testId="project-reports-header"
        title={t('projects.reports.title')}
        action={
          <Badge testId="project-reports-count" tone="neutral">
            {t('projects.reports.count', { count: reports.length, max: MAX_PROJECT_REPORTS })}
          </Badge>
        }
        className="mb-4"
      />

      {list.isPending ? (
        <SkeletonText testId="project-reports-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="project-reports-error" message={t(reportError(list.error).key)} />
      ) : reports.length === 0 ? (
        <p data-testid="project-reports-empty" className="text-body-sm text-fg-muted">
          {t('projects.reports.empty')}
        </p>
      ) : (
        <ul data-testid="project-reports-list" className="divide-y divide-divider">
          {reports.map((r) => (
            <li key={r.id} data-testid={`project-report-${r.id}`} className="space-y-2 py-3 first:pt-0 last:pb-0">
              <div data-testid={`project-report-head-${r.id}`} className="flex flex-wrap items-center gap-2">
                <Badge testId={`project-report-rev-${r.id}`} tone="accent" shape="tag">
                  {t('projects.reports.rev', { rev: r.rev })}
                </Badge>
                <span data-testid={`project-report-meta-${r.id}`} dir="auto" className="text-caption text-fg-muted tabular-nums">
                  {t('projects.reports.submittedBy', {
                    name: r.submitted_by_name,
                    date: fmt.dateTime(r.created_at, 'short'),
                  })}
                </span>
              </div>
              {r.note_md && (
                <p data-testid={`project-report-note-${r.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                  {r.note_md}
                </p>
              )}
              <ul data-testid={`project-report-files-${r.id}`} className="flex flex-wrap gap-2">
                {r.files.map((f) => (
                  <li key={f.id} data-testid={`project-report-file-${r.id}-${f.id}`}>
                    <a
                      data-testid={`project-report-file-link-${r.id}-${f.id}`}
                      href={projectReportFileUrl(projectId, f.id)}
                      target="_blank"
                      rel="noreferrer"
                      dir="auto"
                      className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-surface-muted px-2.5 py-1 text-caption font-medium text-link hover:border-border-strong hover:text-link-hover"
                    >
                      <span data-testid={`project-report-file-name-${r.id}-${f.id}`}>{f.name}</span>
                      <span data-testid={`project-report-file-size-${r.id}-${f.id}`} className="text-fg-muted tabular-nums">
                        ({formatBytes(fmt, f.size)})
                      </span>
                    </a>
                  </li>
                ))}
              </ul>
              {(r.feedback?.length ?? 0) > 0 && (
                <ul
                  data-testid={`project-report-feedback-list-${r.id}`}
                  className="mt-2 space-y-2 border-s-2 border-border ps-3"
                >
                  {r.feedback.map((fb) => (
                    <li
                      key={fb.id}
                      data-testid={`project-report-feedback-${r.id}-${fb.id}`}
                      className="space-y-1"
                    >
                      <div
                        data-testid={`project-report-feedback-head-${r.id}-${fb.id}`}
                        className="flex flex-wrap items-center gap-2"
                      >
                        <StatusPill
                          testId={`project-report-feedback-status-${r.id}-${fb.id}`}
                          tone={REPORT_FEEDBACK_TONES[fb.status]}
                        >
                          {t(`projects.reports.feedback.status.${fb.status}`)}
                        </StatusPill>
                        <span
                          data-testid={`project-report-feedback-meta-${r.id}-${fb.id}`}
                          dir="auto"
                          className="text-caption text-fg-muted tabular-nums"
                        >
                          {t('projects.reports.feedback.by', {
                            name: fb.author_name,
                            date: fmt.dateTime(fb.created_at, 'short'),
                          })}
                        </span>
                      </div>
                      {fb.comment_md && (
                        <p
                          data-testid={`project-report-feedback-comment-${r.id}-${fb.id}`}
                          dir="auto"
                          className="whitespace-pre-wrap text-body-sm text-fg-secondary"
                        >
                          {fb.comment_md}
                        </p>
                      )}
                    </li>
                  ))}
                </ul>
              )}
              {!readOnly &&
                ((r.feedback?.length ?? 0) >= MAX_REPORT_FEEDBACK ? (
                  <div data-testid={`project-report-feedback-limit-wrap-${r.id}`} className="pt-1">
                    <InfoBanner testId={`project-report-feedback-limit-${r.id}`} tone="warning" live="none">
                      {t('projects.reports.feedback.limitReached')}
                    </InfoBanner>
                  </div>
                ) : openId === r.id ? (
                  <ReportFeedbackForm
                    projectId={projectId}
                    report={r}
                    draft={drafts[r.id] ?? EMPTY_FEEDBACK}
                    onDraft={(next) => setDrafts((prev) => ({ ...prev, [r.id]: next }))}
                    onSaved={() => closeForm(r.id)}
                    onCancel={() => closeForm(r.id)}
                  />
                ) : (
                  <Button
                    ref={(el) => {
                      if (el && refocus.current === r.id) {
                        refocus.current = null
                        el.focus()
                      }
                    }}
                    testId={`project-report-feedback-open-${r.id}`}
                    variant="secondary"
                    size="sm"
                    onClick={() => {
                      refocus.current = null
                      setOpenId(r.id)
                    }}
                  >
                    {t('projects.reports.feedback.open')}
                  </Button>
                ))}
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}

export function ProjectPage() {
  const { t } = useI18n()
  const { orgId, projectId } = detailRoute.useParams()
  const qc = useQueryClient()
  const toast = useToast()
  const navigate = useNavigate()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const project = useQuery(projectQuery(projectId))
  const [draft, setDraft] = useState<{ key: string; values: ProjectFormValues } | null>(null)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [archiveOpen, setArchiveOpen] = useState(false)
  const [unlinking, setUnlinking] = useState<LinkedStudent | null>(null)

  const save = useMutation({
    mutationFn: (v: ProjectFormValues) =>
      updateProject(qc, projectId, {
        title: v.title,
        kind: v.kind,
        description_md: v.description_md,
        company_name: v.company_name,
        external_supervisor: v.external_supervisor,
        semester_id: v.semester_id || null,
        starts_on: v.starts_on || null,
        ends_on: v.ends_on || null,
      }),
    onSuccess: () => {
      setDraft(null)
      toast.push({ kind: 'success', message: t('projects.saved') })
    },
  })

  const setState = useMutation({
    mutationFn: (nextState: ProjectState) => updateProject(qc, projectId, { state: nextState }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.saved') })
    },
  })

  const archive = useMutation({
    mutationFn: () => updateProject(qc, projectId, { state: 'archived' }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.saved') })
      setArchiveOpen(false)
    },
  })

  const remove = useMutation({
    mutationFn: () => deleteProject(qc, projectId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.deleted') })
      setDeleteOpen(false)
      void navigate({ to: '/workspace/$orgId/projects', params: { orgId }, search: {} })
    },
  })

  const linkStudent = useMutation({
    mutationFn: (accountId: string) => linkProjectStudent(qc, projectId, accountId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.students.linked') })
    },
  })

  const unlinkStudent = useMutation({
    mutationFn: (studentId: string) => unlinkProjectStudent(qc, projectId, studentId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.students.unlinked') })
      setUnlinking(null)
    },
  })

  const p = project.data
  const draftKey = p ? `${p.id}:${p.updated_at}` : ''
  const form = p ? (draft?.key === draftKey ? draft.values : formFromProject(p)) : null
  const isArchived = p?.state === 'archived'
  const isReadOnly = Boolean(p?.read_only || impersonating)
  const canUnarchive = Boolean(p && isArchived && !impersonating)

  const saveErr = save.isError ? projectError(save.error) : null
  const stateErr = setState.isError ? projectError(setState.error) : null
  const studentErr = linkStudent.isError ? projectError(linkStudent.error) : null
  const linkedIds = new Set((p?.students ?? []).map((s) => s.account_id))

  const askArchive = () => {
    archive.reset()
    setState.reset()
    setArchiveOpen(true)
  }

  return (
    <ProfessorShell orgId={orgId} active="projects">
      <div data-testid="project-back-wrap" className="mb-3">
        <BackLink testId="project-back" to="/workspace/$orgId/projects" params={{ orgId }}>
          {t('projects.backToList')}
        </BackLink>
      </div>

      {project.isPending ? (
        <SkeletonText testId="project-loading" lines={6} />
      ) : project.isError || !p ? (
        <FormError testId="project-error" message={t(projectError(project.error).key)} />
      ) : (
        <div data-testid="project-content" className="flex flex-col gap-4">
          <PageHeader
            testId="project-header"
            title={p.title}
            titleAside={
              <>
                <Badge testId="project-kind-badge" tone={KIND_TONE[p.kind]} shape="tag">
                  {t(`projects.kind.${p.kind}`)}
                </Badge>
                <StatusPill testId="project-state-badge" tone={STATE_TONE[p.state]}>
                  {t(`projects.state.${p.state}`)}
                </StatusPill>
              </>
            }
            actions={
              <>
                {p.state === 'active' && (
                  <>
                    <Button
                      testId="project-complete"
                      variant="secondary"
                      size="sm"
                      disabled={isReadOnly}
                      loading={setState.isPending}
                      onClick={() => setState.mutate('completed')}
                    >
                      {t('projects.action.complete')}
                    </Button>
                    <Button
                      testId="project-archive"
                      variant="secondary"
                      size="sm"
                      disabled={isReadOnly}
                      onClick={askArchive}
                    >
                      {t('projects.action.archive')}
                    </Button>
                  </>
                )}
                {p.state === 'completed' && (
                  <>
                    <Button
                      testId="project-activate"
                      variant="secondary"
                      size="sm"
                      disabled={isReadOnly}
                      loading={setState.isPending}
                      onClick={() => setState.mutate('active')}
                    >
                      {t('projects.action.activate')}
                    </Button>
                    <Button
                      testId="project-archive"
                      variant="secondary"
                      size="sm"
                      disabled={isReadOnly}
                      onClick={askArchive}
                    >
                      {t('projects.action.archive')}
                    </Button>
                  </>
                )}
                {p.state === 'archived' && (
                  <Button
                    testId="project-unarchive"
                    variant="secondary"
                    size="sm"
                    disabled={!canUnarchive}
                    loading={setState.isPending}
                    onClick={() => setState.mutate('active')}
                  >
                    {t('projects.action.unarchive')}
                  </Button>
                )}
                {/* Delete stays out of the action row. */}
                {!isArchived && !isReadOnly && (
                  <Menu
                    testId="project-more"
                    label={t('projects.action.more')}
                    trigger={<Icon testId="project-more-icon" name="more" size={18} />}
                    triggerClassName="size-11 border border-border bg-surface text-fg hover:border-border-strong hover:bg-surface-subtle md:size-9"
                  >
                    {(close) => (
                      <MenuItem close={close} testId="project-delete" icon="trash" tone="danger" onSelect={() => setDeleteOpen(true)}>
                        {t('projects.action.delete')}
                      </MenuItem>
                    )}
                  </Menu>
                )}
              </>
            }
          />

          {stateErr && <FormError testId="project-state-error" message={t(stateErr.key)} />}

          {isReadOnly && (
            <InfoBanner testId="project-readonly-banner" tone="warning" live="none">
              {isArchived ? t('projects.readOnlyArchived') : t('projects.readOnlyBanner')}
            </InfoBanner>
          )}

          <Card testId="project-edit-card" as="section">
            <CardHeader testId="project-edit-header" title={t('projects.overview')} className="mb-4" />
            {form && (
              <form
                data-testid="project-edit-form"
                onSubmit={(e) => {
                  e.preventDefault()
                  save.mutate(form)
                }}
                className="flex flex-col gap-4"
              >
                <ProjectFields
                  testId="project-edit"
                  value={form}
                  onChange={(next) => setDraft({ key: draftKey, values: next })}
                  disabled={isReadOnly}
                  errorField={saveErr?.field ?? null}
                  errorText={saveErr ? t(saveErr.key) : undefined}
                  showSemesters={true}
                />
                {saveErr && saveErr.field === null && (
                  <FormError testId="project-edit-error" message={t(saveErr.key)} />
                )}
                <div data-testid="project-edit-actions" className="flex justify-end">
                  <Button
                    testId="project-save"
                    type="submit"
                    variant="primary"
                    disabled={isReadOnly}
                    loading={save.isPending}
                  >
                    {t('projects.save')}
                  </Button>
                </div>
              </form>
            )}
          </Card>

          <ProjectMilestonesCard projectId={p.id} readOnly={isReadOnly} />

          <ProjectMeetingsCard projectId={p.id} readOnly={isReadOnly} />

          <ProjectReportsCard projectId={p.id} readOnly={isReadOnly} />

          <ProjectChatCard projectId={p.id} role="professor" testIdPrefix="project-chat" />

          <Card testId="project-students-card" as="section">
            <CardHeader
              testId="project-students-header"
              title={t('projects.students.title')}
              action={
                <Badge testId="project-students-count" tone="neutral">
                  {t('projects.students.count', { count: p.students.length, max: MAX_PROJECT_STUDENTS })}
                </Badge>
              }
              className="mb-4"
            />

            {studentErr && <FormError testId="project-students-error" message={t(studentErr.key)} />}

            {p.students.length === 0 ? (
              <p data-testid="project-students-empty" className="text-body-sm text-fg-muted">
                {t('projects.students.empty')}
              </p>
            ) : (
              <ul data-testid="project-students-list" className="divide-y divide-divider">
                {p.students.map((s) => (
                  <li
                    key={s.account_id}
                    data-testid={`project-student-${s.account_id}`}
                    className="flex flex-wrap items-center justify-between gap-2 py-2.5 first:pt-0 last:pb-0"
                  >
                    <div data-testid={`project-student-info-${s.account_id}`} className="min-w-0">
                      <p data-testid={`project-student-name-${s.account_id}`} dir="auto" className="font-medium text-fg">
                        {s.display_name}
                      </p>
                      {(s.email || s.institutional_id) && (
                        <p data-testid={`project-student-meta-${s.account_id}`} className="text-caption text-fg-muted">
                          {[s.email, s.institutional_id].filter(Boolean).join(' · ')}
                        </p>
                      )}
                    </div>
                    {!isReadOnly && (
                      <Button
                        testId={`project-student-unlink-${s.account_id}`}
                        variant="secondary"
                        size="sm"
                        onClick={() => {
                          unlinkStudent.reset()
                          setUnlinking(s)
                        }}
                      >
                        {t('projects.students.unlink')}
                      </Button>
                    )}
                  </li>
                ))}
              </ul>
            )}

            {!isReadOnly && (
              <div data-testid="project-student-add" className="mt-4 border-t border-divider pt-4">
                {p.students.length >= MAX_PROJECT_STUDENTS ? (
                  <p data-testid="project-students-limit" className="text-body-sm text-fg-muted">
                    {t('projects.students.limitReached')}
                  </p>
                ) : (
                  <StudentPicker
                    testId="project"
                    excludeIds={linkedIds}
                    actionLabel={t('projects.students.link')}
                    pending={linkStudent.isPending}
                    onPick={(o) => linkStudent.mutate(o.id)}
                  />
                )}
              </div>
            )}
          </Card>

          <ConfirmModal
            testId="project-archive-modal"
            open={archiveOpen}
            title={t('projects.archiveConfirmTitle')}
            body={t('projects.archiveConfirmBody')}
            confirmLabel={t('projects.action.archive')}
            pending={archive.isPending}
            error={archive.isError ? t(projectError(archive.error).key) : undefined}
            onConfirm={() => archive.mutate()}
            onClose={() => {
              archive.reset()
              setArchiveOpen(false)
            }}
          />

          <ConfirmModal
            testId="project-unlink-modal"
            open={unlinking !== null}
            title={t('projects.students.unlinkConfirmTitle')}
            body={t('projects.students.unlinkConfirmBody', { name: unlinking?.display_name ?? '' })}
            confirmLabel={t('projects.students.unlink')}
            pending={unlinkStudent.isPending}
            error={unlinkStudent.isError ? t(projectError(unlinkStudent.error).key) : undefined}
            onConfirm={() => unlinking && unlinkStudent.mutate(unlinking.account_id)}
            onClose={() => {
              unlinkStudent.reset()
              setUnlinking(null)
            }}
          />

          <ConfirmModal
            testId="project-delete-modal"
            open={deleteOpen}
            title={t('projects.deleteConfirmTitle')}
            body={t('projects.deleteConfirmBody')}
            confirmLabel={t('projects.deleteConfirmSubmit')}
            pending={remove.isPending}
            error={remove.isError ? t(projectError(remove.error).key) : undefined}
            onConfirm={() => remove.mutate()}
            onClose={() => {
              remove.reset()
              setDeleteOpen(false)
            }}
          />
        </div>
      )}
    </ProfessorShell>
  )
}
