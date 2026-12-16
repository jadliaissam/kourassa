import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { useChatNavBadge } from '../app/chat-hooks'
import { HeaderSearch, PhoneSearchButton } from '../app/HeaderSearch'
import { SignedInShell } from '../app/SignedInShell'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { MediaImage } from '../ui/MediaImage'
import { Menu, MenuItem } from '../ui/Menu'
import { PendingInvites } from './PendingInvites'
import { myOrgsQuery } from './workspace-api'

/** `search` is the search page: it highlights no entry. */
export type WorkspaceSection = 'classes' | 'calendar' | 'courses' | 'rubrics' | 'projects' | 'phd' | 'surveys' | 'search'

/** SignedInShell for professors (with the search of UX1-T02): Classes · Calendar (M7-T05a) · Courses · Rubrics (owner decision D3) · Projects (M12-T01b), and the org button. */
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
        { id: 'projects', label: t('nav.projects'), href: `/workspace/${orgId}/projects`, icon: 'folder' },
        { id: 'phd', label: t('nav.phd'), href: `/workspace/${orgId}/phd`, icon: 'award' },
        { id: 'surveys', label: t('nav.surveys'), href: `/workspace/${orgId}/surveys`, icon: 'stats' },
      ]}
      activeId={active}
      headerStart={<HeaderOrg testId="prof-shell-topbar-org" orgId={orgId} />}
      search={<HeaderSearch testId="prof-shell-topbar-search" orgId={orgId} />}
      actionsStart={<PhoneSearchButton testId="prof-shell-topbar-search-open" orgId={orgId} />}
    >
      <PendingInvites testId="prof-shell-invites" />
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

/**
 * Main's org button: h36 r10, a building icon and the org's name (cut with an
 * ellipsis from 768px). On phones the bar has no room for the name beside the
 * search icon and the controls at 360px: the button is the icon (and the
 * chevron of a switcher) and the name is its accessible name.
 */
const orgButton = 'inline-flex h-9 min-w-0 items-center gap-2 rounded-md border border-border bg-surface px-3 text-body-sm font-medium text-fg md:max-w-72'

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
      <MediaImage
        testId={`${testId}-logo`}
        url={current.logo_url}
        queryKey={myOrgsQuery.queryKey}
        className="size-5 rounded-xs"
        fallback={<Icon testId={`${testId}-icon`} name="building" size={16} />}
      />
      <span data-testid={`${testId}-name`} className="truncate max-md:sr-only">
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
            <MediaImage testId={`${testId}-option-${o.id}-logo`} url={o.logo_url} queryKey={myOrgsQuery.queryKey} className="size-5 rounded-xs" />
            <span data-testid={`${testId}-option-${o.id}-name`} className="truncate">
              {o.name}
            </span>
          </MenuItem>
        ))
      }
    </Menu>
  )
}
