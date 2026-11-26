// Student PhD supervision screens (M13-T01b):
// - /home/phd: linked PhD records list with cursor pagination.
// - /home/phd/$phdId: PhD overview, supervisor, co-supervisors (names only), read-only notice, stages,
//   yearly reports (PhdReports.tsx), publications (PhdDeliverables.tsx), comments,
//   timeline (PhdTimeline.tsx).
// Spec: docs/specs/phd.md.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { StudentShell } from '../app/StudentShell'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge, StatusPill, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { InfoBanner } from '../ui/InfoBanner'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import {
  isPhdStageOverdue,
  myPhdCommentsQuery,
  myPhdRecordQuery,
  myPhdRecordsQuery,
  myPhdStagesQuery,
  phdCommentError,
  phdError,
  phdStageError,
  postMyPhdComment,
  type PhdStageStatus,
  type PhdState,
} from '../workspace/phd-api'
import { PhdDeliverablesCard } from './PhdDeliverables'
import { StudentPhdReportsCard } from './PhdReports'
import { PhdTimelineCard } from './PhdTimeline'

const detailRoute = getRouteApi('/home/phd/$phdId')

const STATE_TONE: Record<PhdState, BadgeTone> = {
  active: 'success',
  defended: 'accent',
  suspended: 'warning',
  archived: 'neutral',
}

