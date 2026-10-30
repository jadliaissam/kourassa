import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { SignedInShell } from '../app/SignedInShell'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { buttonClasses } from '../ui/button-styles'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { myOrgsQuery } from '../workspace/workspace-api'

const orgRoute = getRouteApi('/workspace/$orgId')

/**
 * /workspace when no org is active yet: the professor belongs to several (pick
 * one) or to none (an admin must invite them). One org redirects before this.
 */
export function WorkspaceHomePage() {
  const { t } = useI18n()
  const orgs = useQuery(myOrgsQuery).data ?? []
  return (
    <SignedInShell testId="pick-shell" nav={[]} activeId="">
      {orgs.length === 0 ? (
        <EmptyState testId="workspace-no-org" icon="building" title={t('workspace.noOrg.title')} description={t('workspace.noOrg.description')} />
      ) : (
        <>
          <PageHeader testId="workspace-pick-header" title={t('workspace.pick.title')} description={t('workspace.pick.description')} />
          <ul data-testid="workspace-pick-list" className="grid gap-3 sm:grid-cols-2">
            {orgs.map((o) => (
              <li key={o.id} data-testid={`workspace-pick-item-${o.slug}`}>
                <Link
                  data-testid={`workspace-pick-${o.slug}`}
                  to="/workspace/$orgId"
                  params={{ orgId: o.id }}
                  className={buttonClasses('secondary', 'md', 'h-auto w-full justify-start gap-3 px-4 py-4 text-start')}
                >
                  <Icon testId={`workspace-pick-${o.slug}-icon`} name="building" className="text-accent" />
                  <span data-testid={`workspace-pick-${o.slug}-name`} className="font-medium">
                    {o.name}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </>
      )}
    </SignedInShell>
  )
}

function useOrgName(orgId: string): string | undefined {
  return useQuery(myOrgsQuery).data?.find((o) => o.id === orgId)?.name
}

export function ClassesPage() {
  const { t } = useI18n()
  const { orgId } = orgRoute.useParams()
  return (
    <ProfessorShell orgId={orgId} active="classes">
      <PageHeader testId="classes-header" title={t('workspace.classes.title')} description={useOrgName(orgId)} />
      <div data-testid="classes-card" className="rounded-2xl border border-border bg-surface shadow-sm">
        <EmptyState testId="classes-empty" icon="classes" title={t('workspace.classes.empty')} description={t('workspace.classes.emptyHint')} />
      </div>
    </ProfessorShell>
  )
}

export function CoursesPage() {
  const { t } = useI18n()
  const { orgId } = orgRoute.useParams()
  return (
    <ProfessorShell orgId={orgId} active="courses">
      <PageHeader testId="courses-header" title={t('workspace.courses.title')} description={t('workspace.courses.description')} />
      <div data-testid="courses-card" className="rounded-2xl border border-border bg-surface shadow-sm">
        <EmptyState testId="courses-empty" icon="grades" title={t('workspace.courses.empty')} description={t('workspace.courses.emptyHint')} />
      </div>
    </ProfessorShell>
  )
}
