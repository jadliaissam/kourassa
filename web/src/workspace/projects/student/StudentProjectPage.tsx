// The student's page of one project: /home/projects/$projectId, one tab per
// concern, the tab in the URL. Spec: docs/specs/projects.md.
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { BackLink, FormError } from '../../../admin/period-ui'
import { unreadBadge } from '../../../app/chat-hooks'
import { StudentShell } from '../../../app/StudentShell'
import { meQuery } from '../../../auth/session'
import { useI18n } from '../../../i18n/i18n-context'
import { InfoBanner } from '../../../ui/InfoBanner'
import { SkeletonText } from '../../../ui/Skeleton'
import { ProjectChatCard } from '../../ProjectChatCard'
import {
  myProjectChatQuery,
  myProjectQuery,
  myProjectsQuery,
  PROJECT_TABS,
  projectError,
  type Project,
  type ProjectTab,
} from '../../projects-api'
import { ProjectHeader } from '../ProjectHeader'
import { ProjectTabs } from '../ProjectTabs'
import { StudentDetailsTab } from './StudentDetailsTab'
import { StudentMeetingsTab } from './StudentMeetingsTab'
import { StudentOverviewTab } from './StudentOverviewTab'
import { StudentPlanTab } from './StudentPlanTab'
import { StudentReportsTab } from './StudentReportsTab'

const detailRoute = getRouteApi('/home/projects/$projectId')

export function StudentProjectPage() {
  const { t } = useI18n()
  const { projectId } = detailRoute.useParams()
  const project = useQuery(myProjectQuery(projectId))
  const p = project.data

  // With this project as the only one, the list would open it again: no way
  // back to offer. Not known yet: no link; unreadable list: the link stays.
  const list = useInfiniteQuery(myProjectsQuery)
  const first = list.data?.pages[0]
  const only = list.data?.pages.length === 1 && !first!.next && first!.projects.length === 1 && first!.projects[0]!.id === projectId
  const showBack = !list.isPending && !(only && !project.isError)

  return (
    <StudentShell testId="student-project-shell" activeId="projects">
      {showBack && (
        <div data-testid="student-project-back-wrap" className="mb-3">
          <BackLink testId="student-project-back" to="/home/projects">
            {t('projects.studentBackToList')}
          </BackLink>
        </div>
      )}

      {project.isPending ? (
        <SkeletonText testId="student-project-loading" lines={6} />
      ) : !p ? (
        <FormError testId="student-project-error" message={t(projectError(project.error).key)} />
      ) : (
        // Keyed: another project starts with its own drafts and visited tabs.
        <StudentProjectView key={p.id} project={p} />
      )}
    </StudentShell>
  )
}

function StudentProjectView({ project: p }: { project: Project }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const tab: ProjectTab = detailRoute.useSearch().tab ?? 'overview'
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  // What the discussion tab shows, read here for its unread count. Reading it marks nothing.
  const chat = useQuery(myProjectChatQuery(p.id))
  const readOnly = Boolean(p.read_only || impersonating)

  const goTab = (id: string) =>
    void navigate({
      to: '/home/projects/$projectId',
      params: { projectId: p.id },
      search: { tab: id === 'overview' ? undefined : (id as ProjectTab) },
      replace: true,
    })
  // From inside a panel, which is about to hide: the focus goes to the tab.
  const openTab = (id: ProjectTab) => {
    document.querySelector<HTMLElement>(`[data-testid="student-project-tabs-tab-${id}"]`)?.focus()
    goTab(id)
  }

  const content = (id: ProjectTab) => {
    switch (id) {
      case 'overview':
        return <StudentOverviewTab project={p} onOpen={openTab} />
      case 'plan':
        return <StudentPlanTab projectId={p.id} readOnly={readOnly} />
      case 'meetings':
        return <StudentMeetingsTab projectId={p.id} />
      case 'reports':
        return <StudentReportsTab projectId={p.id} readOnly={readOnly} />
      case 'discussion':
        // Mounted but hidden marks nothing read.
        return <ProjectChatCard projectId={p.id} role="student" testIdPrefix="student-project-chat" active={tab === 'discussion'} />
      case 'details':
        return <StudentDetailsTab project={p} />
    }
  }

  return (
    <div data-testid="student-project-content" className="flex flex-col gap-4">
      <ProjectHeader testId="student-project" project={p} />

      {readOnly && (
        <InfoBanner testId="student-project-readonly-banner" tone="warning" live="none">
          {t('projects.readOnlyBanner')}
        </InfoBanner>
      )}

      <ProjectTabs
        testId="student-project-tabs"
        label={t('projects.tabs')}
        value={tab}
        onChange={goTab}
        tabs={PROJECT_TABS.map((id) => ({
          id,
          label: t(`projects.tab.${id}`),
          badge: id === 'discussion' ? unreadBadge(t, chat.data?.channel.unread ?? 0) : undefined,
          content: content(id),
        }))}
      />
    </div>
  )
}
