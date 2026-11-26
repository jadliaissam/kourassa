// The student's plan tab: compact rows, the status changed in place.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../../../admin/period-ui'
import { useI18n } from '../../../i18n/i18n-context'
import { useFormat } from '../../../i18n/time-zone'
import { Badge, StatusPill } from '../../../ui/Badge'
import { Card, CardHeader } from '../../../ui/Card'
import { Select } from '../../../ui/Select'
import { SkeletonText } from '../../../ui/Skeleton'
import { useToast } from '../../../ui/toast-context'
import {
  MILESTONE_STATUSES,
  milestoneError,
  myProjectMilestonesQuery,
  updateMyProjectMilestoneStatus,
  type MilestoneStatus,
} from '../../projects-api'
import { ExpandButton } from '../ExpandButton'
import { MarkdownText } from '../MarkdownText'
import { isMilestoneOverdue, MILESTONE_TONE } from '../tones'

export function StudentPlanTab({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const list = useQuery(myProjectMilestonesQuery(projectId))
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})

  const setStatus = useMutation({
    mutationFn: ({ id, status }: { id: string; status: MilestoneStatus }) => updateMyProjectMilestoneStatus(qc, projectId, id, status),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.milestones.statusSaved') })
    },
  })

  const milestones = list.data ?? []

  return (
    <Card testId="student-project-milestones-card" as="section">
      <CardHeader testId="student-project-milestones-header" title={t('projects.milestones.title')} className="mb-4" />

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
          {milestones.map((m) => (
            <li key={m.id} data-testid={`student-project-milestone-${m.id}`} className="flex flex-col gap-1 py-2 first:pt-0 last:pb-0">
              <div data-testid={`student-project-milestone-line-${m.id}`} className="flex flex-wrap items-center justify-between gap-2">
                <div data-testid={`student-project-milestone-info-${m.id}`} className="min-w-0 flex-1 basis-48">
                  <div data-testid={`student-project-milestone-head-${m.id}`} className="flex flex-wrap items-center gap-2">
                    <span data-testid={`student-project-milestone-title-${m.id}`} dir="auto" className="min-w-0 break-words font-medium text-fg">
                      {m.title}
                    </span>
                    {isMilestoneOverdue(m) && (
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
                </div>
                <div data-testid={`student-project-milestone-status-wrap-${m.id}`} className="shrink-0">
                  {readOnly ? (
                    <StatusPill testId={`student-project-milestone-status-${m.id}`} tone={MILESTONE_TONE[m.status]}>
                      {t(`projects.milestones.status.${m.status}`)}
                    </StatusPill>
                  ) : (
                    <Select
                      variant="chip"
                      testId={`student-project-milestone-status-select-${m.id}`}
                      label={t('projects.milestones.statusOf', { title: m.title })}
                      value={m.status}
                      options={MILESTONE_STATUSES.map((s) => ({ value: s, label: t(`projects.milestones.status.${s}`) }))}
                      disabled={setStatus.isPending && setStatus.variables?.id === m.id}
                      onChange={(e) => setStatus.mutate({ id: m.id, status: e.target.value as MilestoneStatus })}
                    />
                  )}
                </div>
              </div>
              {m.description_md && (
                <div data-testid={`student-project-milestone-details-${m.id}`} className="flex flex-col items-start gap-1">
                  <ExpandButton
                    testId={`student-project-milestone-toggle-${m.id}`}
                    open={Boolean(expanded[m.id])}
                    label={expanded[m.id] ? t('projects.milestones.hideDescription') : t('projects.milestones.showDescription')}
                    onToggle={() => setExpanded((prev) => ({ ...prev, [m.id]: !prev[m.id] }))}
                  />
                  {expanded[m.id] && <MarkdownText testId={`student-project-milestone-description-${m.id}`} source={m.description_md} />}
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}
