// Student projects & internships screens (M12-T01b):
// - /home/projects: linked projects list with cursor pagination.
// - /home/projects/$projectId: project overview, supervisor, teammates (names only, no PII), read-only notice.
// Spec: docs/specs/projects.md.
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { BackLink, FormError } from '../admin/period-ui'
import { StudentShell } from '../app/StudentShell'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge, StatusPill, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { InfoBanner } from '../ui/InfoBanner'
import { SkeletonText } from '../ui/Skeleton'
import {
  myProjectQuery,
  myProjectsQuery,
  projectError,
  type ProjectKind,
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
