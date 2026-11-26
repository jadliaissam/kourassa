// The professor's page of one project: /workspace/$orgId/projects/$projectId,
// one tab per concern, the tab in the URL. Spec: docs/specs/projects.md.
import { useQuery } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { BackLink, FormError } from '../../admin/period-ui'
import { unreadBadge } from '../../app/chat-hooks'
import { meQuery } from '../../auth/session'
import { useI18n } from '../../i18n/i18n-context'
import { Button } from '../../ui/Button'
import { InfoBanner } from '../../ui/InfoBanner'
import { SkeletonText } from '../../ui/Skeleton'
import { ProfessorShell } from '../ProfessorShell'
import { ProjectChatCard } from '../ProjectChatCard'
import {
  MAX_PROJECT_STUDENTS,
  PROJECT_TABS,
  projectChatQuery,
  projectError,
  projectQuery,
  type Project,
  type ProjectTab,
} from '../projects-api'
import { DetailsTab } from './DetailsTab'
import { MeetingsTab } from './MeetingsTab'
import { OverviewTab } from './OverviewTab'
import { PlanTab } from './PlanTab'
import { ProjectHeader } from './ProjectHeader'
import { ProjectTabs } from './ProjectTabs'
import { ReportsTab } from './ReportsTab'

const detailRoute = getRouteApi('/workspace/$orgId/projects/$projectId')

export function ProjectPage() {
  const { t } = useI18n()
  const { orgId, projectId } = detailRoute.useParams()
  const project = useQuery(projectQuery(projectId))
  const p = project.data

  return (
    <ProfessorShell orgId={orgId} active="projects">
      <div data-testid="project-back-wrap" className="mb-3">
        <BackLink testId="project-back" to="/workspace/$orgId/projects" params={{ orgId }}>
          {t('projects.backToList')}
        </BackLink>
      </div>

      {project.isPending ? (
        <SkeletonText testId="project-loading" lines={6} />
      ) : !p ? (
        <FormError testId="project-error" message={t(projectError(project.error).key)} />
      ) : (
        // Keyed: another project starts with its own drafts and visited tabs.
        <ProjectView key={p.id} orgId={orgId} project={p} />
      )}
    </ProfessorShell>
  )
}

function ProjectView({ orgId, project: p }: { orgId: string; project: Project }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const tab: ProjectTab = detailRoute.useSearch().tab ?? 'overview'
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  // What the discussion tab shows, read here for its unread count. Reading it marks nothing.
  const chat = useQuery(projectChatQuery(p.id))
  const isArchived = p.state === 'archived'
  const readOnly = Boolean(p.read_only || impersonating)

  const goTab = (id: string) =>
    void navigate({
      to: '/workspace/$orgId/projects/$projectId',
      params: { orgId, projectId: p.id },
      search: { tab: id === 'overview' ? undefined : (id as ProjectTab) },
      replace: true,
    })
  // From inside a panel, which is about to hide: the focus goes to the tab.
  const openTab = (id: ProjectTab) => {
    document.querySelector<HTMLElement>(`[data-testid="project-tabs-tab-${id}"]`)?.focus()
    goTab(id)
  }

  const content = (id: ProjectTab) => {
    switch (id) {
      case 'overview':
        return <OverviewTab projectId={p.id} closed={p.read_only} onOpen={openTab} />
      case 'plan':
        return <PlanTab projectId={p.id} readOnly={readOnly} />
      case 'meetings':
        return <MeetingsTab projectId={p.id} readOnly={readOnly} />
      case 'reports':
        return <ReportsTab projectId={p.id} readOnly={readOnly} />
      case 'discussion':
        // Mounted but hidden marks nothing read.
        return <ProjectChatCard projectId={p.id} role="professor" testIdPrefix="project-chat" active={tab === 'discussion'} />
      case 'details':
        return <DetailsTab orgId={orgId} project={p} readOnly={readOnly} impersonating={impersonating} />
    }
  }

  return (
    <div data-testid="project-content" className="flex flex-col gap-4">
      <ProjectHeader
        testId="project"
        project={p}
        studentsAction={
          !readOnly &&
          p.students.length < MAX_PROJECT_STUDENTS && (
            <Button testId="project-header-add-student" variant="ghost" size="sm" icon="plus" onClick={() => openTab('details')}>
              {t('projects.students.addToProject')}
            </Button>
          )
        }
      />

      {readOnly && (
        <InfoBanner testId="project-readonly-banner" tone="warning" live="none">
          {isArchived ? t('projects.readOnlyArchived') : t('projects.readOnlyBanner')}
        </InfoBanner>
      )}

      <ProjectTabs
        testId="project-tabs"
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
