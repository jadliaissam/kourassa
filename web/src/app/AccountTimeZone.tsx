import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useSyncExternalStore, type ReactNode } from 'react'
import { profileQuery } from '../auth/profile-api'
import { meQuery, type Account } from '../auth/session'
import { DEFAULT_TIME_ZONE } from '../i18n/format'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { myOrgsQuery } from '../workspace/workspace-api'

/**
 * The zone of the signed-in account's own data (ROADMAP 2.9 rule 13, M7-T09):
 * a professor's active org (the org switcher changes it), a student's org
 * (one account per org), null while it loads (or a professor with no active
 * org). The platform admin has no org: the console reads in the platform's
 * zone (the default), an org's pages in that org's (OrgPage, InvitesPage).
 * Signed out: the default. A page below may set its own zone (a student's
 * class page: the class's org, ClassTimeZone).
 */
export function AccountTimeZone({ children }: { children: ReactNode }) {
  const me = useCachedAccount()
  const orgs = useQuery({ ...myOrgsQuery, enabled: me?.kind === 'professor' })
  const profile = useQuery({ ...profileQuery, enabled: me?.kind === 'student' })
  let zone: string | null | undefined
  switch (me?.kind) {
    case 'professor':
      zone = me.active_org_id ? orgs.data?.find((o) => o.id === me.active_org_id)?.timezone : null
      break
    case 'student':
      zone = profile.data?.timezone
      break
    default:
      // Signed out, or the platform admin's console.
      zone = DEFAULT_TIME_ZONE
  }
  return <TimeZoneProvider timeZone={zone}>{children}</TimeZoneProvider>
}

/**
 * The signed-in account as cached, without observing the query: the routes
 * load it, and an observer here (above the router, mounted twice under
 * StrictMode) would cancel their fetch on its first unmount.
 */
function useCachedAccount(): Account | null | undefined {
  const qc = useQueryClient()
  const subscribe = useCallback((onChange: () => void) => qc.getQueryCache().subscribe(onChange), [qc])
  return useSyncExternalStore(subscribe, () => qc.getQueryData<Account | null>(meQuery.queryKey))
}
