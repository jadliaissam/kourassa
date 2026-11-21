import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { useChatNavBadge } from '../app/chat-hooks'
import { SignedInShell } from '../app/SignedInShell'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { Menu, MenuItem } from '../ui/Menu'
import { myOrgsQuery } from './workspace-api'

export type WorkspaceSection = 'classes' | 'calendar' | 'courses' | 'rubrics'

/** SignedInShell for professors: Classes · Calendar (M7-T05a) · Courses · Rubrics (owner decision D3), and the org button. */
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
      headerStart={<HeaderOrg testId="prof-shell-topbar-org" orgId={orgId} />}
    >
      {children}
    </SignedInShell>
  )
}

function useOrgSwitch(orgId: string) {
  const navigate = useNavigate()
  const orgs = useQuery(myOrgsQuery).data ?? []
  // A read-only impersonation cannot switch orgs (the server refuses): the name stays, as a plain label.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  return {
    orgs,
    current: orgs.find((o) => o.id === orgId),
    canSwitch: !impersonating && orgs.length >= 2,
    go: (id: string) => void navigate({ to: '/workspace/$orgId', params: { orgId: id } }),
  }
}

/** Main's org button: h36 r10, a building icon and the org's name (cut with an ellipsis on phones). */
const orgButton = 'inline-flex h-9 min-w-0 max-w-36 items-center gap-2 rounded-md border border-border bg-surface px-3 text-body-sm font-medium text-fg md:max-w-72'

/**
 * The header's org button: always the current org's name. With two or more
 * orgs it opens a menu of them (choosing one opens its workspace); with one,
 * or during an impersonation, it is a plain label.
 */
function HeaderOrg({ testId, orgId }: { testId: string; orgId: string }) {
  const { t } = useI18n()
  const { orgs, current, canSwitch, go } = useOrgSwitch(orgId)
  if (!current) return null
  const face = (
    <>
      <Icon testId={`${testId}-icon`} name="building" size={16} />
      <span data-testid={`${testId}-name`} className="truncate">
        {current.name}
      </span>
    </>
  )
  if (!canSwitch) {
    return (
      <span data-testid={`${testId}-label`} className={orgButton}>
        {face}
      </span>
    )
  }
  return (
    <Menu
      testId={testId}
      label={`${t('workspace.org')} : ${current.name}`}
      align="start"
      triggerClassName={cn(orgButton, 'rounded-md hover:border-border-strong hover:bg-surface-subtle')}
      trigger={
        <>
          {face}
          <Icon testId={`${testId}-chevron`} name="chevronDown" size={14} className="text-fg-muted" />
        </>
      }
    >
      {(close) =>
        orgs.map((o) => (
          <MenuItem key={o.id} testId={`${testId}-option-${o.id}`} checked={o.id === orgId} close={close} onSelect={() => go(o.id)}>
            <span data-testid={`${testId}-option-${o.id}-name`} className="truncate">
              {o.name}
            </span>
          </MenuItem>
        ))
      }
    </Menu>
  )
}
