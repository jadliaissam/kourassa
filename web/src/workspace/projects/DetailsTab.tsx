// The professor's details tab: the project's information (read, then "Edit"),
// its students, and its state: complete, reactivate, archive, delete.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { ConfirmModal, FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { Button } from '../../ui/Button'
import { Card, CardHeader } from '../../ui/Card'
import { MenuItem } from '../../ui/Menu'
import { useToast } from '../../ui/toast-context'
import {
  deleteProject,
  linkProjectStudent,
  MAX_PROJECT_STUDENTS,
  projectError,
  unlinkProjectStudent,
  updateProject,
  type LinkedStudent,
  type Project,
  type ProjectState,
} from '../projects-api'
import { MarkdownText } from './MarkdownText'
import { formFromProject, patchFromForm, type ProjectFormValues } from './project-form'
import { ProjectDates } from './ProjectDates'
import { ProjectFields } from './ProjectFields'
import { RowMenu } from './RowMenu'
import { StudentPicker } from './StudentPicker'

interface Props {
  orgId: string
  project: Project
  readOnly: boolean
  impersonating: boolean
}

export function DetailsTab(props: Props) {
  return (
    <div data-testid="project-details" className="flex flex-col gap-4">
      <InformationCard project={props.project} readOnly={props.readOnly} />
      <StudentsCard project={props.project} readOnly={props.readOnly} />
      <StateCard {...props} />
    </div>
  )
}

function InformationCard({ project: p, readOnly }: { project: Project; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  // The values being edited; null while the card is read. They stay until saved or cancelled.
  const [draft, setDraft] = useState<ProjectFormValues | null>(null)

  const save = useMutation({
    mutationFn: (v: ProjectFormValues) => updateProject(qc, p.id, patchFromForm(v)),
    onSuccess: () => {
      setDraft(null)
      toast.push({ kind: 'success', message: t('projects.saved') })
    },
  })
  const saveErr = save.isError ? projectError(save.error) : null
  const editing = draft !== null && !readOnly

  const rows: { id: string; label: string; value: ReactNode }[] = [
    { id: 'kind', label: t('projects.field.kind'), value: t(`projects.kind.${p.kind}`) },
    { id: 'semester', label: t('projects.field.semester'), value: p.semester_label },
    { id: 'company', label: t('projects.field.company'), value: p.company_name },
    { id: 'external-supervisor', label: t('projects.field.externalSupervisor'), value: p.external_supervisor },
    {
      id: 'dates',
      label: t('projects.field.dates'),
      value: (p.starts_on || p.ends_on) && <ProjectDates testId="project-details-dates-text" startsOn={p.starts_on} endsOn={p.ends_on} />,
    },
  ]

  return (
    <Card testId="project-edit-card" as="section">
      <CardHeader
        testId="project-edit-header"
        title={t('projects.overview')}
        action={
          !editing &&
          !readOnly && (
            <Button
              testId="project-edit-open"
              variant="secondary"
              size="sm"
              icon="pencil"
              onClick={() => {
                save.reset()
                setDraft(formFromProject(p))
              }}
            >
              {t('projects.edit')}
            </Button>
          )
        }
        className="mb-4"
      />
      {editing ? (
        <form
          data-testid="project-edit-form"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate(draft)
          }}
          className="flex flex-col gap-4"
        >
          <ProjectFields
            testId="project-edit"
            value={draft}
            onChange={setDraft}
            errorField={saveErr?.field ?? null}
            errorText={saveErr ? t(saveErr.key) : undefined}
            showSemesters={true}
          />
          {saveErr && saveErr.field === null && <FormError testId="project-edit-error" message={t(saveErr.key)} />}
          <div data-testid="project-edit-actions" className="flex justify-end gap-2">
            <Button
              testId="project-edit-cancel"
              variant="secondary"
              onClick={() => {
                save.reset()
                setDraft(null)
              }}
            >
              {t('projects.cancel')}
            </Button>
            <Button testId="project-save" type="submit" variant="primary" loading={save.isPending}>
              {t('projects.save')}
            </Button>
          </div>
        </form>
      ) : (
        <div data-testid="project-details-view" className="flex flex-col gap-4">
          <dl data-testid="project-details-list" className="grid gap-3 sm:grid-cols-2">
            {rows
              .filter((row) => row.value)
              .map((row) => (
                <div key={row.id} data-testid={`project-details-${row.id}`} className="min-w-0">
                  <dt data-testid={`project-details-${row.id}-label`} className="text-caption font-medium text-fg-muted">
                    {row.label}
                  </dt>
                  <dd data-testid={`project-details-${row.id}-value`} dir="auto" className="break-words text-body-sm text-fg">
                    {row.value}
                  </dd>
                </div>
              ))}
          </dl>
          <div data-testid="project-details-description" className="space-y-1">
            <p data-testid="project-details-description-label" className="text-caption font-medium text-fg-muted">
              {t('projects.field.description')}
            </p>
            {p.description_md ? (
              <MarkdownText testId="project-details-description-text" source={p.description_md} />
            ) : (
              <p data-testid="project-details-description-empty" className="text-body-sm text-fg-muted">
                {t('projects.noDescription')}
              </p>
            )}
          </div>
        </div>
      )}
    </Card>
  )
}