export function StudentPhdListPage() {
  const { t } = useI18n()
  const list = useInfiniteQuery(myPhdRecordsQuery)
  const items = list.data?.pages.flatMap((p) => p.phds) ?? []

  return (
    <StudentShell testId="student-phd-shell" activeId="phd">
      <PageHeader
        testId="student-phd-header"
        title={t('phd.studentTitle')}
        description={t('phd.studentDescription')}
      />

      {list.isPending ? (
        <SkeletonText testId="student-phd-loading" lines={4} />
      ) : list.isError ? (
        <FormError testId="student-phd-error" message={t(phdError(list.error).key)} />
      ) : items.length === 0 ? (
        <Card testId="student-phd-empty-card">
          <EmptyState
            testId="student-phd-empty"
            icon="award"
            title={t('phd.studentEmpty')}
            description={t('phd.studentEmptyHint')}
          />
        </Card>
      ) : (
        <div data-testid="student-phd-list-wrap" className="flex flex-col gap-3">
          <ul data-testid="student-phd-list" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {items.map((p) => (
              <li key={p.id} data-testid={`student-phd-item-${p.id}`}>
                <Link
                  data-testid={`student-phd-link-${p.id}`}
                  to="/home/phd/$phdId"
                  params={{ phdId: p.id }}
                  className="flex h-full flex-col gap-2 rounded-2xl border border-border bg-surface p-4 transition-[border-color,translate] duration-150 ease-out hover:border-border-strong focus-visible:border-ring motion-safe:hover:-translate-y-0.5 motion-reduce:transition-none"
                >
                  <div data-testid={`student-phd-head-${p.id}`} className="flex items-start justify-between gap-2">
                    <span data-testid={`student-phd-title-${p.id}`} dir="auto" className="font-semibold text-fg">
                      {p.title}
                    </span>
                    <StatusPill testId={`student-phd-state-${p.id}`} tone={STATE_TONE[p.state]}>
                      {t(`phd.state.${p.state}`)}
                    </StatusPill>
                  </div>
                  <div data-testid={`student-phd-badges-${p.id}`} className="flex flex-wrap items-center gap-1.5">
                    <Badge testId={`student-phd-year-${p.id}`} tone="neutral" shape="tag">
                      {String(p.enrollment_year)}
                    </Badge>
                    {p.read_only && (
                      <Badge testId={`student-phd-readonly-${p.id}`} tone="warning" shape="tag">
                        {t('phd.readOnlyBadge')}
                      </Badge>
                    )}
                  </div>
                  <p data-testid={`student-phd-supervisor-${p.id}`} dir="auto" className="text-body-sm text-fg-secondary">
                    {p.supervisor_name}
                  </p>
                  {(p.laboratory || p.specialty) && (
                    <div data-testid={`student-phd-meta-${p.id}`} className="mt-auto flex flex-wrap items-center gap-x-2 gap-y-1 text-caption text-fg-muted">
                      {p.laboratory && (
                        <span data-testid={`student-phd-lab-${p.id}`} dir="auto">
                          {p.laboratory}
                        </span>
                      )}
                      {p.specialty && (
                        <span data-testid={`student-phd-specialty-${p.id}`} dir="auto">
                          {p.specialty}
                        </span>
                      )}
                    </div>
                  )}
                </Link>
              </li>
            ))}
          </ul>
          {list.hasNextPage && (
            <Button
              testId="student-phd-load-more"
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

const STAGE_TONE: Record<PhdStageStatus, BadgeTone> = {
  todo: 'neutral',
  in_progress: 'accent',
  done: 'success',
}

function StudentPhdStagesCard({ phdId }: { phdId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const tz = useTimeZone()
  const list = useQuery(myPhdStagesQuery(phdId))
  const stages = list.data ?? []

  return (
    <Card testId="student-phd-stages-card" as="section">
      <CardHeader testId="student-phd-stages-header" title={t('phd.stages.title')} className="mb-3" />

      {list.isPending ? (
        <SkeletonText testId="student-phd-stages-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="student-phd-stages-error" message={t(phdStageError(list.error).key)} />
      ) : stages.length === 0 ? (
        <p data-testid="student-phd-stages-empty" className="text-body-sm text-fg-muted">
          {t('phd.stages.empty')}
        </p>
      ) : (
        <ul data-testid="student-phd-stages-list" className="divide-y divide-divider">
          {stages.map((s) => {
            const overdue = isPhdStageOverdue(s, tz)
            return (
              <li key={s.id} data-testid={`student-phd-stage-${s.id}`} className="space-y-1 py-3 first:pt-0 last:pb-0">
                <div data-testid={`student-phd-stage-head-${s.id}`} className="flex flex-wrap items-center gap-2">
                  <span data-testid={`student-phd-stage-title-${s.id}`} dir="auto" className="font-medium text-fg">
                    {s.title}
                  </span>
                  <StatusPill testId={`student-phd-stage-status-${s.id}`} tone={STAGE_TONE[s.status]}>
                    {t(`phd.stages.status.${s.status}`)}
                  </StatusPill>
                  {overdue && (
                    <Badge testId={`student-phd-stage-overdue-${s.id}`} tone="danger" shape="tag">
                      {t('phd.stages.overdue')}
                    </Badge>
                  )}
                </div>
                {s.due_on && (
                  <p data-testid={`student-phd-stage-due-${s.id}`} className="text-caption tabular-nums text-fg-muted">
                    {t('phd.stages.dueOn', { date: fmt.date(s.due_on, 'medium') })}
                  </p>
                )}
                {s.description_md && (
                  <p data-testid={`student-phd-stage-description-${s.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
                    {s.description_md}
                  </p>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </Card>
  )
}

function StudentPhdCommentsCard({ phdId, canComment }: { phdId: string; canComment: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [body, setBody] = useState('')

  const list = useInfiniteQuery(myPhdCommentsQuery(phdId))
  const post = useMutation({
    mutationFn: (text: string) => postMyPhdComment(qc, phdId, { body_md: text, target_kind: 'record' }),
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
    <Card testId="student-phd-comments-card" as="section">
      <CardHeader testId="student-phd-comments-header" title={t('phd.comments.title')} className="mb-4" />

      {canComment && (
        <form data-testid="student-phd-comments-form" onSubmit={submit} className="mb-4 flex flex-col gap-3">
          <Textarea
            testId="student-phd-comments-input"
            label={t('phd.comments.label')}
            placeholder={t('phd.comments.placeholder')}
            rows={3}
            maxLength={10000}
            value={body}
            error={postErr ? t(postErr.key) : undefined}
            onChange={(e) => setBody(e.target.value)}
          />
          <div data-testid="student-phd-comments-actions" className="flex justify-end">
            <Button
              testId="student-phd-comments-submit"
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
        <SkeletonText testId="student-phd-comments-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="student-phd-comments-error" message={t(phdCommentError(list.error).key)} />
      ) : comments.length === 0 ? (
        <p data-testid="student-phd-comments-empty" className="text-body-sm text-fg-muted">
          {t('phd.comments.empty')}
        </p>
      ) : (
        <div data-testid="student-phd-comments-list-wrap" className="flex flex-col gap-3">
          <ul data-testid="student-phd-comments-list" className="divide-y divide-divider">
            {comments.map((c) => (
              <li key={c.id} data-testid={`student-phd-comment-${c.id}`} className="py-3 first:pt-0 last:pb-0">
                <div data-testid={`student-phd-comment-head-${c.id}`} className="mb-1 flex flex-wrap items-center justify-between gap-2">
                  <div data-testid={`student-phd-comment-author-wrap-${c.id}`} className="flex flex-wrap items-center gap-2">
                    <span data-testid={`student-phd-comment-author-${c.id}`} dir="auto" className="text-body-sm font-medium text-fg">
                      {c.author_name}
                    </span>
                    <Badge testId={`student-phd-comment-kind-${c.id}`} tone={c.author_kind === 'student' ? 'neutral' : 'accent'} shape="tag">
                      {t(c.author_kind === 'student' ? 'phd.comments.authorStudent' : 'phd.comments.authorProfessor')}
                    </Badge>
                  </div>
                  <span data-testid={`student-phd-comment-time-${c.id}`} className="text-caption tabular-nums text-fg-muted">
                    {fmt.dateTime(c.created_at)}
                  </span>
                </div>
                <p data-testid={`student-phd-comment-body-${c.id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg">
                  {c.body_md}
                </p>
              </li>
            ))}
          </ul>
          {list.hasNextPage && (
            <Button
              testId="student-phd-comments-load-more"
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

export function StudentPhdDetailPage() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { phdId } = detailRoute.useParams()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const record = useQuery(myPhdRecordQuery(phdId))
  const p = record.data
  const canComment = Boolean(p && !p.read_only && !impersonating)

  return (
    <StudentShell testId="student-phd-detail-shell" activeId="phd">
      <div data-testid="student-phd-back-wrap" className="mb-3">
        <BackLink testId="student-phd-back" to="/home/phd">
          {t('phd.studentBackToList')}
        </BackLink>
      </div>

      {record.isPending ? (
        <SkeletonText testId="student-phd-detail-loading" lines={6} />
      ) : record.isError || !p ? (
        <FormError testId="student-phd-detail-error" message={t(phdError(record.error).key)} />
      ) : (
        <div data-testid="student-phd-detail-content" className="flex flex-col gap-4">
          <PageHeader
            testId="student-phd-detail-header"
            title={p.title}
            titleAside={
              <StatusPill testId="student-phd-detail-state" tone={STATE_TONE[p.state]}>
                {t(`phd.state.${p.state}`)}
              </StatusPill>
            }
          />

          {p.read_only && (
            <InfoBanner testId="student-phd-readonly-banner" tone="warning" live="none">
              {t('phd.readOnlyBanner')}
            </InfoBanner>
          )}

          <Card testId="student-phd-overview-card" as="section">
            <CardHeader testId="student-phd-overview-header" title={t('phd.overview')} className="mb-3" />
            <dl data-testid="student-phd-details" className="grid gap-3 text-body-sm sm:grid-cols-2">
              <div data-testid="student-phd-supervisor-row">
                <dt data-testid="student-phd-supervisor-label" className="text-caption text-fg-muted">
                  {t('phd.field.supervisor')}
                </dt>
                <dd data-testid="student-phd-supervisor-value" dir="auto" className="font-medium text-fg">
                  {p.supervisor_name}
                </dd>
              </div>
              <div data-testid="student-phd-year-row">
                <dt data-testid="student-phd-year-label" className="text-caption text-fg-muted">
                  {t('phd.field.enrollmentYear')}
                </dt>
                <dd data-testid="student-phd-year-value" className="font-medium tabular-nums text-fg">
                  {String(p.enrollment_year)}
                </dd>
              </div>
              {p.laboratory && (
                <div data-testid="student-phd-lab-row">
                  <dt data-testid="student-phd-lab-label" className="text-caption text-fg-muted">
                    {t('phd.field.laboratory')}
                  </dt>
                  <dd data-testid="student-phd-lab-value" dir="auto" className="font-medium text-fg">
                    {p.laboratory}
                  </dd>
                </div>
              )}
              {p.specialty && (
                <div data-testid="student-phd-specialty-row">
                  <dt data-testid="student-phd-specialty-label" className="text-caption text-fg-muted">
                    {t('phd.field.specialty')}
                  </dt>
                  <dd data-testid="student-phd-specialty-value" dir="auto" className="font-medium text-fg">
                    {p.specialty}
                  </dd>
                </div>
              )}
              {p.started_on && (
                <div data-testid="student-phd-started-row">
                  <dt data-testid="student-phd-started-label" className="text-caption text-fg-muted">
                    {t('phd.field.startedOn')}
                  </dt>
                  <dd data-testid="student-phd-started-value" className="font-medium tabular-nums text-fg">
                    {fmt.date(p.started_on, 'medium')}
                  </dd>
                </div>
              )}
              {p.defended_on && (
                <div data-testid="student-phd-defended-row">
                  <dt data-testid="student-phd-defended-label" className="text-caption text-fg-muted">
                    {t('phd.field.defendedOn')}
                  </dt>
                  <dd data-testid="student-phd-defended-value" className="font-medium tabular-nums text-fg">
                    {fmt.date(p.defended_on, 'medium')}
                  </dd>
                </div>
              )}
            </dl>
            <div data-testid="student-phd-abstract-wrap" className="mt-4 border-t border-divider pt-3">
              <p data-testid="student-phd-abstract-label" className="mb-1 text-caption text-fg-muted">
                {t('phd.field.abstract')}
              </p>
              <p data-testid="student-phd-abstract" dir="auto" className="whitespace-pre-wrap text-body-sm text-fg">
                {p.abstract_md || t('phd.noAbstract')}
              </p>
            </div>
          </Card>

          <Card testId="student-phd-cosupervisors-card" as="section">
            <CardHeader testId="student-phd-cosupervisors-header" title={t('phd.cosupervisors.title')} className="mb-3" />
            {p.cosupervisors.length === 0 ? (
              <p data-testid="student-phd-cosupervisors-empty" className="text-body-sm text-fg-muted">
                {t('phd.cosupervisors.empty')}
              </p>
            ) : (
              <ul data-testid="student-phd-cosupervisors-list" className="flex flex-wrap gap-2">
                {p.cosupervisors.map((c) => (
                  <li key={c.professor_id} data-testid={`student-phd-cosupervisor-${c.professor_id}`}>
                    <Badge testId={`student-phd-cosupervisor-badge-${c.professor_id}`} tone="neutral" shape="tag">
                      {c.display_name}
                    </Badge>
                  </li>
                ))}
              </ul>
            )}
          </Card>

          <StudentPhdStagesCard phdId={p.id} />

          <StudentPhdReportsCard phdId={p.id} readOnly={!canComment} />

          <PhdDeliverablesCard side="student" phdId={p.id} readOnly={!canComment} />

          <StudentPhdCommentsCard phdId={p.id} canComment={canComment} />

          <PhdTimelineCard side="student" phdId={p.id} />
        </div>
      )}
    </StudentShell>
  )
}
