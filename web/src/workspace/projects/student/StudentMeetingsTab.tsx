// The student's meetings tab: upcoming then past, read only.
import { useQuery } from '@tanstack/react-query'
import { FormError } from '../../../admin/period-ui'
import { useI18n } from '../../../i18n/i18n-context'
import { useFormat } from '../../../i18n/time-zone'
import { Badge, StatusPill } from '../../../ui/Badge'
import { Card, CardHeader } from '../../../ui/Card'
import { SkeletonText } from '../../../ui/Skeleton'
import { MeetingSections } from '../../MeetingSections'
import { meetingError, myProjectMeetingsQuery } from '../../projects-api'
import { MarkdownText } from '../MarkdownText'
import { MEETING_TONE } from '../tones'

export function StudentMeetingsTab({ projectId }: { projectId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const list = useQuery(myProjectMeetingsQuery(projectId))
  const meetings = list.data ?? []

  return (
    <Card testId="student-project-meetings-card" as="section">
      <CardHeader testId="student-project-meetings-header" title={t('projects.meetings.title')} className="mb-4" />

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
                <span data-testid={`student-project-meeting-title-${m.id}`} dir="auto" className="min-w-0 break-words font-medium text-fg">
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
                  <MarkdownText testId={`student-project-meeting-agenda-${m.id}`} source={m.agenda_md} />
                </div>
              )}
              {m.minutes_md && (
                <div data-testid={`student-project-meeting-minutes-wrap-${m.id}`} className="space-y-0.5 pt-1">
                  <p data-testid={`student-project-meeting-minutes-label-${m.id}`} className="text-caption font-medium text-fg-muted">
                    {t('projects.meetings.minutesLabel')}
                  </p>
                  <MarkdownText testId={`student-project-meeting-minutes-${m.id}`} source={m.minutes_md} />
                </div>
              )}
            </li>
          )}
        </MeetingSections>
      )}
    </Card>
  )
}
