import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { SignedInShell } from '../app/SignedInShell'
import { useI18n } from '../i18n/i18n-context'
import { Select } from '../ui/Select'
import { myOrgsQuery } from './workspace-api'

export type WorkspaceSection = 'classes' | 'courses'

/** SignedInShell for professors: Classes · Courses, and the org switcher when they belong to 2+ orgs. */
export function ProfessorShell({ orgId, active, children }: { orgId: string; active: WorkspaceSection; children: ReactNode }) {
  const { t } = useI18n()
  return (
    <SignedInShell
      testId="prof-shell"
      nav={[
        { id: 'classes', label: t('nav.classes'), href: `/workspace/${orgId}`, icon: 'classes' },
        { id: 'courses', label: t('nav.courses'), href: `/workspace/${orgId}/courses`, icon: 'grades' },
      ]}
      activeId={active}
      footerExtra={(place) => <OrgSwitcher testId={`prof-shell-${place}-org`} orgId={orgId} />}
    >
      {children}
    </SignedInShell>
  )
}

/** Shown only with two or more orgs. Choosing one opens its workspace; the route switches the session. */
export function OrgSwitcher({ testId, orgId }: { testId: string; orgId: string }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const orgs = useQuery(myOrgsQuery).data ?? []
  if (orgs.length < 2) return null
  return (
    <div data-testid={`${testId}-wrap`} className="px-1">
      <Select
        testId={testId}
        label={t('workspace.org')}
        value={orgId}
        onChange={(e) => void navigate({ to: '/workspace/$orgId', params: { orgId: e.target.value } })}
        options={orgs.map((o) => ({ value: o.id, label: o.name }))}
      />
    </div>
  )
}
