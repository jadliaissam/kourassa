// Student projects & internships screens (M12-T01b):
// - /home/projects: linked projects list with cursor pagination.
// - /home/projects/$projectId: project overview, supervisor, teammates (names only, no PII), read-only notice.
// Spec: docs/specs/projects.md.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import type { FileView } from '../api/files'
import { StudentShell } from '../app/StudentShell'
import { MeetingSections } from '../workspace/MeetingSections'
import { ProjectChatCard } from '../workspace/ProjectChatCard'
import { formatBytes } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge, StatusPill, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { InfoBanner } from '../ui/InfoBanner'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import {
  MAX_PROJECT_REPORT_FILES,
  MAX_PROJECT_REPORT_NOTE,
  MAX_PROJECT_REPORTS,
  meetingError,
  MILESTONE_STATUSES,
  milestoneError,
  myProjectMeetingsQuery,
  myProjectMilestonesQuery,
  myProjectQuery,
  myProjectReportFileUrl,
  myProjectReportsQuery,
  myProjectsQuery,
  projectError,
  REPORT_FEEDBACK_TONES,
  reportError,
  submitProjectReport,
  updateMyProjectMilestoneStatus,
  uploadProjectReportFile,
  type MeetingState,
  type MilestoneStatus,
  type ProjectKind,
  type ProjectMilestone,
  type ProjectState,
} from '../workspace/projects-api'

const detailRoute = getRouteApi('/home/projects/$projectId')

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

const MILESTONE_TONE: Record<MilestoneStatus, BadgeTone> = {
  todo: 'neutral',
  in_progress: 'accent',
  done: 'success',
}

const MEETING_TONE: Record<MeetingState, BadgeTone> = {
  scheduled: 'accent',
  held: 'success',
  cancelled: 'neutral',
}

function isMilestoneOverdue(m: ProjectMilestone): boolean {
  return m.status !== 'done' && m.due_at !== null && new Date(m.due_at).getTime() < Date.now()
}

