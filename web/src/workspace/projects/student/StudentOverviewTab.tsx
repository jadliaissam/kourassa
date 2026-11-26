// The student's overview tab: reads the plan, the meetings and the reports,
// and lists what awaits the student.
import { useQuery } from '@tanstack/react-query'
import { FormError } from '../../../admin/period-ui'
import { useI18n } from '../../../i18n/i18n-context'
import { useNow } from '../../../ui/useNow'
import {
  meetingError,
  milestoneError,
  myProjectMeetingsQuery,
  myProjectMilestonesQuery,
  myProjectReportsQuery,
  reportError,
  splitMeetings,
  type Project,
  type ProjectTab,
} from '../../projects-api'
import { ProjectOverview, type ProjectTodo } from '../ProjectOverview'
import { isMilestoneOverdue } from '../tones'

export function StudentOverviewTab({ project, onOpen }: { project: Project; onOpen: (tab: ProjectTab) => void }) {
  const { t } = useI18n()
  const milestones = useQuery(myProjectMilestonesQuery(project.id))
  const meetings = useQuery(myProjectMeetingsQuery(project.id))
  const reports = useQuery(myProjectReportsQuery(project.id))
  // A deadline or a meeting that passes while the page is open changes the page.
  const now = useNow([...(milestones.data ?? []).map((m) => m.due_at), ...(meetings.data ?? []).map((m) => m.scheduled_at)])

  const loading = milestones.isPending || meetings.isPending || reports.isPending

  const todos: ProjectTodo[] = []
  const latest = reports.data?.[0]
  // Feedback comes newest first; a plain comment does not lift a revision request.
  if (latest && latest.feedback.find((fb) => fb.status !== 'commented')?.status === 'needs_revision') {
    todos.push({ id: `revision-${latest.id}`, tab: 'reports', text: t('projects.overviewTab.todoRevision', { rev: latest.rev }) })
  }
  for (const m of milestones.data ?? []) {
    if (isMilestoneOverdue(m, now)) {
      todos.push({ id: `milestone-${m.id}`, tab: 'plan', text: t('projects.overviewTab.todoMilestone', { title: m.title }) })
    }
  }
  if (reports.data?.length === 0 && project.state === 'active') {
    todos.push({ id: 'first-report', tab: 'reports', text: t('projects.overviewTab.todoFirstReport') })
  }

  return (
    <div data-testid="student-project-overview-tab" className="flex flex-col gap-3">
      {milestones.isError && <FormError testId="student-project-overview-milestones-error" message={t(milestoneError(milestones.error).key)} />}
      {meetings.isError && <FormError testId="student-project-overview-meetings-error" message={t(meetingError(meetings.error).key)} />}
      {reports.isError && <FormError testId="student-project-overview-reports-error" message={t(reportError(reports.error).key)} />}
      <ProjectOverview
        testId="student-project-overview"
        loading={loading}
        todos={project.read_only ? null : todos}
        todosComplete={Boolean(milestones.data && meetings.data && reports.data)}
        nextMeeting={meetings.data ? splitMeetings(meetings.data, now).upcoming[0] : null}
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
