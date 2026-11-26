// Student projects & internships (M12-T01b): /home/projects, the linked
// projects with their attention flags (those needing action first) and cursor
// pagination. With exactly one, it opens directly. The
// project's page is in workspace/projects/student/. Spec: docs/specs/projects.md.
import { useInfiniteQuery } from '@tanstack/react-query'
import { Link, Navigate } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { StudentShell } from '../app/StudentShell'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Badge, StatusPill } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { myProjectsQuery, projectError } from '../workspace/projects-api'
import { byAttention } from '../workspace/projects/attention-order'
import { StudentAttentionFlags } from '../workspace/projects/ListAttention'
import { ProjectDates } from '../workspace/projects/ProjectDates'
import { KIND_TONE, STATE_TONE } from '../workspace/projects/tones'

export function StudentProjectsPage() {
  const { t } = useI18n()
  const list = useInfiniteQuery(myProjectsQuery)
  const items = byAttention(list.data?.pages.flatMap((p) => p.projects) ?? [])
  // The only project (no further page) opens in place of the list. Decided on a
  // fresh read, not on a cached list that is being read again.
  const only = items.length === 1 && !list.hasNextPage && !list.isError ? items[0]! : null
  if (only && !list.isFetching) return <Navigate to="/home/projects/$projectId" params={{ projectId: only.id }} replace />

  return (
    <StudentShell testId="student-projects-shell" activeId="projects">
      <PageHeader
        testId="student-projects-header"
        title={t('projects.studentTitle')}
        description={t('projects.studentDescription')}
      />
      {list.isPending || only ? (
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
                  <StudentAttentionFlags testId="student-projects" id={p.id} attention={p.attention} />
                  {(p.company_name || p.starts_on || p.ends_on) && (
                    <div data-testid={`student-projects-meta-${p.id}`} className="mt-auto flex flex-wrap items-center gap-x-3 gap-y-1 text-caption text-fg-muted">
                      {p.company_name && (
                        <span data-testid={`student-projects-company-${p.id}`} dir="auto">
                          {p.company_name}
                        </span>
                      )}
                      <ProjectDates testId={`student-projects-dates-${p.id}`} startsOn={p.starts_on} endsOn={p.ends_on} />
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
