// The professor's overview tab: reads the plan, the meetings and the reports,
// and lists what awaits her.
import { useQuery } from '@tanstack/react-query'
import { FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { useNow } from '../../ui/useNow'
import {
  meetingError,
  milestoneError,
  projectMeetingsQuery,
  projectMilestonesQuery,
  projectReportsQuery,
  reportError,
  splitMeetings,
  type ProjectTab,
} from '../projects-api'
import { ProjectOverview, type ProjectTodo } from './ProjectOverview'
import { isMilestoneOverdue } from './tones'

export function OverviewTab({ projectId, closed, onOpen }: { projectId: string; closed: boolean; onOpen: (tab: ProjectTab) => void }) {
  const { t } = useI18n()
  const milestones = useQuery(projectMilestonesQuery(projectId))
  const meetings = useQuery(projectMeetingsQuery(projectId))
  const reports = useQuery(projectReportsQuery(projectId))
  // A deadline or a meeting that passes while the page is open joins the list.
  const now = useNow([...(milestones.data ?? []).map((m) => m.due_at), ...(meetings.data ?? []).map((m) => m.scheduled_at)])

  const loading = milestones.isPending || meetings.isPending || reports.isPending
  const groups = splitMeetings(meetings.data ?? [], now)
  const latest = reports.data?.[0]

  const todos: ProjectTodo[] = []
  if (latest && latest.feedback.length === 0) {
    todos.push({ id: `report-${latest.id}`, tab: 'reports', text: t('projects.overviewTab.todoReport', { rev: latest.rev }) })
  }
  for (const m of milestones.data ?? []) {
    if (isMilestoneOverdue(m, now)) {
      todos.push({ id: `milestone-${m.id}`, tab: 'plan', text: t('projects.overviewTab.todoMilestone', { title: m.title }) })
    }
  }
  for (const m of groups.past) {
    if (m.state === 'scheduled') {
      todos.push({ id: `meeting-${m.id}`, tab: 'meetings', text: t('projects.overviewTab.todoMeeting', { title: m.title }) })
    }
  }

  return (
    <div data-testid="project-overview-tab" className="flex flex-col gap-3">
      {milestones.isError && <FormError testId="project-overview-milestones-error" message={t(milestoneError(milestones.error).key)} />}
      {meetings.isError && <FormError testId="project-overview-meetings-error" message={t(meetingError(meetings.error).key)} />}
      {reports.isError && <FormError testId="project-overview-reports-error" message={t(reportError(reports.error).key)} />}
      <ProjectOverview
        testId="project-overview"
        loading={loading}
        todos={closed ? null : todos}
        todosComplete={Boolean(milestones.data && meetings.data && reports.data)}
        nextMeeting={meetings.data ? groups.upcoming[0] : null}
        milestones={
          milestones.data
            ? { done: milestones.data.filter((m) => m.status === 'done').length, total: milestones.data.length }
            : null
        }
        onOpen={onOpen}
      />
    </div>
  )
}