function StudentMilestonesCard({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()

  const list = useQuery(myProjectMilestonesQuery(projectId))
  const setStatus = useMutation({
    mutationFn: ({ milestoneId, status }: { milestoneId: string; status: MilestoneStatus }) =>
      updateMyProjectMilestoneStatus(qc, projectId, milestoneId, status),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.milestones.statusSaved') })
    },
  })

  const milestones = list.data ?? []
  const statusOptions = MILESTONE_STATUSES.map((s) => ({ value: s, label: t(`projects.milestones.status.${s}`) }))

  return (
    <Card testId="student-project-milestones-card" as="section">
      <CardHeader testId="student-project-milestones-header" title={t('projects.milestones.title')} className="mb-3" />

      {setStatus.isError && (
        <div data-testid="student-project-milestones-status-error-wrap" className="mb-3">
          <FormError testId="student-project-milestones-status-error" message={t(milestoneError(setStatus.error).key)} />
        </div>
      )}

      {list.isPending ? (
        <SkeletonText testId="student-project-milestones-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="student-project-milestones-error" message={t(milestoneError(list.error).key)} />
      ) : milestones.length === 0 ? (
        <p data-testid="student-project-milestones-empty" className="text-body-sm text-fg-muted">
          {t('projects.milestones.empty')}
        </p>
      ) : (
        <ul data-testid="student-project-milestones-list" className="divide-y divide-divider">
          {milestones.map((m) => {
            const overdue = isMilestoneOverdue(m)
            return (
              <li
                key={m.id}
                data-testid={`student-project-milestone-${m.id}`}
                className="flex flex-col gap-2 py-3 first:pt-0 last:pb-0 sm:flex-row sm:items-start sm:justify-between"
              >
                <div data-testid={`student-project-milestone-info-${m.id}`} className="min-w-0 flex-1 space-y-1">
                  <div data-testid={`student-project-milestone-head-${m.id}`} className="flex flex-wrap items-center gap-2">
                    <span data-testid={`student-project-milestone-title-${m.id}`} dir="auto" className="font-medium text-fg">
                      {m.title}
                    </span>
                    <StatusPill testId={`student-project-milestone-status-${m.id}`} tone={MILESTONE_TONE[m.status]}>
                      {t(`projects.milestones.status.${m.status}`)}
                    </StatusPill>
                    {overdue && (
                      <Badge testId={`student-project-milestone-overdue-${m.id}`} tone="danger" shape="tag">
                        {t('projects.milestones.overdue')}
                      </Badge>
                    )}
                  </div>
                  {m.due_at && (
                    <p data-testid={`student-project-milestone-due-${m.id}`} className="text-caption tabular-nums text-fg-muted">
                      {t('projects.milestones.dueAt', { date: fmt.dateTime(m.due_at) })}
                    </p>
                  )}
                  {m.description_md && (
                    <p data-testid={`student-project-milestone-description-${m.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                      {m.description_md}
                    </p>
                  )}
                </div>
                {!readOnly && (
                  <div data-testid={`student-project-milestone-status-wrap-${m.id}`} className="w-full shrink-0 sm:w-44">
                    <Select
                      testId={`student-project-milestone-status-select-${m.id}`}
                      label={t('projects.milestones.field.status')}
                      value={m.status}
                      options={statusOptions}
                      disabled={setStatus.isPending}
                      onChange={(e) => setStatus.mutate({ milestoneId: m.id, status: e.target.value as MilestoneStatus })}
                    />
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </Card>
  )
}

function StudentMeetingsCard({ projectId }: { projectId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const list = useQuery(myProjectMeetingsQuery(projectId))
  const meetings = list.data ?? []

  return (
    <Card testId="student-project-meetings-card" as="section">
      <CardHeader testId="student-project-meetings-header" title={t('projects.meetings.title')} className="mb-3" />

      {list.isPending ? (
        <SkeletonText testId="student-project-meetings-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="student-project-meetings-error" message={t(meetingError(list.error).key)} />
      ) : meetings.length === 0 ? (
        <p data-testid="student-project-meetings-empty" className="text-body-sm text-fg-muted">
          {t('projects.meetings.empty')}
        </p>
      ) : (
        <MeetingSections testId="student-project-meetings-list" meetings={meetings}>
          {(m, lapsed) => (
            <li key={m.id} data-testid={`student-project-meeting-${m.id}`} className="space-y-1.5 py-3 first:pt-0 last:pb-0">
              <div data-testid={`student-project-meeting-head-${m.id}`} className="flex flex-wrap items-center gap-2">
                <span data-testid={`student-project-meeting-title-${m.id}`} dir="auto" className="font-medium text-fg">
                  {m.title}
                </span>
                <StatusPill testId={`student-project-meeting-state-${m.id}`} tone={MEETING_TONE[m.state]}>
                  {t(`projects.meetings.state.${m.state}`)}
                </StatusPill>
                {lapsed && (
                  <Badge testId={`student-project-meeting-lapsed-${m.id}`} tone="warning" shape="tag">
                    {t('projects.meetings.datePassed')}
                  </Badge>
                )}
              </div>
              <div data-testid={`student-project-meeting-meta-${m.id}`} className="flex flex-wrap gap-x-4 gap-y-1 text-caption text-fg-muted">
                <span data-testid={`student-project-meeting-scheduled-${m.id}`} className="tabular-nums">
                  {t('projects.meetings.scheduledAt', { date: fmt.dateTime(m.scheduled_at) })}
                </span>
                {m.location && (
                  <span data-testid={`student-project-meeting-location-${m.id}`} dir="auto">
                    {t('projects.meetings.location', { location: m.location })}
                  </span>
                )}
              </div>
              {m.agenda_md && (
                <div data-testid={`student-project-meeting-agenda-wrap-${m.id}`} className="space-y-0.5 pt-1">
                  <p data-testid={`student-project-meeting-agenda-label-${m.id}`} className="text-caption font-medium text-fg-muted">
                    {t('projects.meetings.agendaLabel')}
                  </p>
                  <p data-testid={`student-project-meeting-agenda-${m.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                    {m.agenda_md}
                  </p>
                </div>
              )}
              {m.minutes_md && (
                <div data-testid={`student-project-meeting-minutes-wrap-${m.id}`} className="space-y-0.5 pt-1">
                  <p data-testid={`student-project-meeting-minutes-label-${m.id}`} className="text-caption font-medium text-fg-muted">
                    {t('projects.meetings.minutesLabel')}
                  </p>
                  <p data-testid={`student-project-meeting-minutes-${m.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                    {m.minutes_md}
                  </p>
                </div>
              )}
            </li>
          )}
        </MeetingSections>
      )}
    </Card>
  )
}

function StudentReportsCard({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()

  const list = useQuery(myProjectReportsQuery(projectId))
  const [note, setNote] = useState('')
  const [files, setFiles] = useState<FileView[]>([])
  const [uploadPct, setUploadPct] = useState<number | null>(null)

  const upload = useMutation({
    mutationFn: (file: File) =>
      uploadProjectReportFile(file, undefined, (sent) => {
        setUploadPct(Math.round(sent * 100))
      }),
    onSuccess: (f) => {
      setFiles((prev) => [...prev, f])
      setUploadPct(null)
    },
    onError: () => {
      setUploadPct(null)
    },
  })

  const submit = useMutation({
    mutationFn: () =>
      submitProjectReport(qc, projectId, {
        note_md: note.trim() ? note : undefined,
        file_ids: files.map((f) => f.id),
      }),
    onSuccess: () => {
      setNote('')
      setFiles([])
      upload.reset()
      toast.push({ kind: 'success', message: t('projects.reports.submitted') })
    },
  })

  const reports = list.data ?? []
  const atLimit = reports.length >= MAX_PROJECT_REPORTS
  const submitErr = submit.isError ? reportError(submit.error) : null

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!submit.isPending && !upload.isPending && files.length > 0) submit.mutate()
  }

  return (
    <Card testId="student-project-reports-card" as="section">
      <CardHeader
        testId="student-project-reports-header"
        title={t('projects.reports.title')}
        action={
          <Badge testId="student-project-reports-count" tone="neutral">
            {t('projects.reports.count', { count: reports.length, max: MAX_PROJECT_REPORTS })}
          </Badge>
        }
        className="mb-3"
      />

      {!readOnly &&
        (atLimit ? (
          <div data-testid="student-project-reports-limit-wrap" className="mb-4">
            <InfoBanner testId="student-project-reports-limit" tone="warning" live="none">
              {t('projects.reports.limitReached')}
            </InfoBanner>
          </div>
        ) : (
          <form data-testid="student-project-report-form" noValidate onSubmit={onSubmit} className="mb-4 flex flex-col gap-3 border-b border-divider pb-4">
            <Textarea
              testId="student-project-report-note"
              label={t('projects.reports.noteLabel')}
              placeholder={t('projects.reports.notePlaceholder')}
              dir="auto"
              rows={3}
              maxLength={MAX_PROJECT_REPORT_NOTE}
              value={note}
              error={submitErr?.field === 'note_md' ? t(submitErr.key) : undefined}
              onChange={(e) => setNote(e.target.value)}
            />

            <div data-testid="student-project-report-files-section" className="flex flex-col gap-2">
              <span data-testid="student-project-report-files-label" className="text-body-sm font-medium text-fg">
                {t('projects.reports.filesLabel')}
              </span>
              {files.length > 0 && (
                <ul data-testid="student-project-report-staged-files" className="flex flex-col gap-1.5">
                  {files.map((f) => (
                    <li
                      key={f.id}
                      data-testid={`student-project-report-staged-file-${f.id}`}
                      className="flex items-center justify-between gap-2 rounded-lg border border-border bg-surface-muted px-3 py-1.5 text-body-sm"
                    >
                      <span data-testid={`student-project-report-staged-file-name-${f.id}`} dir="auto" className="min-w-0 flex-1 truncate text-fg">
                        {f.name} ({formatBytes(fmt, f.size)})
                      </span>
                      <Button
                        testId={`student-project-report-staged-file-remove-${f.id}`}
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => setFiles((prev) => prev.filter((x) => x.id !== f.id))}
                      >
                        {t('projects.reports.removeFile')}
                      </Button>
                    </li>
                  ))}
                </ul>
              )}

              {files.length < MAX_PROJECT_REPORT_FILES && (
                <label data-testid="student-project-report-add-file-label" className="flex flex-col gap-1 text-body-sm text-fg-secondary">
                  <span data-testid="student-project-report-add-file-text">
                    {t('projects.reports.addFile', { count: files.length, max: MAX_PROJECT_REPORT_FILES })}
                  </span>
                  <input
                    data-testid="student-project-report-file-input"
                    type="file"
                    disabled={upload.isPending || submit.isPending}
                    onChange={(e) => {
                      const f = e.target.files?.[0]
                      e.target.value = ''
                      if (!f) return
                      upload.reset()
                      setUploadPct(0)
                      upload.mutate(f)
                    }}
                    className="text-body-sm"
                  />
                </label>
              )}

              {upload.isPending && uploadPct !== null && (
                <p data-testid="student-project-report-upload-progress" className="text-caption text-fg-muted tabular-nums">
                  {t('projects.reports.uploading', { pct: uploadPct })}
                </p>
              )}

              {upload.isError && (
                <FormError testId="student-project-report-upload-error" message={t(reportError(upload.error).key)} />
              )}
              {submitErr && submitErr.field !== 'note_md' && (
                <FormError testId="student-project-report-submit-error" message={t(submitErr.key)} />
              )}
            </div>

            <div data-testid="student-project-report-form-actions" className="flex items-center gap-2">
              <Button
                testId="student-project-report-submit"
                type="submit"
                variant="primary"
                size="sm"
                loading={submit.isPending}
                disabled={files.length === 0 || upload.isPending}
              >
                {t('projects.reports.submit')}
              </Button>
            </div>
          </form>
        ))}

      {list.isPending ? (
        <SkeletonText testId="student-project-reports-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="student-project-reports-error" message={t(reportError(list.error).key)} />
      ) : reports.length === 0 ? (
        <p data-testid="student-project-reports-empty" className="text-body-sm text-fg-muted">
          {t('projects.reports.empty')}
        </p>
      ) : (
        <ul data-testid="student-project-reports-list" className="divide-y divide-divider">
          {reports.map((r) => (
            <li key={r.id} data-testid={`student-project-report-${r.id}`} className="space-y-2 py-3 first:pt-0 last:pb-0">
              <div data-testid={`student-project-report-head-${r.id}`} className="flex flex-wrap items-center gap-2">
                <Badge testId={`student-project-report-rev-${r.id}`} tone="accent" shape="tag">
                  {t('projects.reports.rev', { rev: r.rev })}
                </Badge>
                <span data-testid={`student-project-report-meta-${r.id}`} dir="auto" className="text-caption text-fg-muted tabular-nums">
                  {t('projects.reports.submittedBy', {
                    name: r.submitted_by_name,
                    date: fmt.dateTime(r.created_at, 'short'),
                  })}
                </span>
              </div>
              {r.note_md && (
                <p data-testid={`student-project-report-note-${r.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                  {r.note_md}
                </p>
              )}
              <ul data-testid={`student-project-report-files-${r.id}`} className="flex flex-wrap gap-2">
                {r.files.map((f) => (
                  <li key={f.id} data-testid={`student-project-report-file-${r.id}-${f.id}`}>
                    <a
                      data-testid={`student-project-report-file-link-${r.id}-${f.id}`}
                      href={myProjectReportFileUrl(projectId, f.id)}
                      target="_blank"
                      rel="noreferrer"
                      dir="auto"
                      className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-surface-muted px-2.5 py-1 text-caption font-medium text-link hover:border-border-strong hover:text-link-hover"
                    >
                      <span data-testid={`student-project-report-file-name-${r.id}-${f.id}`}>{f.name}</span>
                      <span data-testid={`student-project-report-file-size-${r.id}-${f.id}`} className="text-fg-muted tabular-nums">
                        ({formatBytes(fmt, f.size)})
                      </span>
                    </a>
                  </li>
                ))}
              </ul>
              {(r.feedback?.length ?? 0) > 0 && (
                <ul
                  data-testid={`student-project-report-feedback-list-${r.id}`}
                  className="mt-2 space-y-2 border-s-2 border-border ps-3"
                >
                  {r.feedback.map((fb) => (
                    <li
                      key={fb.id}
                      data-testid={`student-project-report-feedback-${r.id}-${fb.id}`}
                      className="space-y-1"
                    >
                      <div
                        data-testid={`student-project-report-feedback-head-${r.id}-${fb.id}`}
                        className="flex flex-wrap items-center gap-2"
                      >
                        <StatusPill
                          testId={`student-project-report-feedback-status-${r.id}-${fb.id}`}
                          tone={REPORT_FEEDBACK_TONES[fb.status]}
                        >
                          {t(`projects.reports.feedback.status.${fb.status}`)}
                        </StatusPill>
                        <span
                          data-testid={`student-project-report-feedback-meta-${r.id}-${fb.id}`}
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
                          data-testid={`student-project-report-feedback-comment-${r.id}-${fb.id}`}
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
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}

function StudentProjectDates({ testId, startsOn, endsOn }: { testId: string; startsOn: string | null; endsOn: string | null }) {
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

export function StudentProjectsPage() {
  const { t } = useI18n()
  const list = useInfiniteQuery(myProjectsQuery)
  const items = list.data?.pages.flatMap((p) => p.projects) ?? []

  return (
    <StudentShell testId="student-projects-shell" activeId="projects">
      <PageHeader
        testId="student-projects-header"
        title={t('projects.studentTitle')}
        description={t('projects.studentDescription')}
      />
      {list.isPending ? (
        <SkeletonText testId="student-projects-loading" lines={4} />
      ) : list.isError ? (
        <FormError testId="student-projects-error" message={t(projectError(list.error).key)} />
      ) : items.length === 0 ? (
        <Card testId="student-projects-empty-card">
          <EmptyState
            testId="student-projects-empty"
            icon="folder"
            title={t('projects.studentEmpty')}
            description={t('projects.studentEmptyHint')}
          />
        </Card>
      ) : (
        <div data-testid="student-projects-list-wrap" className="flex flex-col gap-3">
          <ul data-testid="student-projects-list" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {items.map((p) => (
              <li key={p.id} data-testid={`student-projects-item-${p.id}`}>
                <Link
                  data-testid={`student-projects-link-${p.id}`}
                  to="/home/projects/$projectId"
                  params={{ projectId: p.id }}
                  className="flex h-full flex-col gap-2 rounded-2xl border border-border bg-surface p-4 transition-[border-color,translate] duration-150 ease-out hover:border-border-strong focus-visible:border-ring motion-safe:hover:-translate-y-0.5 motion-reduce:transition-none"
                >
                  <div data-testid={`student-projects-head-${p.id}`} className="flex items-start justify-between gap-2">
                    <span data-testid={`student-projects-title-${p.id}`} dir="auto" className="font-semibold text-fg">
                      {p.title}
                    </span>
                    <StatusPill testId={`student-projects-state-${p.id}`} tone={STATE_TONE[p.state]}>
                      {t(`projects.state.${p.state}`)}
                    </StatusPill>
                  </div>
                  <div data-testid={`student-projects-badges-${p.id}`} className="flex flex-wrap items-center gap-1.5">
                    <Badge testId={`student-projects-kind-${p.id}`} tone={KIND_TONE[p.kind]} shape="tag">
                      {t(`projects.kind.${p.kind}`)}
                    </Badge>
                    {p.read_only && (
                      <Badge testId={`student-projects-readonly-${p.id}`} tone="warning" shape="tag">
                        {t('projects.readOnlyBadge')}
                      </Badge>
                    )}
                  </div>
                  <p data-testid={`student-projects-supervisor-${p.id}`} dir="auto" className="text-body-sm text-fg-secondary">
                    {p.supervisor_name}
                  </p>
                  {(p.company_name || p.starts_on || p.ends_on) && (
                    <div data-testid={`student-projects-meta-${p.id}`} className="mt-auto flex flex-wrap items-center gap-x-3 gap-y-1 text-caption text-fg-muted">
                      {p.company_name && (
                        <span data-testid={`student-projects-company-${p.id}`} dir="auto">
                          {p.company_name}
                        </span>
                      )}
                      <StudentProjectDates testId={`student-projects-dates-${p.id}`} startsOn={p.starts_on} endsOn={p.ends_on} />
                    </div>
                  )}
                </Link>
              </li>
            ))}
          </ul>
          {list.hasNextPage && (
            <Button
              testId="student-projects-load-more"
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
    </StudentShell>
  )
}

export function StudentProjectPage() {
  const { t } = useI18n()
  const { projectId } = detailRoute.useParams()
  const project = useQuery(myProjectQuery(projectId))
  const p = project.data

  return (
    <StudentShell testId="student-project-shell" activeId="projects">
      <div data-testid="student-project-back-wrap" className="mb-3">
        <BackLink testId="student-project-back" to="/home/projects">
          {t('projects.studentBackToList')}
        </BackLink>
      </div>

      {project.isPending ? (
        <SkeletonText testId="student-project-loading" lines={6} />
      ) : project.isError || !p ? (
        <FormError testId="student-project-error" message={t(projectError(project.error).key)} />
      ) : (
        <div data-testid="student-project-content" className="flex flex-col gap-4">
          <PageHeader
            testId="student-project-header"
            title={p.title}
            titleAside={
              <>
                <Badge testId="student-project-kind" tone={KIND_TONE[p.kind]} shape="tag">
                  {t(`projects.kind.${p.kind}`)}
                </Badge>
                <StatusPill testId="student-project-state" tone={STATE_TONE[p.state]}>
                  {t(`projects.state.${p.state}`)}
                </StatusPill>
              </>
            }
          />

          {p.read_only && (
            <InfoBanner testId="student-project-readonly-banner" tone="warning" live="none">
              {t('projects.readOnlyBanner')}
            </InfoBanner>
          )}

          <Card testId="student-project-overview-card" as="section">
            <CardHeader testId="student-project-overview-header" title={t('projects.overview')} className="mb-3" />
            <dl data-testid="student-project-details" className="grid gap-3 text-body-sm sm:grid-cols-2">
              <div data-testid="student-project-supervisor-row">
                <dt data-testid="student-project-supervisor-label" className="text-caption text-fg-muted">
                  {t('projects.field.supervisor')}
                </dt>
                <dd data-testid="student-project-supervisor-value" dir="auto" className="font-medium text-fg">
                  {p.supervisor_name}
                </dd>
              </div>
              {p.company_name && (
                <div data-testid="student-project-company-row">
                  <dt data-testid="student-project-company-label" className="text-caption text-fg-muted">
                    {t('projects.field.company')}
                  </dt>
                  <dd data-testid="student-project-company-value" dir="auto" className="font-medium text-fg">
                    {p.company_name}
                  </dd>
                </div>
              )}
              {p.external_supervisor && (
                <div data-testid="student-project-extsup-row">
                  <dt data-testid="student-project-extsup-label" className="text-caption text-fg-muted">
                    {t('projects.field.externalSupervisor')}
                  </dt>
                  <dd data-testid="student-project-extsup-value" dir="auto" className="font-medium text-fg">
                    {p.external_supervisor}
                  </dd>
                </div>
              )}
              {p.semester_label && (
                <div data-testid="student-project-semester-row">
                  <dt data-testid="student-project-semester-label" className="text-caption text-fg-muted">
                    {t('projects.field.semester')}
                  </dt>
                  <dd data-testid="student-project-semester-value" dir="auto" className="font-medium text-fg">
                    {p.semester_label}
                  </dd>
                </div>
              )}
              {(p.starts_on || p.ends_on) && (
                <div data-testid="student-project-dates-row">
                  <dt data-testid="student-project-dates-label" className="text-caption text-fg-muted">
                    {t('projects.field.dates')}
                  </dt>
                  <dd data-testid="student-project-dates-value" className="font-medium text-fg">
                    <StudentProjectDates testId="student-project-dates" startsOn={p.starts_on} endsOn={p.ends_on} />
                  </dd>
                </div>
              )}
            </dl>
            <div data-testid="student-project-description-wrap" className="mt-4 border-t border-divider pt-3">
              <p data-testid="student-project-description-label" className="mb-1 text-caption text-fg-muted">
                {t('projects.field.description')}
              </p>
              <p data-testid="student-project-description" dir="auto" className="whitespace-pre-wrap text-body-sm text-fg">
                {p.description_md || t('projects.noDescription')}
              </p>
            </div>
          </Card>

          <StudentMilestonesCard projectId={p.id} readOnly={p.read_only} />

          <StudentMeetingsCard projectId={p.id} />

          <StudentReportsCard projectId={p.id} readOnly={p.read_only} />

          <ProjectChatCard projectId={p.id} role="student" testIdPrefix="student-project-chat" />

          <Card testId="student-project-teammates-card" as="section">
            <CardHeader testId="student-project-teammates-header" title={t('projects.teammates.title')} className="mb-3" />
            {p.students.length === 0 ? (
              <p data-testid="student-project-teammates-empty" className="text-body-sm text-fg-muted">
                {t('projects.teammates.empty')}
              </p>
            ) : (
              <ul data-testid="student-project-teammates-list" className="flex flex-wrap gap-2">
                {p.students.map((s) => (
                  <li key={s.account_id} data-testid={`student-project-teammate-${s.account_id}`}>
                    <Badge testId={`student-project-teammate-badge-${s.account_id}`} tone="neutral" shape="tag">
                      {s.display_name}
                    </Badge>
                  </li>
                ))}
              </ul>
            )}
          </Card>
        </div>
      )}
    </StudentShell>
  )
}
