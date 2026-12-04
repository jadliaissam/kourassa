// Professor PhD supervision screens (M13-T01b):
// - /workspace/$orgId/phd: list with state filter, cursor pagination, create modal.
// - /workspace/$orgId/phd/$phdId: overview/edit, state transitions, delete, co-supervisors, stages,
//   yearly reports (PhdReports.tsx), publications (PhdDeliverables.tsx), comments,
//   timeline (PhdTimeline.tsx).
// Spec: docs/specs/phd.md.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { AltName } from '../ui/AltName'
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
import { ProfessorShell } from '../workspace/ProfessorShell'
import { PhdDeliverablesCard } from './PhdDeliverables'
import { PhdReportsCard } from './PhdReports'
import { PhdTimelineCard } from './PhdTimeline'
import {
  addPhdCosupervisor,
  createPhdRecord,
  createPhdStage,
  deletePhdRecord,
  deletePhdStage,
  isPhdStageOverdue,
  MAX_PHD_COSUPERVISORS,
  MAX_PHD_STAGES,
  PHD_QUERY_MIN,
  PHD_STAGE_STATUSES,
  PHD_STATES,
  phdCommentError,
  phdCommentsQuery,
  phdError,
  phdRecordQuery,
  phdRecordsQuery,
  phdStageError,
  phdStagesQuery,
  postPhdComment,
  removePhdCosupervisor,
  reorderPhdStages,
  searchPhdProfessorsQuery,
  searchPhdStudentsQuery,
  updatePhdRecord,
  updatePhdStage,
  type PhdField,
  type PhdRecord,
  type PhdRole,
  type PhdStage,
  type PhdStageField,
  type PhdStageStatus,
  type PhdState,
  type PhdStudentOption,
} from '../workspace/phd-api'

const listRoute = getRouteApi('/workspace/$orgId/phd/')
const detailRoute = getRouteApi('/workspace/$orgId/phd/$phdId')

const STATE_TONE: Record<PhdState, BadgeTone> = {
  active: 'success',
  defended: 'accent',
  suspended: 'warning',
  archived: 'neutral',
}

const ROLE_TONE: Record<PhdRole, BadgeTone> = {
  supervisor: 'accent',
  cosupervisor: 'cyan',
}

interface PhdFormValues {
  title: string
  laboratory: string
  specialty: string
  enrollment_year: string
  started_on: string
  defended_on: string
  abstract_md: string
}

function emptyForm(): PhdFormValues {
  return {
    title: '',
    laboratory: '',
    specialty: '',
    enrollment_year: String(new Date().getFullYear()),
    started_on: '',
    defended_on: '',
    abstract_md: '',
  }
}

function formFromPhd(p: PhdRecord): PhdFormValues {
  return {
    title: p.title,
    laboratory: p.laboratory,
    specialty: p.specialty,
    enrollment_year: String(p.enrollment_year),
    started_on: p.started_on ?? '',
    defended_on: p.defended_on ?? '',
    abstract_md: p.abstract_md,
  }
}

function PhdFields({
  testId,
  value,
  onChange,
  disabled,
  errorField,
  errorText,
  showDefendedOn,
}: {
  testId: string
  value: PhdFormValues
  onChange: (next: PhdFormValues) => void
  disabled?: boolean
  errorField: PhdField | null
  errorText?: string
  showDefendedOn: boolean
}) {
  const { t } = useI18n()
  const errFor = (f: PhdField) => (errorField === f ? errorText : undefined)

  return (
    <div data-testid={`${testId}-fields`} className="grid gap-4 sm:grid-cols-2">
      <div data-testid={`${testId}-title-wrap`} className="sm:col-span-2">
        <Input
          testId={`${testId}-title`}
          label={t('phd.field.title')}
          required
          maxLength={300}
          disabled={disabled}
          value={value.title}
          error={errFor('title')}
          onChange={(e) => onChange({ ...value, title: e.target.value })}
        />
      </div>
      <Input
        testId={`${testId}-laboratory`}
        label={t('phd.field.laboratory')}
        maxLength={200}
        disabled={disabled}
        value={value.laboratory}
        error={errFor('laboratory')}
        onChange={(e) => onChange({ ...value, laboratory: e.target.value })}
      />
      <Input
        testId={`${testId}-specialty`}
        label={t('phd.field.specialty')}
        maxLength={200}
        disabled={disabled}
        value={value.specialty}
        error={errFor('specialty')}
        onChange={(e) => onChange({ ...value, specialty: e.target.value })}
      />
      <Input
        testId={`${testId}-enrollment-year`}
        label={t('phd.field.enrollmentYear')}
        type="number"
        dir="ltr"
        required
        min={1990}
        max={2100}
        disabled={disabled}
        value={value.enrollment_year}
        error={errFor('enrollment_year')}
        onChange={(e) => onChange({ ...value, enrollment_year: e.target.value })}
      />
      <Input
        testId={`${testId}-started`}
        label={t('phd.field.startedOn')}
        type="date"
        dir="ltr"
        disabled={disabled}
        value={value.started_on}
        max={showDefendedOn && value.defended_on ? value.defended_on : undefined}
        onChange={(e) => onChange({ ...value, started_on: e.target.value })}
      />
      {showDefendedOn && (
        <Input
          testId={`${testId}-defended`}
          label={t('phd.field.defendedOn')}
          type="date"
          dir="ltr"
          disabled={disabled}
          value={value.defended_on}
          min={value.started_on || undefined}
          error={errFor('dates')}
          onChange={(e) => onChange({ ...value, defended_on: e.target.value })}
        />
      )}
      <div data-testid={`${testId}-abstract-wrap`} className="sm:col-span-2">
        <Textarea
          testId={`${testId}-abstract`}
          label={t('phd.field.abstract')}
          rows={4}
          maxLength={10000}
          disabled={disabled}
          value={value.abstract_md}
          error={errFor('abstract_md')}
          onChange={(e) => onChange({ ...value, abstract_md: e.target.value })}
        />
      </div>
    </div>
  )
}

