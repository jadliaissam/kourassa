import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { useChatNavBadge } from '../app/chat-hooks'
import { SignedInShell } from '../app/SignedInShell'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { myOrgsQuery } from './workspace-api'

export type WorkspaceSection = 'classes' | 'calendar' | 'courses' | 'rubrics'

/** SignedInShell for professors: Classes · Calendar (M7-T05a) · Courses · Rubrics, and the org switcher when they belong to 2+ orgs. */
export function ProfessorShell({ orgId, active, children }: { orgId: string; active: WorkspaceSection; children: ReactNode }) {
  const { t } = useI18n()
  // The chat's unread messages over the professor's classes (M8-T05b).
  const unread = useChatNavBadge()
  return (
    <SignedInShell
      testId="prof-shell"
      nav={[
        { id: 'classes', label: t('nav.classes'), href: `/workspace/${orgId}`, icon: 'classes', badge: unread },
        { id: 'calendar', label: t('nav.calendar'), href: `/workspace/${orgId}/calendar`, icon: 'calendar' },
        { id: 'courses', label: t('nav.courses'), href: `/workspace/${orgId}/courses`, icon: 'fileText' },
        { id: 'rubrics', label: t('nav.rubrics'), href: `/workspace/${orgId}/rubrics`, icon: 'clipboardCheck' },
      ]}
      activeId={active}
      headerStart={<HeaderOrgSwitcher testId="prof-shell-topbar-org" orgId={orgId} />}
      drawerExtra={<OrgSwitcher testId="prof-shell-drawer-org" orgId={orgId} />}
    >
      {children}
    </SignedInShell>
  )
}

function useOrgSwitch() {
  const navigate = useNavigate()
  const orgs = useQuery(myOrgsQuery).data ?? []
  // A read-only impersonation cannot switch orgs (the server refuses): no switcher.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  return { orgs: impersonating ? [] : orgs, go: (id: string) => void navigate({ to: '/workspace/$orgId', params: { orgId: id } }) }
}

/** The header's compact switcher (tablets and laptops), shown only with two or more orgs. */
function HeaderOrgSwitcher({ testId, orgId }: { testId: string; orgId: string }) {
  const { t } = useI18n()
  const { orgs, go } = useOrgSwitch()
  if (orgs.length < 2) return null
  return (
    <label data-testid={`${testId}-wrap`} className="relative hidden min-w-0 items-center sm:flex">
      <Icon testId={`${testId}-icon`} name="building" className="pointer-events-none absolute start-2.5 size-4 text-fg-muted" />
      <select
        data-testid={testId}
        aria-label={t('workspace.org')}
        value={orgId}
        onChange={(e) => go(e.target.value)}
        className={cn(
          'min-h-9 max-w-56 cursor-pointer appearance-none truncate rounded-lg border border-border bg-surface ps-8 pe-3 text-sm font-medium text-fg shadow-xs',
          'transition-[border-color,box-shadow] duration-150 hover:border-fg-muted/40 focus-visible:border-ring focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none',
        )}
      >
        {orgs.map((o) => (
          <option key={o.id} data-testid={`${testId}-option-${o.id}`} value={o.id}>
            {o.name}
          </option>
        ))}
      </select>
    </label>
  )
}

/** The full switcher for the phone drawer; shown only with two or more orgs. Choosing one opens its workspace. */
export function OrgSwitcher({ testId, orgId }: { testId: string; orgId: string }) {
  const { t } = useI18n()
  const { orgs, go } = useOrgSwitch()
  if (orgs.length < 2) return null
  return (
    <div data-testid={`${testId}-wrap`} className="px-1">
      <Select
        testId={testId}
        label={t('workspace.org')}
        value={orgId}
        onChange={(e) => go(e.target.value)}
        options={orgs.map((o) => ({ value: o.id, label: o.name }))}
      />
    </div>
  )
}
