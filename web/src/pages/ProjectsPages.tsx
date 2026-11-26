// Professor projects & internships list (M12-T01b):
// /workspace/$orgId/projects: active projects by default, state/kind filters and
// search kept in the URL, attention flags, cursor pagination and the create dialog. One project's page is in workspace/projects/.
// Spec: docs/specs/projects.md.
import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { SEARCH_DEBOUNCE_MS } from '../app/search-box'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Badge, StatusPill } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { Modal } from '../ui/Modal'
import { SearchField } from '../ui/SearchField'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { byAttention } from '../workspace/projects/attention-order'
import { ProfessorAttentionFlags } from '../workspace/projects/ListAttention'
import { emptyForm, type ProjectFormValues } from '../workspace/projects/project-form'
import { ProjectDates } from '../workspace/projects/ProjectDates'
import { ProjectFields } from '../workspace/projects/ProjectFields'
import { StudentPicker } from '../workspace/projects/StudentPicker'
import { KIND_TONE, STATE_TONE } from '../workspace/projects/tones'
import {
  createProject,
  MAX_PROJECT_STUDENTS,
  PROJECT_KINDS,
  PROJECT_STATES,
  PROJECT_SEARCH_MAX,
  projectError,
  projectSearchTerm,
  projectsQuery,
  type ProjectKind,
  type ProjectListState,
  type StudentOption,
} from '../workspace/projects-api'

const listRoute = getRouteApi('/workspace/$orgId/projects/')

export function ProjectsPage() {
  const { t } = useI18n()
  const { orgId } = listRoute.useParams()
  const { state, kind, q } = listRoute.useSearch()
  const navigate = useNavigate()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const [createOpen, setCreateOpen] = useState(false)

  // The field holds what is typed; the URL holds what is searched, once it rests.
  const [text, setText] = useState(q ?? '')
  const [sent, setSent] = useState(q)
  const [seen, setSeen] = useState(q)
  if (q !== seen) {
    setSeen(q)
    // Changed from outside (back, a link): the field follows.
    if (q !== sent) {
      setSent(q)
      setText(q ?? '')
    }
  }
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])

  const setSearch = (next: { state?: ProjectListState; kind?: ProjectKind; q?: string }, replace = false) => {
    clearTimeout(timer.current)
    setSent(next.q)
    void navigate({ to: '/workspace/$orgId/projects', params: { orgId }, search: next, replace })
  }
  // A filter changed while the text is still resting takes it along.
  const filter = (next: { state?: ProjectListState; kind?: ProjectKind }) => setSearch({ ...next, q: projectSearchTerm(text) })
  const type = (value: string) => {
    setText(value)
    clearTimeout(timer.current)
    const term = projectSearchTerm(value)
    if (term !== q) timer.current = setTimeout(() => setSearch({ state, kind, q: term }, true), SEARCH_DEBOUNCE_MS)
  }

  const list = useInfiniteQuery({
    ...projectsQuery({ state: state === 'all' ? undefined : (state ?? 'active'), kind, q }),
    placeholderData: keepPreviousData,
  })
  const items = byAttention(list.data?.pages.flatMap((p) => p.projects) ?? [])
  const empty = !list.isPlaceholderData && list.isSuccess && items.length === 0
  // An empty list without a search: are there projects at all?
  const any = useInfiniteQuery({ ...projectsQuery(), enabled: empty && !q })
  const loading = list.isPending || (list.isPlaceholderData && items.length === 0) || (empty && any.isLoading)
  const emptyText = q
    ? ({ id: 'projects-no-result', title: 'projects.list.noResult', hint: 'projects.list.noResultHint' } as const)
    : any.data?.pages[0]?.projects.length === 0
      ? ({ id: 'projects-empty', title: 'projects.empty', hint: 'projects.emptyHint' } as const)
      : !state && !kind
        ? ({ id: 'projects-none-active', title: 'projects.list.noneActive', hint: 'projects.list.noneActiveHint' } as const)
        : ({ id: 'projects-no-match', title: 'projects.list.noMatch', hint: 'projects.list.noMatchHint' } as const)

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
        <SearchField
          testId="projects-search"
          label={t('projects.list.search')}
          placeholder={t('projects.list.search')}
          clearLabel={t('projects.list.searchClear')}
          variant="bordered"
          size="lg"
          className="w-full sm:max-w-md"
          dir="auto"
          maxLength={PROJECT_SEARCH_MAX}
          value={text}
          onChange={type}
        />
        <ChipRow testId="projects-state-filter" label={t('projects.filter.state')}>
          {PROJECT_STATES.map((s) => {
            const value = s === 'active' ? undefined : s
            return (
              <FilterChip
                key={s}
                testId={`projects-state-${s}`}
                pressed={state === value}
                onClick={() => filter({ state: state === value ? undefined : value, kind })}
              >
                {t(`projects.state.${s}`)}
              </FilterChip>
            )
          })}
          <FilterChip testId="projects-state-all" pressed={state === 'all'} onClick={() => filter({ state: 'all', kind })}>
            {t('projects.filter.allStates')}
          </FilterChip>
        </ChipRow>

        <ChipRow testId="projects-kind-filter" label={t('projects.filter.kind')}>
          <FilterChip
            testId="projects-kind-all"
            pressed={!kind}
            onClick={() => filter({ state })}
          >
            {t('projects.filter.allKinds')}
          </FilterChip>
          {PROJECT_KINDS.map((k) => (
            <FilterChip
              key={k}
              testId={`projects-kind-${k}`}
              pressed={kind === k}
              onClick={() => filter({ state, kind: kind === k ? undefined : k })}
            >
              {t(`projects.kind.${k}`)}
            </FilterChip>
          ))}
        </ChipRow>
      </div>

      {loading ? (
        <SkeletonText testId="projects-loading" lines={4} />
      ) : list.isError ? (
        <FormError testId="projects-error" message={t(projectError(list.error).key)} />
      ) : items.length === 0 ? (
        <Card testId="projects-empty-card">
          <EmptyState
            testId={emptyText.id}
            icon={q ? 'search' : 'folder'}
            title={t(emptyText.title)}
            description={t(emptyText.hint)}
            action={
              emptyText.id !== 'projects-empty' && state !== 'all' ? (
                <Button testId="projects-show-all" variant="secondary" size="sm" onClick={() => filter({ state: 'all', kind })}>
                  {t('projects.list.showAll')}
                </Button>
              ) : undefined
            }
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
                  <ProfessorAttentionFlags testId="projects" id={p.id} attention={p.attention} />
                </Card>
              </li>
            ))}
          </ul>
          {list.hasNextPage && !list.isPlaceholderData && (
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