function StudentsCard({ project: p, readOnly }: { project: Project; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [unlinking, setUnlinking] = useState<LinkedStudent | null>(null)

  const linkStudent = useMutation({
    mutationFn: (accountId: string) => linkProjectStudent(qc, p.id, accountId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.students.linked') })
    },
  })

  const unlinkStudent = useMutation({
    mutationFn: (studentId: string) => unlinkProjectStudent(qc, p.id, studentId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.students.unlinked') })
      setUnlinking(null)
    },
  })

  const studentErr = linkStudent.isError ? projectError(linkStudent.error) : null
  const linkedIds = new Set(p.students.map((s) => s.account_id))

  return (
    <Card testId="project-students-card" as="section">
      <CardHeader testId="project-students-header" title={t('projects.students.title')} className="mb-4" />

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
              {!readOnly && (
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

      {!readOnly && (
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
    </Card>
  )
}

function StateCard({ orgId, project: p, readOnly, impersonating }: Props) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const navigate = useNavigate()
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [archiveOpen, setArchiveOpen] = useState(false)

  const setState = useMutation({
    mutationFn: (nextState: ProjectState) => updateProject(qc, p.id, { state: nextState }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.saved') })
    },
  })

  const archive = useMutation({
    mutationFn: () => updateProject(qc, p.id, { state: 'archived' }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.saved') })
      setArchiveOpen(false)
    },
  })

  const remove = useMutation({
    mutationFn: () => deleteProject(qc, p.id),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.deleted') })
      setDeleteOpen(false)
      void navigate({ to: '/workspace/$orgId/projects', params: { orgId }, search: {} })
    },
  })

  const stateErr = setState.isError ? projectError(setState.error) : null
  const isArchived = p.state === 'archived'
  const archiveButton = (
    <Button
      testId="project-archive"
      variant="secondary"
      size="sm"
      disabled={readOnly}
      onClick={() => {
        archive.reset()
        setState.reset()
        setArchiveOpen(true)
      }}
    >
      {t('projects.action.archive')}
    </Button>
  )

  return (
    <Card testId="project-state-card" as="section">
      <CardHeader testId="project-state-header" title={t('projects.field.state')} className="mb-3" />
      {stateErr && (
        <div data-testid="project-state-error-wrap" className="mb-3">
          <FormError testId="project-state-error" message={t(stateErr.key)} />
        </div>
      )}
      <div data-testid="project-state-actions" className="flex flex-wrap items-center gap-2">
        {p.state === 'active' && (
          <>
            <Button
              testId="project-complete"
              variant="secondary"
              size="sm"
              disabled={readOnly}
              loading={setState.isPending}
              onClick={() => setState.mutate('completed')}
            >
              {t('projects.action.complete')}
            </Button>
            {archiveButton}
          </>
        )}
        {p.state === 'completed' && (
          <>
            <Button
              testId="project-activate"
              variant="secondary"
              size="sm"
              disabled={readOnly}
              loading={setState.isPending}
              onClick={() => setState.mutate('active')}
            >
              {t('projects.action.activate')}
            </Button>
            {archiveButton}
          </>
        )}
        {isArchived && (
          <Button
            testId="project-unarchive"
            variant="secondary"
            size="sm"
            disabled={impersonating}
            loading={setState.isPending}
            onClick={() => setState.mutate('active')}
          >
            {t('projects.action.unarchive')}
          </Button>
        )}
        {/* Delete stays out of the action row. */}
        {!isArchived && !readOnly && (
          <span data-testid="project-more-wrap" className="ms-auto">
            <RowMenu testId="project-more" label={t('projects.action.more')}>
              {(close) => (
                <MenuItem close={close} testId="project-delete" icon="trash" tone="danger" onSelect={() => setDeleteOpen(true)}>
                  {t('projects.action.delete')}
                </MenuItem>
              )}
            </RowMenu>
          </span>
        )}
      </div>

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
    </Card>
  )
}
