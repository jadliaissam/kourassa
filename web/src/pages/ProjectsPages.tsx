// Professor projects & internships screens (M12-T01b):
// - /workspace/$orgId/projects: list with state/kind filters, cursor pagination, create modal.
// - /workspace/$orgId/projects/$projectId: overview/edit, state transitions, delete, student links.
// Spec: docs/specs/projects.md.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge, StatusPill, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { SearchField } from '../ui/SearchField'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { orgYearsQuery } from '../workspace/classes-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import {
  createProject,
  deleteProject,
  linkProjectStudent,
  MAX_PROJECT_STUDENTS,
  PROJECT_KINDS,
  PROJECT_STATES,
  PROJECT_STUDENT_QUERY_MIN,
  projectError,
  projectQuery,
  projectsQuery,
  searchProjectStudentsQuery,
  unlinkProjectStudent,
  updateProject,
  type Project,
  type ProjectField,
  type ProjectKind,
  type ProjectState,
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
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.created') })
      setForm(emptyForm())
      onClose()
      void navigate({ to: '/workspace/$orgId/projects', params: { orgId }, search: {} })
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
  const [studentQuery, setStudentQuery] = useState('')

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
    },
  })

  const p = project.data
  const draftKey = p ? `${p.id}:${p.updated_at}` : ''
  const form = p ? (draft?.key === draftKey ? draft.values : formFromProject(p)) : null
  const isArchived = p?.state === 'archived'
  const isReadOnly = Boolean(p?.read_only || impersonating)
  const canUnarchive = Boolean(p && isArchived && !impersonating)

  const trimmedSearch = studentQuery.trim()
  const searchEnabled = Boolean(p && !isReadOnly && p.students.length < MAX_PROJECT_STUDENTS && (trimmedSearch.length === 0 || trimmedSearch.length >= PROJECT_STUDENT_QUERY_MIN))
  const studentOptions = useQuery({
    ...searchProjectStudentsQuery(studentQuery),
    enabled: searchEnabled,
  })

  const saveErr = save.isError ? projectError(save.error) : null
  const stateErr = setState.isError ? projectError(setState.error) : null
  const studentErr = linkStudent.isError
    ? projectError(linkStudent.error)
    : unlinkStudent.isError
      ? projectError(unlinkStudent.error)
      : null

  const linkedIds = new Set((p?.students ?? []).map((s) => s.account_id))
  const availableOptions = (studentOptions.data ?? []).filter((o) => !linkedIds.has(o.id))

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
                      loading={setState.isPending}
                      onClick={() => setState.mutate('archived')}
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
                      loading={setState.isPending}
                      onClick={() => setState.mutate('archived')}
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
                {!isArchived && (
                  <Button
                    testId="project-delete"
                    variant="danger"
                    size="sm"
                    disabled={isReadOnly}
                    onClick={() => setDeleteOpen(true)}
                  >
                    {t('projects.action.delete')}
                  </Button>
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
                        loading={unlinkStudent.isPending}
                        onClick={() => unlinkStudent.mutate(s.account_id)}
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
                  <div data-testid="project-student-search-wrap" className="flex flex-col gap-3">
                    <SearchField
                      testId="project-student-search"
                      label={t('projects.students.search')}
                      placeholder={t('projects.students.search')}
                      variant="bordered"
                      value={studentQuery}
                      onChange={setStudentQuery}
                    />
                    {trimmedSearch.length === 1 ? (
                      <p data-testid="project-student-search-hint" className="text-caption text-fg-muted">
                        {t('projects.students.searchHint')}
                      </p>
                    ) : studentOptions.isPending ? (
                      <SkeletonText testId="project-student-search-loading" lines={2} />
                    ) : studentOptions.isError ? (
                      <FormError testId="project-student-search-error" message={t(projectError(studentOptions.error).key)} />
                    ) : availableOptions.length === 0 ? (
                      <p data-testid="project-student-search-empty" className="text-caption text-fg-muted">
                        {t('projects.students.searchEmpty')}
                      </p>
                    ) : (
                      <ul data-testid="project-student-options" className="divide-y divide-divider rounded-lg border border-border">
                        {availableOptions.map((o) => (
                          <li
                            key={o.id}
                            data-testid={`project-student-option-${o.id}`}
                            className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
                          >
                            <div data-testid={`project-student-option-info-${o.id}`} className="min-w-0">
                              <p data-testid={`project-student-option-name-${o.id}`} dir="auto" className="text-body-sm font-medium text-fg">
                                {o.display_name}
                              </p>
                              <p data-testid={`project-student-option-meta-${o.id}`} className="text-caption text-fg-muted">
                                {[o.email, o.institutional_id].filter(Boolean).join(' · ')}
                              </p>
                            </div>
                            <Button
                              testId={`project-student-link-${o.id}`}
                              variant="secondary"
                              size="sm"
                              loading={linkStudent.isPending}
                              onClick={() => linkStudent.mutate(o.id)}
                            >
                              {t('projects.students.link')}
                            </Button>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                )}
              </div>
            )}
          </Card>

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