export function PhdListPage() {
  const { t } = useI18n()
  const { orgId } = listRoute.useParams()
  const { state } = listRoute.useSearch()
  const navigate = useNavigate()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const list = useInfiniteQuery(phdRecordsQuery({ state }))
  const [createOpen, setCreateOpen] = useState(false)

  const items = list.data?.pages.flatMap((p) => p.phds) ?? []
  const setSearch = (next: { state?: PhdState }) =>
    void navigate({ to: '/workspace/$orgId/phd', params: { orgId }, search: next })

  return (
    <ProfessorShell orgId={orgId} active="phd">
      <PageHeader
        testId="phd-header"
        title={t('phd.title')}
        description={t('phd.description')}
        actions={
          <Button
            testId="phd-new"
            variant="primary"
            disabled={impersonating}
            onClick={() => setCreateOpen(true)}
          >
            <Icon testId="phd-new-icon" name="plus" size={16} />
            {t('phd.new')}
          </Button>
        }
      />

      <div data-testid="phd-filters" className="mb-4 flex flex-col gap-2">
        <ChipRow testId="phd-state-filter" label={t('phd.filter.state')}>
          <FilterChip
            testId="phd-state-all"
            pressed={!state}
            onClick={() => setSearch({})}
          >
            {t('phd.filter.allStates')}
          </FilterChip>
          {PHD_STATES.map((s) => (
            <FilterChip
              key={s}
              testId={`phd-state-${s}`}
              pressed={state === s}
              onClick={() => setSearch({ state: state === s ? undefined : s })}
            >
              {t(`phd.state.${s}`)}
            </FilterChip>
          ))}
        </ChipRow>
      </div>

      {list.isPending ? (
        <SkeletonText testId="phd-loading" lines={4} />
      ) : list.isError ? (
        <FormError testId="phd-error" message={t(phdError(list.error).key)} />
      ) : items.length === 0 ? (
        <Card testId="phd-empty-card">
          <EmptyState
            testId="phd-empty"
            icon="award"
            title={t('phd.empty')}
            description={t('phd.emptyHint')}
          />
        </Card>
      ) : (
        <div data-testid="phd-list-wrap" className="flex flex-col gap-3">
          <ul data-testid="phd-list" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {items.map((p) => {
              const role: PhdRole = p.role ?? 'supervisor'
              return (
                <li key={p.id} data-testid={`phd-item-${p.id}`}>
                  <Card testId={`phd-card-${p.id}`} className="flex h-full flex-col gap-2">
                    <div data-testid={`phd-card-head-${p.id}`} className="flex items-start justify-between gap-2">
                      <Link
                        data-testid={`phd-link-${p.id}`}
                        to="/workspace/$orgId/phd/$phdId"
                        params={{ orgId, phdId: p.id }}
                        dir="auto"
                        className="font-semibold text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                      >
                        {p.title}
                      </Link>
                      <StatusPill testId={`phd-item-state-${p.id}`} tone={STATE_TONE[p.state]}>
                        {t(`phd.state.${p.state}`)}
                      </StatusPill>
                    </div>
                    <div data-testid={`phd-card-badges-${p.id}`} className="flex flex-wrap items-center gap-1.5">
                      <Badge testId={`phd-item-role-${p.id}`} tone={ROLE_TONE[role]} shape="tag">
                        {t(`phd.role.${role}`)}
                      </Badge>
                      <Badge testId={`phd-item-year-${p.id}`} tone="neutral" shape="tag">
                        {String(p.enrollment_year)}
                      </Badge>
                    </div>
                    {(p.laboratory || p.specialty) && (
                      <div data-testid={`phd-card-meta-${p.id}`} className="flex flex-wrap items-center gap-x-2 gap-y-1 text-caption text-fg-muted">
                        {p.laboratory && (
                          <span data-testid={`phd-item-lab-${p.id}`} dir="auto">
                            {p.laboratory}
                          </span>
                        )}
                        {p.specialty && (
                          <span data-testid={`phd-item-specialty-${p.id}`} dir="auto">
                            {p.specialty}
                          </span>
                        )}
                      </div>
                    )}
                    <div data-testid={`phd-item-student-${p.id}`} className="mt-auto pt-1 text-caption text-fg-muted" dir="auto">
                      {p.student.display_name}
                    </div>
                  </Card>
                </li>
              )
            })}
          </ul>
          {list.hasNextPage && (
            <Button
              testId="phd-load-more"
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

      <CreatePhdModal
        open={createOpen}
        orgId={orgId}
        onClose={() => setCreateOpen(false)}
      />
    </ProfessorShell>
  )
}

function CreatePhdModal({ open, orgId, onClose }: { open: boolean; orgId: string; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const navigate = useNavigate()
  const [form, setForm] = useState<PhdFormValues>(emptyForm)
  const [studentQuery, setStudentQuery] = useState('')
  const [selectedStudent, setSelectedStudent] = useState<PhdStudentOption | null>(null)
  const [studentRequired, setStudentRequired] = useState(false)

  const trimmedSearch = studentQuery.trim()
  const searchEnabled = open && !selectedStudent && (trimmedSearch.length === 0 || trimmedSearch.length >= PHD_QUERY_MIN)
  const studentOptions = useQuery({
    ...searchPhdStudentsQuery(studentQuery),
    enabled: searchEnabled,
  })

  const create = useMutation({
    mutationFn: (v: { form: PhdFormValues; studentId: string }) =>
      createPhdRecord(qc, {
        org_id: orgId,
        student_id: v.studentId,
        title: v.form.title,
        abstract_md: v.form.abstract_md,
        laboratory: v.form.laboratory,
        specialty: v.form.specialty,
        enrollment_year: Number(v.form.enrollment_year),
        started_on: v.form.started_on || null,
      }),
    onSuccess: (created) => {
      toast.push({ kind: 'success', message: t('phd.created') })
      setForm(emptyForm())
      setSelectedStudent(null)
      setStudentQuery('')
      setStudentRequired(false)
      onClose()
      void navigate({ to: '/workspace/$orgId/phd/$phdId', params: { orgId, phdId: created.id } })
    },
  })

  const err = create.isError ? phdError(create.error) : null
  const errText = err ? t(err.key) : undefined

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!selectedStudent) {
      setStudentRequired(true)
      return
    }
    setStudentRequired(false)
    create.mutate({ form, studentId: selectedStudent.id })
  }

  const resetAndClose = () => {
    create.reset()
    setStudentRequired(false)
    onClose()
  }

  return (
    <Modal
      testId="phd-create-modal"
      open={open}
      title={t('phd.createTitle')}
      closeLabel={t('common.close')}
      size="lg"
      onClose={resetAndClose}
    >
      <form data-testid="phd-create-form" onSubmit={submit} className="flex flex-col gap-4">
        <div data-testid="phd-create-student-wrap" className="flex flex-col gap-2">
          <span data-testid="phd-create-student-label" className="text-body-sm font-medium text-fg">
            {t('phd.field.student')} <span data-testid="phd-create-student-required-mark" className="text-danger">*</span>
          </span>
          {selectedStudent ? (
            <div
              data-testid="phd-create-student-selected"
              className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface-subtle px-3 py-2"
            >
              <div data-testid="phd-create-student-selected-info" className="min-w-0">
                <p data-testid="phd-create-student-selected-name" dir="auto" className="text-body-sm font-medium text-fg">
                  {selectedStudent.display_name}
                </p>
                <AltName name={selectedStudent.alt_name} testId="phd-create-student-selected-alt-name" className="block" />
                <p data-testid="phd-create-student-selected-meta" className="text-caption text-fg-muted">
                  {[selectedStudent.email, selectedStudent.institutional_id].filter(Boolean).join(' · ')}
                </p>
              </div>
              <Button
                testId="phd-create-student-clear"
                variant="secondary"
                size="sm"
                onClick={() => setSelectedStudent(null)}
              >
                {t('phd.student.change')}
              </Button>
            </div>
          ) : (
            <div data-testid="phd-create-student-picker" className="flex flex-col gap-2">
              <SearchField
                testId="phd-create-student-search"
                label={t('phd.student.search')}
                placeholder={t('phd.student.search')}
                variant="bordered"
                value={studentQuery}
                onChange={setStudentQuery}
              />
              {trimmedSearch.length === 1 ? (
                <p data-testid="phd-create-student-hint" className="text-caption text-fg-muted">
                  {t('phd.searchHint')}
                </p>
              ) : studentOptions.isPending ? (
                <SkeletonText testId="phd-create-student-loading" lines={2} />
              ) : studentOptions.isError ? (
                <FormError testId="phd-create-student-error" message={t(phdError(studentOptions.error).key)} />
              ) : (studentOptions.data ?? []).length === 0 ? (
                <p data-testid="phd-create-student-empty" className="text-caption text-fg-muted">
                  {t('phd.student.searchEmpty')}
                </p>
              ) : (
                <ul data-testid="phd-create-student-options" className="max-h-44 divide-y divide-divider overflow-y-auto rounded-lg border border-border">
                  {(studentOptions.data ?? []).map((o) => (
                    <li
                      key={o.id}
                      data-testid={`phd-create-student-option-${o.id}`}
                      className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
                    >
                      <div data-testid={`phd-create-student-option-info-${o.id}`} className="min-w-0">
                        <p data-testid={`phd-create-student-option-name-${o.id}`} dir="auto" className="text-body-sm font-medium text-fg">
                          {o.display_name}
                        </p>
                        <AltName name={o.alt_name} testId={`phd-create-student-option-alt-name-${o.id}`} className="block" />
                        <p data-testid={`phd-create-student-option-meta-${o.id}`} className="text-caption text-fg-muted">
                          {[o.email, o.institutional_id].filter(Boolean).join(' · ')}
                        </p>
                      </div>
                      <Button
                        testId={`phd-create-student-pick-${o.id}`}
                        variant="secondary"
                        size="sm"
                        onClick={() => {
                          setSelectedStudent(o)
                          setStudentRequired(false)
                        }}
                      >
                        {t('phd.student.select')}
                      </Button>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          )}
          {(studentRequired || err?.field === 'student_id') && (
            <FormError
              testId="phd-create-student-required"
              message={studentRequired ? t('phd.error.studentRequired') : errText!}
            />
          )}
        </div>

        <PhdFields
          testId="phd-create"
          value={form}
          onChange={setForm}
          errorField={err?.field ?? null}
          errorText={errText}
          showDefendedOn={false}
        />
        {err && err.field === null && <FormError testId="phd-create-error" message={errText!} />}
        <div data-testid="phd-create-actions" className="flex justify-end gap-2">
          <Button
            testId="phd-create-cancel"
            variant="secondary"
            onClick={resetAndClose}
          >
            {t('phd.cancel')}
          </Button>
          <Button testId="phd-create-submit" type="submit" variant="primary" loading={create.isPending}>
            {t('phd.createSubmit')}
          </Button>
        </div>
      </form>
    </Modal>
  )
}

const STAGE_TONE: Record<PhdStageStatus, BadgeTone> = {
  todo: 'neutral',
  in_progress: 'accent',
  done: 'success',
}

interface StageFormValues {
  title: string
  description_md: string
  due_on: string
  status: PhdStageStatus
}

function emptyStageForm(): StageFormValues {
  return { title: '', description_md: '', due_on: '', status: 'todo' }
}

function stageFormFromItem(s: PhdStage): StageFormValues {
  return {
    title: s.title,
    description_md: s.description_md,
    due_on: s.due_on ?? '',
    status: s.status,
  }
}

function PhdStagesCard({ phdId, readOnly }: { phdId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const tz = useTimeZone()
  const qc = useQueryClient()
  const toast = useToast()

  const list = useQuery(phdStagesQuery(phdId))
  const [createOpen, setCreateOpen] = useState(false)
  const [createForm, setCreateForm] = useState<StageFormValues>(emptyStageForm)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editForm, setEditForm] = useState<StageFormValues>(emptyStageForm)
  const [deleting, setDeleting] = useState<PhdStage | null>(null)

  const create = useMutation({
    mutationFn: (v: StageFormValues) =>
      createPhdStage(qc, phdId, {
        title: v.title,
        description_md: v.description_md,
        due_on: v.due_on ? v.due_on : null,
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.stages.created') })
      setCreateForm(emptyStageForm())
      setCreateOpen(false)
    },
  })

  const saveEdit = useMutation({
    mutationFn: ({ id, v }: { id: string; v: StageFormValues }) =>
      updatePhdStage(qc, phdId, id, {
        title: v.title,
        description_md: v.description_md,
        due_on: v.due_on ? v.due_on : null,
        status: v.status,
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.stages.saved') })
      setEditingId(null)
    },
  })

  const reorder = useMutation({
    mutationFn: (ids: string[]) => reorderPhdStages(qc, phdId, ids),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.stages.reordered') })
    },
  })

  const remove = useMutation({
    mutationFn: (id: string) => deletePhdStage(qc, phdId, id),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.stages.deleted') })
      setDeleting(null)
    },
  })

  const stages = list.data ?? []
  const atLimit = stages.length >= MAX_PHD_STAGES
  const statusOptions = PHD_STAGE_STATUSES.map((s) => ({ value: s, label: t(`phd.stages.status.${s}`) }))
  const createErr = create.isError ? phdStageError(create.error) : null
  const editErr = saveEdit.isError ? phdStageError(saveEdit.error) : null
  const zoneLabel = tz ?? 'UTC'

  const move = (index: number, delta: -1 | 1) => {
    const next = [...stages]
    const target = index + delta
    if (target < 0 || target >= next.length) return
    const item = next[index]!
    next[index] = next[target]!
    next[target] = item
    reorder.mutate(next.map((s) => s.id))
  }

  const errFor = (err: { field: PhdStageField | null; key: Parameters<typeof t>[0] } | null, field: PhdStageField) =>
    err?.field === field ? t(err.key) : undefined

  return (
    <Card testId="phd-stages-card" as="section">
      <CardHeader
        testId="phd-stages-header"
        title={t('phd.stages.title')}
        action={
          <div data-testid="phd-stages-header-actions" className="flex items-center gap-2">
            <Badge testId="phd-stages-count" tone="neutral">
              {t('phd.stages.count', { count: stages.length, max: MAX_PHD_STAGES })}
            </Badge>
            {!readOnly && !atLimit && (
              <Button
                testId="phd-stage-add-toggle"
                variant="secondary"
                size="sm"
                icon="plus"
                onClick={() => {
                  create.reset()
                  setCreateOpen((o) => !o)
                }}
              >
                {t('phd.stages.add')}
              </Button>
            )}
          </div>
        }
        className="mb-4"
      />

      {!readOnly && atLimit && (
        <p data-testid="phd-stages-limit" className="mb-3 text-body-sm text-fg-muted">
          {t('phd.stages.limitReached')}
        </p>
      )}

      {createOpen && !readOnly && (
        <form
          data-testid="phd-stage-create-form"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate(createForm)
          }}
          className="mb-4 flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4"
        >
          <div data-testid="phd-stage-create-fields" className="grid gap-3 sm:grid-cols-2">
            <Input
              testId="phd-stage-create-title"
              label={t('phd.stages.field.title')}
              required
              maxLength={200}
              value={createForm.title}
              error={errFor(createErr, 'title')}
              onChange={(e) => setCreateForm({ ...createForm, title: e.target.value })}
            />
            <Input
              testId="phd-stage-create-due"
              type="date"
              dir="ltr"
              label={t('phd.stages.field.dueOn', { zone: zoneLabel })}
              hint={t('phd.stages.field.dueOnHint')}
              value={createForm.due_on}
              error={errFor(createErr, 'due_on')}
              onChange={(e) => setCreateForm({ ...createForm, due_on: e.target.value })}
            />
            <div data-testid="phd-stage-create-description-wrap" className="sm:col-span-2">
              <Textarea
                testId="phd-stage-create-description"
                label={t('phd.stages.field.description')}
                rows={3}
                maxLength={10000}
                value={createForm.description_md}
                error={errFor(createErr, 'description_md')}
                onChange={(e) => setCreateForm({ ...createForm, description_md: e.target.value })}
              />
            </div>
          </div>
          {createErr && createErr.field === null && (
            <FormError testId="phd-stage-create-error" message={t(createErr.key)} />
          )}
          <div data-testid="phd-stage-create-actions" className="flex justify-end gap-2">
            <Button
              testId="phd-stage-create-cancel"
              variant="secondary"
              size="sm"
              onClick={() => {
                create.reset()
                setCreateOpen(false)
              }}
            >
              {t('phd.stages.cancel')}
            </Button>
            <Button testId="phd-stage-create-submit" type="submit" variant="primary" size="sm" loading={create.isPending}>
              {t('phd.stages.create')}
            </Button>
          </div>
        </form>
      )}

      {reorder.isError && (
        <div data-testid="phd-stages-reorder-error-wrap" className="mb-3">
          <FormError testId="phd-stages-reorder-error" message={t(phdStageError(reorder.error).key)} />
        </div>
      )}

      {list.isPending ? (
        <SkeletonText testId="phd-stages-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="phd-stages-error" message={t(phdStageError(list.error).key)} />
      ) : stages.length === 0 ? (
        <div data-testid="phd-stages-empty" className="text-body-sm text-fg-muted">
          <p data-testid="phd-stages-empty-title">{t('phd.stages.empty')}</p>
          <p data-testid="phd-stages-empty-hint" className="mt-1 text-caption">
            {t('phd.stages.emptyHint')}
          </p>
        </div>
      ) : (
        <ul data-testid="phd-stages-list" className="divide-y divide-divider">
          {stages.map((s, idx) => {
            const isEditing = editingId === s.id && !readOnly
            const overdue = isPhdStageOverdue(s, tz)
            return (
              <li key={s.id} data-testid={`phd-stage-${s.id}`} className="py-3 first:pt-0 last:pb-0">
                {isEditing ? (
                  <form
                    data-testid={`phd-stage-edit-form-${s.id}`}
                    onSubmit={(e) => {
                      e.preventDefault()
                      saveEdit.mutate({ id: s.id, v: editForm })
                    }}
                    className="flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4"
                  >
                    <div data-testid={`phd-stage-edit-fields-${s.id}`} className="grid gap-3 sm:grid-cols-2">
                      <Input
                        testId={`phd-stage-edit-title-${s.id}`}
                        label={t('phd.stages.field.title')}
                        required
                        maxLength={200}
                        value={editForm.title}
                        error={errFor(editErr, 'title')}
                        onChange={(e) => setEditForm({ ...editForm, title: e.target.value })}
                      />
                      <Select
                        testId={`phd-stage-edit-status-${s.id}`}
                        label={t('phd.stages.field.status')}
                        value={editForm.status}
                        options={statusOptions}
                        error={errFor(editErr, 'status')}
                        onChange={(e) => setEditForm({ ...editForm, status: e.target.value as PhdStageStatus })}
                      />
                      <div data-testid={`phd-stage-edit-due-wrap-${s.id}`} className="sm:col-span-2">
                        <Input
                          testId={`phd-stage-edit-due-${s.id}`}
                          type="date"
                          dir="ltr"
                          label={t('phd.stages.field.dueOn', { zone: zoneLabel })}
                          hint={t('phd.stages.field.dueOnHint')}
                          value={editForm.due_on}
                          error={errFor(editErr, 'due_on')}
                          onChange={(e) => setEditForm({ ...editForm, due_on: e.target.value })}
                        />
                      </div>
                      <div data-testid={`phd-stage-edit-description-wrap-${s.id}`} className="sm:col-span-2">
                        <Textarea
                          testId={`phd-stage-edit-description-${s.id}`}
                          label={t('phd.stages.field.description')}
                          rows={3}
                          maxLength={10000}
                          value={editForm.description_md}
                          error={errFor(editErr, 'description_md')}
                          onChange={(e) => setEditForm({ ...editForm, description_md: e.target.value })}
                        />
                      </div>
                    </div>
                    {editErr && editErr.field === null && (
                      <FormError testId={`phd-stage-edit-error-${s.id}`} message={t(editErr.key)} />
                    )}
                    <div data-testid={`phd-stage-edit-actions-${s.id}`} className="flex justify-end gap-2">
                      <Button
                        testId={`phd-stage-edit-cancel-${s.id}`}
                        variant="secondary"
                        size="sm"
                        onClick={() => {
                          saveEdit.reset()
                          setEditingId(null)
                        }}
                      >
                        {t('phd.stages.cancel')}
                      </Button>
                      <Button
                        testId={`phd-stage-edit-save-${s.id}`}
                        type="submit"
                        variant="primary"
                        size="sm"
                        loading={saveEdit.isPending}
                      >
                        {t('phd.stages.save')}
                      </Button>
                    </div>
                  </form>
                ) : (
                  <div data-testid={`phd-stage-row-${s.id}`} className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
                    <div data-testid={`phd-stage-info-${s.id}`} className="min-w-0 flex-1 space-y-1">
                      <div data-testid={`phd-stage-head-${s.id}`} className="flex flex-wrap items-center gap-2">
                        <span data-testid={`phd-stage-title-${s.id}`} dir="auto" className="font-medium text-fg">
                          {s.title}
                        </span>
                        <StatusPill testId={`phd-stage-status-${s.id}`} tone={STAGE_TONE[s.status]}>
                          {t(`phd.stages.status.${s.status}`)}
                        </StatusPill>
                        {overdue && (
                          <Badge testId={`phd-stage-overdue-${s.id}`} tone="danger" shape="tag">
                            {t('phd.stages.overdue')}
                          </Badge>
                        )}
                      </div>
                      {s.due_on && (
                        <p data-testid={`phd-stage-due-${s.id}`} className="text-caption tabular-nums text-fg-muted">
                          {t('phd.stages.dueOn', { date: fmt.date(s.due_on, 'medium') })}
                        </p>
                      )}
                      {s.description_md && (
                        <p data-testid={`phd-stage-description-${s.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                          {s.description_md}
                        </p>
                      )}
                    </div>
                    {!readOnly && (
                      <div data-testid={`phd-stage-actions-${s.id}`} className="flex shrink-0 flex-wrap items-center gap-1.5">
                        <Button
                          testId={`phd-stage-up-${s.id}`}
                          variant="secondary"
                          size="sm"
                          disabled={idx === 0 || reorder.isPending}
                          aria-label={t('phd.stages.moveUp')}
                          onClick={() => move(idx, -1)}
                        >
                          {t('phd.stages.moveUp')}
                        </Button>
                        <Button
                          testId={`phd-stage-down-${s.id}`}
                          variant="secondary"
                          size="sm"
                          disabled={idx === stages.length - 1 || reorder.isPending}
                          aria-label={t('phd.stages.moveDown')}
                          onClick={() => move(idx, 1)}
                        >
                          {t('phd.stages.moveDown')}
                        </Button>
                        <Button
                          testId={`phd-stage-edit-${s.id}`}
                          variant="secondary"
                          size="sm"
                          onClick={() => {
                            saveEdit.reset()
                            setEditForm(stageFormFromItem(s))
                            setEditingId(s.id)
                          }}
                        >
                          {t('phd.stages.edit')}
                        </Button>
                        <Button
                          testId={`phd-stage-delete-${s.id}`}
                          variant="danger"
                          size="sm"
                          onClick={() => {
                            remove.reset()
                            setDeleting(s)
                          }}
                        >
                          {t('phd.stages.delete')}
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
        testId="phd-stage-delete-modal"
        open={deleting !== null}
        title={t('phd.stages.deleteConfirmTitle')}
        body={t('phd.stages.deleteConfirmBody')}
        confirmLabel={t('phd.stages.deleteConfirmSubmit')}
        pending={remove.isPending}
        error={remove.isError ? t(phdStageError(remove.error).key) : undefined}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting.id)
        }}
        onClose={() => {
          remove.reset()
          setDeleting(null)
        }}
      />
    </Card>
  )
}

function PhdCommentsCard({ phdId, canComment }: { phdId: string; canComment: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [body, setBody] = useState('')

  const list = useInfiniteQuery(phdCommentsQuery(phdId))
  const post = useMutation({
    mutationFn: (text: string) => postPhdComment(qc, phdId, { body_md: text, target_kind: 'record' }),
    onSuccess: () => {
      setBody('')
      toast.push({ kind: 'success', message: t('phd.comments.posted') })
    },
  })

  const comments = list.data?.pages.flatMap((pg) => pg.comments) ?? []
  const postErr = post.isError ? phdCommentError(post.error) : null

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!body.trim()) return
    post.mutate(body)
  }

  return (
    <Card testId="phd-comments-card" as="section">
      <CardHeader testId="phd-comments-header" title={t('phd.comments.title')} className="mb-4" />

      {canComment && (
        <form data-testid="phd-comments-form" onSubmit={submit} className="mb-4 flex flex-col gap-3">
          <Textarea
            testId="phd-comments-input"
            label={t('phd.comments.label')}
            placeholder={t('phd.comments.placeholder')}
            rows={3}
            maxLength={10000}
            value={body}
            error={postErr ? t(postErr.key) : undefined}
            onChange={(e) => setBody(e.target.value)}
          />
          <div data-testid="phd-comments-actions" className="flex justify-end">
            <Button
              testId="phd-comments-submit"
              type="submit"
              variant="primary"
              size="sm"
              disabled={!body.trim()}
              loading={post.isPending}
            >
              {t('phd.comments.submit')}
            </Button>
          </div>
        </form>
      )}

      {list.isPending ? (
        <SkeletonText testId="phd-comments-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="phd-comments-error" message={t(phdCommentError(list.error).key)} />
      ) : comments.length === 0 ? (
        <p data-testid="phd-comments-empty" className="text-body-sm text-fg-muted">
          {t('phd.comments.empty')}
        </p>
      ) : (
        <div data-testid="phd-comments-list-wrap" className="flex flex-col gap-3">
          <ul data-testid="phd-comments-list" className="divide-y divide-divider">
            {comments.map((c) => (
              <li key={c.id} data-testid={`phd-comment-${c.id}`} className="py-3 first:pt-0 last:pb-0">
                <div data-testid={`phd-comment-head-${c.id}`} className="mb-1 flex flex-wrap items-center justify-between gap-2">
                  <div data-testid={`phd-comment-author-wrap-${c.id}`} className="flex flex-wrap items-center gap-2">
                    <span data-testid={`phd-comment-author-${c.id}`} dir="auto" className="text-body-sm font-medium text-fg">
                      {c.author_name}
                    </span>
                    <Badge testId={`phd-comment-kind-${c.id}`} tone={c.author_kind === 'student' ? 'neutral' : 'accent'} shape="tag">
                      {t(c.author_kind === 'student' ? 'phd.comments.authorStudent' : 'phd.comments.authorProfessor')}
                    </Badge>
                  </div>
                  <span data-testid={`phd-comment-time-${c.id}`} className="text-caption tabular-nums text-fg-muted">
                    {fmt.dateTime(c.created_at)}
                  </span>
                </div>
                <p data-testid={`phd-comment-body-${c.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg">
                  {c.body_md}
                </p>
              </li>
            ))}
          </ul>
          {list.hasNextPage && (
            <Button
              testId="phd-comments-load-more"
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
    </Card>
  )
}

export function PhdDetailPage() {
  const { t } = useI18n()
  const { orgId, phdId } = detailRoute.useParams()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const toast = useToast()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)

  const record = useQuery(phdRecordQuery(phdId))
  const [draft, setDraft] = useState<{ key: string; values: PhdFormValues } | null>(null)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [profQuery, setProfQuery] = useState('')

  const save = useMutation({
    mutationFn: (v: PhdFormValues) =>
      updatePhdRecord(qc, phdId, {
        title: v.title,
        laboratory: v.laboratory,
        specialty: v.specialty,
        enrollment_year: Number(v.enrollment_year),
        started_on: v.started_on || null,
        defended_on: v.defended_on || null,
        abstract_md: v.abstract_md,
      }),
    onSuccess: (updated) => {
      setDraft({ key: `${updated.id}:${updated.updated_at}`, values: formFromPhd(updated) })
      toast.push({ kind: 'success', message: t('phd.saved') })
    },
  })

  const setState = useMutation({
    mutationFn: (state: PhdState) => updatePhdRecord(qc, phdId, { state }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.saved') })
    },
  })

  const remove = useMutation({
    mutationFn: () => deletePhdRecord(qc, phdId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.deleted') })
      setDeleteOpen(false)
      void navigate({ to: '/workspace/$orgId/phd', params: { orgId }, search: {} })
    },
  })

  const linkProf = useMutation({
    mutationFn: (professorId: string) => addPhdCosupervisor(qc, phdId, professorId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.cosupervisors.linked') })
    },
  })

  const unlinkProf = useMutation({
    mutationFn: (professorId: string) => removePhdCosupervisor(qc, phdId, professorId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.cosupervisors.unlinked') })
    },
  })

  const p = record.data
  const draftKey = p ? `${p.id}:${p.updated_at}` : ''
  const form = p ? (draft?.key === draftKey ? draft.values : formFromPhd(p)) : null
  const role: PhdRole = p?.role ?? 'supervisor'
  const isCosupervisor = role === 'cosupervisor'
  const isArchived = p?.state === 'archived'
  // The server sends read_only for every co-supervisor (no edits); the record
  // itself locks a co-supervisor's comments only once archived (docs/specs/phd.md
  // "Access and read-only rules": view + comment).
  const isRecordReadOnly = Boolean(impersonating || (isCosupervisor ? isArchived : p?.read_only))
  const canEdit = Boolean(p && !isCosupervisor && !isRecordReadOnly)
  const canUnarchive = Boolean(p && !isCosupervisor && isArchived && !impersonating)
  const canComment = Boolean(p && !isRecordReadOnly)

  const trimmedSearch = profQuery.trim()
  const searchEnabled = Boolean(
    p &&
      canEdit &&
      p.cosupervisors.length < MAX_PHD_COSUPERVISORS &&
      (trimmedSearch.length === 0 || trimmedSearch.length >= PHD_QUERY_MIN),
  )
  const profOptions = useQuery({
    ...searchPhdProfessorsQuery(profQuery),
    enabled: searchEnabled,
  })

  const saveErr = save.isError ? phdError(save.error) : null
  const stateErr = setState.isError ? phdError(setState.error) : null
  const cosupErr = linkProf.isError
    ? phdError(linkProf.error)
    : unlinkProf.isError
      ? phdError(unlinkProf.error)
      : null

  const excludedProfIds = new Set([p?.supervisor_id ?? '', ...(p?.cosupervisors ?? []).map((c) => c.professor_id)])
  const availableProfs = (profOptions.data ?? []).filter((o) => !excludedProfIds.has(o.id))

  return (
    <ProfessorShell orgId={orgId} active="phd">
      <div data-testid="phd-back-wrap" className="mb-3">
        <BackLink testId="phd-back" to="/workspace/$orgId/phd" params={{ orgId }}>
          {t('phd.backToList')}
        </BackLink>
      </div>

      {record.isPending ? (
        <SkeletonText testId="phd-detail-loading" lines={6} />
      ) : record.isError || !p ? (
        <FormError testId="phd-detail-error" message={t(phdError(record.error).key)} />
      ) : (
        <div data-testid="phd-detail-content" className="flex flex-col gap-4">
          <PageHeader
            testId="phd-detail-header"
            title={p.title}
            titleAside={
              <>
                <Badge testId="phd-role-badge" tone={ROLE_TONE[role]} shape="tag">
                  {t(`phd.role.${role}`)}
                </Badge>
                <StatusPill testId="phd-state-badge" tone={STATE_TONE[p.state]}>
                  {t(`phd.state.${p.state}`)}
                </StatusPill>
              </>
            }
            actions={
              !isCosupervisor && (
                <>
                  {p.state === 'active' && (
                    <>
                      <Button
                        testId="phd-defend"
                        variant="secondary"
                        size="sm"
                        disabled={isRecordReadOnly}
                        loading={setState.isPending}
                        onClick={() => setState.mutate('defended')}
                      >
                        {t('phd.action.defend')}
                      </Button>
                      <Button
                        testId="phd-suspend"
                        variant="secondary"
                        size="sm"
                        disabled={isRecordReadOnly}
                        loading={setState.isPending}
                        onClick={() => setState.mutate('suspended')}
                      >
                        {t('phd.action.suspend')}
                      </Button>
                      <Button
                        testId="phd-archive"
                        variant="secondary"
                        size="sm"
                        disabled={isRecordReadOnly}
                        loading={setState.isPending}
                        onClick={() => setState.mutate('archived')}
                      >
                        {t('phd.action.archive')}
                      </Button>
                    </>
                  )}
                  {(p.state === 'defended' || p.state === 'suspended') && (
                    <>
                      <Button
                        testId="phd-activate"
                        variant="secondary"
                        size="sm"
                        disabled={isRecordReadOnly}
                        loading={setState.isPending}
                        onClick={() => setState.mutate('active')}
                      >
                        {t('phd.action.activate')}
                      </Button>
                      <Button
                        testId="phd-archive"
                        variant="secondary"
                        size="sm"
                        disabled={isRecordReadOnly}
                        loading={setState.isPending}
                        onClick={() => setState.mutate('archived')}
                      >
                        {t('phd.action.archive')}
                      </Button>
                    </>
                  )}
                  {p.state === 'archived' && (
                    <Button
                      testId="phd-unarchive"
                      variant="secondary"
                      size="sm"
                      disabled={!canUnarchive}
                      loading={setState.isPending}
                      onClick={() => setState.mutate('active')}
                    >
                      {t('phd.action.unarchive')}
                    </Button>
                  )}
                  {!isArchived && (
                    <Button
                      testId="phd-delete"
                      variant="danger"
                      size="sm"
                      disabled={isRecordReadOnly}
                      onClick={() => setDeleteOpen(true)}
                    >
                      {t('phd.action.delete')}
                    </Button>
                  )}
                </>
              )
            }
          />

          {stateErr && <FormError testId="phd-state-error" message={t(stateErr.key)} />}

          {isRecordReadOnly ? (
            <InfoBanner testId="phd-readonly-banner" tone="warning" live="none">
              {isArchived ? t('phd.readOnlyArchived') : t('phd.readOnlyBanner')}
            </InfoBanner>
          ) : isCosupervisor ? (
            <InfoBanner testId="phd-cosupervisor-banner" tone="info" live="none">
              {t('phd.readOnlyCosupervisor')}
            </InfoBanner>
          ) : null}

          <Card testId="phd-edit-card" as="section">
            <CardHeader testId="phd-edit-header" title={t('phd.overview')} className="mb-4" />
            <dl data-testid="phd-people-summary" className="mb-4 grid gap-3 border-b border-divider pb-4 text-body-sm sm:grid-cols-2">
              <div data-testid="phd-student-row">
                <dt data-testid="phd-student-label" className="text-caption text-fg-muted">
                  {t('phd.field.student')}
                </dt>
                <dd data-testid="phd-student-name" dir="auto" className="font-medium text-fg">
                  {p.student.display_name}
                </dd>
                {(p.student.email || p.student.institutional_id) && (
                  <dd data-testid="phd-student-meta" className="text-caption text-fg-muted">
                    {[p.student.email, p.student.institutional_id].filter(Boolean).join(' · ')}
                  </dd>
                )}
              </div>
              <div data-testid="phd-supervisor-row">
                <dt data-testid="phd-supervisor-label" className="text-caption text-fg-muted">
                  {t('phd.field.supervisor')}
                </dt>
                <dd data-testid="phd-supervisor-name" dir="auto" className="font-medium text-fg">
                  {p.supervisor_name}
                </dd>
              </div>
            </dl>
            {form && (
              <form
                data-testid="phd-edit-form"
                onSubmit={(e) => {
                  e.preventDefault()
                  save.mutate(form)
                }}
                className="flex flex-col gap-4"
              >
                <PhdFields
                  testId="phd-edit"
                  value={form}
                  onChange={(next) => setDraft({ key: draftKey, values: next })}
                  disabled={!canEdit}
                  errorField={saveErr?.field ?? null}
                  errorText={saveErr ? t(saveErr.key) : undefined}
                  showDefendedOn={true}
                />
                {saveErr && saveErr.field === null && (
                  <FormError testId="phd-edit-error" message={t(saveErr.key)} />
                )}
                <div data-testid="phd-edit-actions" className="flex justify-end">
                  <Button
                    testId="phd-save"
                    type="submit"
                    variant="primary"
                    disabled={!canEdit}
                    loading={save.isPending}
                  >
                    {t('phd.save')}
                  </Button>
                </div>
              </form>
            )}
          </Card>

          <Card testId="phd-cosupervisors-card" as="section">
            <CardHeader
              testId="phd-cosupervisors-header"
              title={t('phd.cosupervisors.title')}
              action={
                <Badge testId="phd-cosupervisors-count" tone="neutral">
                  {t('phd.cosupervisors.count', { count: p.cosupervisors.length, max: MAX_PHD_COSUPERVISORS })}
                </Badge>
              }
              className="mb-4"
            />

            {cosupErr && <FormError testId="phd-cosupervisors-error" message={t(cosupErr.key)} />}

            {p.cosupervisors.length === 0 ? (
              <p data-testid="phd-cosupervisors-empty" className="text-body-sm text-fg-muted">
                {t('phd.cosupervisors.empty')}
              </p>
            ) : (
              <ul data-testid="phd-cosupervisors-list" className="divide-y divide-divider">
                {p.cosupervisors.map((c) => (
                  <li
                    key={c.professor_id}
                    data-testid={`phd-cosupervisor-${c.professor_id}`}
                    className="flex flex-wrap items-center justify-between gap-2 py-2.5 first:pt-0 last:pb-0"
                  >
                    <div data-testid={`phd-cosupervisor-info-${c.professor_id}`} className="min-w-0">
                      <p data-testid={`phd-cosupervisor-name-${c.professor_id}`} dir="auto" className="font-medium text-fg">
                        {c.display_name}
                      </p>
                      {c.email && (
                        <p data-testid={`phd-cosupervisor-email-${c.professor_id}`} className="text-caption text-fg-muted">
                          {c.email}
                        </p>
                      )}
                    </div>
                    {canEdit && (
                      <Button
                        testId={`phd-cosupervisor-unlink-${c.professor_id}`}
                        variant="secondary"
                        size="sm"
                        loading={unlinkProf.isPending}
                        onClick={() => unlinkProf.mutate(c.professor_id)}
                      >
                        {t('phd.cosupervisors.unlink')}
                      </Button>
                    )}
                  </li>
                ))}
              </ul>
            )}

            {canEdit && (
              <div data-testid="phd-cosupervisor-add" className="mt-4 border-t border-divider pt-4">
                {p.cosupervisors.length >= MAX_PHD_COSUPERVISORS ? (
                  <p data-testid="phd-cosupervisors-limit" className="text-body-sm text-fg-muted">
                    {t('phd.cosupervisors.limitReached')}
                  </p>
                ) : (
                  <div data-testid="phd-cosupervisor-search-wrap" className="flex flex-col gap-3">
                    <SearchField
                      testId="phd-cosupervisor-search"
                      label={t('phd.cosupervisors.search')}
                      placeholder={t('phd.cosupervisors.search')}
                      variant="bordered"
                      value={profQuery}
                      onChange={setProfQuery}
                    />
                    {trimmedSearch.length === 1 ? (
                      <p data-testid="phd-cosupervisor-search-hint" className="text-caption text-fg-muted">
                        {t('phd.searchHint')}
                      </p>
                    ) : profOptions.isPending ? (
                      <SkeletonText testId="phd-cosupervisor-search-loading" lines={2} />
                    ) : profOptions.isError ? (
                      <FormError testId="phd-cosupervisor-search-error" message={t(phdError(profOptions.error).key)} />
                    ) : availableProfs.length === 0 ? (
                      <p data-testid="phd-cosupervisor-search-empty" className="text-caption text-fg-muted">
                        {t('phd.cosupervisors.searchEmpty')}
                      </p>
                    ) : (
                      <ul data-testid="phd-cosupervisor-options" className="divide-y divide-divider rounded-lg border border-border">
                        {availableProfs.map((o) => (
                          <li
                            key={o.id}
                            data-testid={`phd-cosupervisor-option-${o.id}`}
                            className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
                          >
                            <div data-testid={`phd-cosupervisor-option-info-${o.id}`} className="min-w-0">
                              <p data-testid={`phd-cosupervisor-option-name-${o.id}`} dir="auto" className="text-body-sm font-medium text-fg">
                                {o.display_name}
                              </p>
                              <AltName name={o.alt_name} testId={`phd-cosupervisor-option-alt-name-${o.id}`} className="block" />
                              <p data-testid={`phd-cosupervisor-option-email-${o.id}`} className="text-caption text-fg-muted">
                                {o.email}
                              </p>
                            </div>
                            <Button
                              testId={`phd-cosupervisor-link-${o.id}`}
                              variant="secondary"
                              size="sm"
                              loading={linkProf.isPending}
                              onClick={() => linkProf.mutate(o.id)}
                            >
                              {t('phd.cosupervisors.link')}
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

          <PhdStagesCard phdId={p.id} readOnly={!canEdit} />

          <PhdReportsCard phdId={p.id} readOnly={!canEdit} />

          <PhdDeliverablesCard side="supervisor" phdId={p.id} readOnly={!canEdit} />

          <PhdCommentsCard phdId={p.id} canComment={canComment} />

          <PhdTimelineCard side="supervisor" phdId={p.id} />

          <ConfirmModal
            testId="phd-delete-modal"
            open={deleteOpen}
            title={t('phd.deleteConfirmTitle')}
            body={t('phd.deleteConfirmBody')}
            confirmLabel={t('phd.deleteConfirmSubmit')}
            pending={remove.isPending}
            error={remove.isError ? t(phdError(remove.error).key) : undefined}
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
