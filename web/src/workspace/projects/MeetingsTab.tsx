// The professor's meetings tab: upcoming then past; a scheduled meeting is
// closed in one small form (minutes, then held), the full edit and the delete
// stay in the row's menu.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmModal, FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { useFormat, useTimeZone } from '../../i18n/time-zone'
import { Badge, StatusPill } from '../../ui/Badge'
import { Button } from '../../ui/Button'
import { Card, CardHeader } from '../../ui/Card'
import { MenuItem } from '../../ui/Menu'
import { SkeletonText } from '../../ui/Skeleton'
import { useToast } from '../../ui/toast-context'
import { MeetingSections } from '../MeetingSections'
import {
  createProjectMeeting,
  deleteProjectMeeting,
  MAX_PROJECT_MEETINGS,
  meetingError,
  projectMeetingsQuery,
  updateProjectMeeting,
  type ProjectMeeting,
} from '../projects-api'
import { CloseMeetingForm } from './CloseMeetingForm'
import { MarkdownText } from './MarkdownText'
import { emptyMeetingForm, meetingFormFromItem, type MeetingFormValues } from './meeting-form'
import { MeetingForm } from './MeetingForm'
import { RowMenu } from './RowMenu'
import { MEETING_TONE } from './tones'

export function MeetingsTab({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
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
  // One closing form at a time; its minutes stay when another one is opened.
  const [closingId, setClosingId] = useState<string | null>(null)
  const [minutes, setMinutes] = useState<Record<string, string>>({})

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

  // Cancel or success: the minutes typed for this meeting are dropped.
  const endClosing = (id: string) => {
    setMinutes((prev) => Object.fromEntries(Object.entries(prev).filter(([key]) => key !== id)))
    setClosingId((current) => (current === id ? null : current))
  }

  return (
    <Card testId="project-meetings-card" as="section">
      <CardHeader
        testId="project-meetings-header"
        title={t('projects.meetings.title')}
        action={
          !readOnly &&
          !atLimit && (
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
          )
        }
        className="mb-4"
      />

      {!readOnly && atLimit && (
        <p data-testid="project-meetings-limit" className="mb-3 text-body-sm text-fg-muted">
          {t('projects.meetings.limitReached')}
        </p>
      )}

      {createOpen && !readOnly && (
        <div data-testid="project-meeting-create-wrap" className="mb-4">
          <MeetingForm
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
          {(m, lapsed) => (
            <li key={m.id} data-testid={`project-meeting-${m.id}`} className="py-3 first:pt-0 last:pb-0">
              {editingId === m.id && !readOnly ? (
                <MeetingForm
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
                <div data-testid={`project-meeting-row-${m.id}`} className="flex flex-col gap-1.5">
                  <div data-testid={`project-meeting-line-${m.id}`} className="flex flex-wrap items-start justify-between gap-2">
                    <div data-testid={`project-meeting-info-${m.id}`} className="min-w-0 flex-1 basis-48 space-y-1">
                      <div data-testid={`project-meeting-head-${m.id}`} className="flex flex-wrap items-center gap-2">
                        <span data-testid={`project-meeting-title-${m.id}`} dir="auto" className="min-w-0 break-words font-medium text-fg">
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
                    </div>
                    {!readOnly && (
                      <div data-testid={`project-meeting-actions-${m.id}`} className="flex shrink-0 items-center gap-2">
                        {m.state === 'scheduled' && closingId !== m.id && (
                          <Button testId={`project-meeting-close-${m.id}`} variant="secondary" size="sm" icon="check" onClick={() => setClosingId(m.id)}>
                            {t('projects.meetings.close')}
                          </Button>
                        )}
                        <RowMenu testId={`project-meeting-more-${m.id}`} label={t('projects.rowActions', { title: m.title })}>
                          {(close) => (
                            <>
                              <MenuItem
                                close={close}
                                testId={`project-meeting-edit-${m.id}`}
                                icon="pencil"
                                onSelect={() => {
                                  saveEdit.reset()
                                  setEditForm(meetingFormFromItem(m, tz))
                                  setEditingId(m.id)
                                }}
                              >
                                {t('projects.meetings.edit')}
                              </MenuItem>
                              <MenuItem
                                close={close}
                                testId={`project-meeting-delete-${m.id}`}
                                icon="trash"
                                tone="danger"
                                onSelect={() => {
                                  remove.reset()
                                  setDeleting(m)
                                }}
                              >
                                {t('projects.meetings.delete')}
                              </MenuItem>
                            </>
                          )}
                        </RowMenu>
                      </div>
                    )}
                  </div>
                  {m.agenda_md && (
                    <div data-testid={`project-meeting-agenda-wrap-${m.id}`} className="space-y-0.5">
                      <p data-testid={`project-meeting-agenda-label-${m.id}`} className="text-caption font-medium text-fg-muted">
                        {t('projects.meetings.agendaLabel')}
                      </p>
                      <MarkdownText testId={`project-meeting-agenda-${m.id}`} source={m.agenda_md} />
                    </div>
                  )}
                  {m.minutes_md && (
                    <div data-testid={`project-meeting-minutes-wrap-${m.id}`} className="space-y-0.5">
                      <p data-testid={`project-meeting-minutes-label-${m.id}`} className="text-caption font-medium text-fg-muted">
                        {t('projects.meetings.minutesLabel')}
                      </p>
                      <MarkdownText testId={`project-meeting-minutes-${m.id}`} source={m.minutes_md} />
                    </div>
                  )}
                  {!readOnly && m.state === 'scheduled' && closingId === m.id && (
                    <CloseMeetingForm
                      projectId={projectId}
                      meetingId={m.id}
                      minutes={minutes[m.id] ?? m.minutes_md}
                      onMinutes={(next) => setMinutes((prev) => ({ ...prev, [m.id]: next }))}
                      onClosed={() => endClosing(m.id)}
                      onCancel={() => endClosing(m.id)}
                    />
                  )}
                </div>
              )}
            </li>
          )}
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
