// The professor's plan tab: compact milestone rows, the status changed in
// place, the other actions in each row's menu.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmModal, FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { useFormat, useTimeZone } from '../../i18n/time-zone'
import { Badge, StatusPill } from '../../ui/Badge'
import { Button } from '../../ui/Button'
import { Card, CardHeader } from '../../ui/Card'
import { MenuItem } from '../../ui/Menu'
import { Select } from '../../ui/Select'
import { SkeletonText } from '../../ui/Skeleton'
import { useToast } from '../../ui/toast-context'
import {
  createProjectMilestone,
  deleteProjectMilestone,
  MAX_PROJECT_MILESTONES,
  MILESTONE_STATUSES,
  milestoneError,
  projectMilestonesQuery,
  reorderProjectMilestones,
  updateProjectMilestone,
  type MilestoneStatus,
  type ProjectMilestone,
} from '../projects-api'
import { ExpandButton } from './ExpandButton'
import { MarkdownText } from './MarkdownText'
import { emptyMilestoneForm, milestoneFormFromItem, type MilestoneFormValues } from './milestone-form'
import { MilestoneForm } from './MilestoneForm'
import { RowMenu } from './RowMenu'
import { isMilestoneOverdue, MILESTONE_TONE } from './tones'

export function PlanTab({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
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
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})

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

  const setStatus = useMutation({
    mutationFn: ({ id, status }: { id: string; status: MilestoneStatus }) => updateProjectMilestone(qc, projectId, id, { status }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.milestones.statusSaved') })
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

  const move = (index: number, delta: -1 | 1) => {
    if (reorder.isPending) return
    const next = [...milestones]
    const target = index + delta
    if (target < 0 || target >= next.length) return
    const item = next[index]!
    next[index] = next[target]!
    next[target] = item
    reorder.mutate(next.map((m) => m.id))
  }

  return (
    <Card testId="project-milestones-card" as="section">
      <CardHeader
        testId="project-milestones-header"
        title={t('projects.milestones.title')}
        action={
          !readOnly &&
          !atLimit && (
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
          )
        }
        className="mb-4"
      />

      {!readOnly && atLimit && (
        <p data-testid="project-milestones-limit" className="mb-3 text-body-sm text-fg-muted">
          {t('projects.milestones.limitReached')}
        </p>
      )}

      {createOpen && !readOnly && (
        <div data-testid="project-milestone-create-wrap" className="mb-4">
          <MilestoneForm
            mode="create"
            suffix=""
            value={createForm}
            onChange={setCreateForm}
            error={create.error}
            pending={create.isPending}
            onSubmit={() => create.mutate(createForm)}
            onCancel={() => {
              create.reset()
              setCreateOpen(false)
            }}
          />
        </div>
      )}

      {reorder.isError && (
        <div data-testid="project-milestones-reorder-error-wrap" className="mb-3">
          <FormError testId="project-milestones-reorder-error" message={t(milestoneError(reorder.error).key)} />
        </div>
      )}
      {setStatus.isError && (
        <div data-testid="project-milestones-status-error-wrap" className="mb-3">
          <FormError testId="project-milestones-status-error" message={t(milestoneError(setStatus.error).key)} />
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
          {milestones.map((m, idx) => (
            <li key={m.id} data-testid={`project-milestone-${m.id}`} className="py-2 first:pt-0 last:pb-0">
              {editingId === m.id && !readOnly ? (
                <MilestoneForm
                  mode="edit"
                  suffix={`-${m.id}`}
                  value={editForm}
                  onChange={setEditForm}
                  error={saveEdit.error}
                  pending={saveEdit.isPending}
                  onSubmit={() => saveEdit.mutate({ id: m.id, v: editForm })}
                  onCancel={() => {
                    saveEdit.reset()
                    setEditingId(null)
                  }}
                />
              ) : (
                <div data-testid={`project-milestone-row-${m.id}`} className="flex flex-col gap-1">
                  <div data-testid={`project-milestone-line-${m.id}`} className="flex flex-wrap items-center justify-between gap-2">
                    <div data-testid={`project-milestone-info-${m.id}`} className="min-w-0 flex-1 basis-48">
                      <div data-testid={`project-milestone-head-${m.id}`} className="flex flex-wrap items-center gap-2">
                        <span data-testid={`project-milestone-title-${m.id}`} dir="auto" className="min-w-0 break-words font-medium text-fg">
                          {m.title}
                        </span>
                        {isMilestoneOverdue(m) && (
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
                    </div>
                    <div data-testid={`project-milestone-actions-${m.id}`} className="flex shrink-0 items-center gap-2">
                      {readOnly ? (
                        <StatusPill testId={`project-milestone-status-${m.id}`} tone={MILESTONE_TONE[m.status]}>
                          {t(`projects.milestones.status.${m.status}`)}
                        </StatusPill>
                      ) : (
                        <>
                          <Select
                            variant="chip"
                            testId={`project-milestone-status-select-${m.id}`}
                            label={t('projects.milestones.statusOf', { title: m.title })}
                            value={m.status}
                            options={MILESTONE_STATUSES.map((s) => ({ value: s, label: t(`projects.milestones.status.${s}`) }))}
                            disabled={setStatus.isPending && setStatus.variables?.id === m.id}
                            onChange={(e) => setStatus.mutate({ id: m.id, status: e.target.value as MilestoneStatus })}
                          />
                          <RowMenu testId={`project-milestone-more-${m.id}`} label={t('projects.rowActions', { title: m.title })}>
                            {(close) => (
                              <>
                                <MenuItem
                                  close={close}
                                  testId={`project-milestone-edit-${m.id}`}
                                  icon="pencil"
                                  onSelect={() => {
                                    saveEdit.reset()
                                    setEditForm(milestoneFormFromItem(m, tz))
                                    setEditingId(m.id)
                                  }}
                                >
                                  {t('projects.milestones.edit')}
                                </MenuItem>
                                {idx > 0 && (
                                  <MenuItem close={close} testId={`project-milestone-up-${m.id}`} icon="chevronUp" onSelect={() => move(idx, -1)}>
                                    {t('projects.milestones.moveUp')}
                                  </MenuItem>
                                )}
                                {idx < milestones.length - 1 && (
                                  <MenuItem close={close} testId={`project-milestone-down-${m.id}`} icon="chevronDown" onSelect={() => move(idx, 1)}>
                                    {t('projects.milestones.moveDown')}
                                  </MenuItem>
                                )}
                                <MenuItem
                                  close={close}
                                  testId={`project-milestone-delete-${m.id}`}
                                  icon="trash"
                                  tone="danger"
                                  onSelect={() => {
                                    remove.reset()
                                    setDeleting(m)
                                  }}
                                >
                                  {t('projects.milestones.delete')}
                                </MenuItem>
                              </>
                            )}
                          </RowMenu>
                        </>
                      )}
                    </div>
                  </div>
                  {m.description_md && (
                    <div data-testid={`project-milestone-details-${m.id}`} className="flex flex-col items-start gap-1">
                      <ExpandButton
                        testId={`project-milestone-toggle-${m.id}`}
                        open={Boolean(expanded[m.id])}
                        label={expanded[m.id] ? t('projects.milestones.hideDescription') : t('projects.milestones.showDescription')}
                        onToggle={() => setExpanded((prev) => ({ ...prev, [m.id]: !prev[m.id] }))}
                      />
                      {expanded[m.id] && <MarkdownText testId={`project-milestone-description-${m.id}`} source={m.description_md} />}
                    </div>
                  )}
                </div>
              )}
            </li>
          ))}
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
