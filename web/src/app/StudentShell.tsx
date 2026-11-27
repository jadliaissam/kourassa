import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { NavItem } from '../layouts/AppShell'
import { MediaImage } from '../ui/MediaImage'
import { myPhdRecordsQuery } from '../workspace/phd-api'
import { myProjectsQuery } from '../workspace/projects-api'
import { useChatNavBadge } from './chat-hooks'
import { SignedInShell } from './SignedInShell'

/** The student's tabs (M1-T06): Classes · Grades · Calendar (M7-T05a) · Projects (M12-T01b) · PhD (M13-T01b) · Me. */
export type StudentTab = 'classes' | 'grades' | 'calendar' | 'projects' | 'phd' | 'me'

/**
 * How long the navigation trusts the cached lists (PX-T07), so that changing
 * page does not read them again. The list pages keep their own freshness.
 */
const NAV_STALE_MS = 5 * 60_000

/**
 * The student app shell (M1-T06): the bottom nav Classes · Grades · Calendar · Projects · PhD · Me
 * (Projects and PhD only for a student who has one, PX-T07) on
 * phones (mirrored in RTL by the grid), the same items in the icon rail from
 * 768px. Me is the account page until M1-T07 adds the profile.
 * Spec: docs/specs/web-app.md.
 */
export function StudentShell({ testId, activeId, children }: { testId: string; activeId: StudentTab; children: ReactNode }) {
  const { t } = useI18n()
  // The chat's unread messages over the student's classes (M8-T05b).
  const unread = useChatNavBadge()
  // Read from the cache: the header's account menu keeps it.
  const orgLogo = useQuery({ ...meQuery, enabled: false }).data?.active_org_logo_url
  // The list pages' own queries and cache (PX-T07). A failed read is not tried
  // again on every page (retryOnMount), so the tabs do not come and go.
  const projects = useInfiniteQuery({ ...myProjectsQuery, staleTime: NAV_STALE_MS, retryOnMount: false })
  const phds = useInfiniteQuery({ ...myPhdRecordsQuery, staleTime: NAV_STALE_MS, retryOnMount: false })
  // The tab of the page being viewed always shows, whatever the list says.
  const showProjects = activeId === 'projects' || Boolean(projects.data?.pages.some((page) => page.projects.length > 0))
  const showPhd = activeId === 'phd' || Boolean(phds.data?.pages.some((page) => page.phds.length > 0))
  const items: (NavItem | false)[] = [
    { id: 'classes', label: t('nav.classes'), href: '/home', icon: 'classes', badge: unread },
    { id: 'grades', label: t('nav.grades'), href: '/home/grades', icon: 'grades' },
    { id: 'calendar', label: t('nav.calendar'), href: '/home/calendar', icon: 'calendar' },
    showProjects && { id: 'projects', label: t('nav.projects'), href: '/home/projects', icon: 'folder' },
    showPhd && { id: 'phd', label: t('nav.phd'), href: '/home/phd', icon: 'award' },
    { id: 'me', label: t('nav.me'), href: '/account', icon: 'me' },
  ]
  const nav = items.filter((item) => item !== false)
  return (
    <SignedInShell
      testId={testId}
      nav={nav}
      activeId={activeId}
      headerStart={orgLogo && <MediaImage testId={`${testId}-topbar-org-logo`} url={orgLogo} queryKey={meQuery.queryKey} className="size-8" />}
    >
      {children}
    </SignedInShell>
  )
}
