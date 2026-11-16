import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useMemo, useSyncExternalStore, type ReactNode } from 'react'
import { profileQuery } from '../auth/profile-api'
import { meQuery, type Account } from '../auth/session'
import { DEFAULT_TIME_ZONE } from '../i18n/format'
import { TimeZoneStatusContext } from '../i18n/time-zone'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { myOrgsQuery } from '../workspace/workspace-api'

/**
 * The zone of the signed-in account's own data (ROADMAP 2.9 rule 13, M7-T09):
 * its active org's, from `/app/me` (`active_org_timezone`, read whatever the
 * org's state: an archived org's data is still shown). An account answer
 * without it falls back to a professor's org list or a student's profile.
 * Null while it loads, or for a professor with no active org; a failed load
 * is told through TimeZoneStatusContext (the screens offer a retry).
 * The platform admin has no org: the console reads in the platform's zone
 * (the default), each org's rows and pages in that org's. Signed out: the
 * default. A page below may set its own zone (a student's class page: the
 * class's org, ClassTimeZone).
 */
export function AccountTimeZone({ children }: { children: ReactNode }) {
  const qc = useQueryClient()
  const me = useCachedAccount()
  const fromMe = me?.active_org_timezone
  const fallback = fromMe == null && Boolean(me?.active_org_id)
  const orgs = useQuery({ ...myOrgsQuery, enabled: fallback && me?.kind === 'professor' })
  const profile = useQuery({ ...profileQuery, enabled: fallback && me?.kind === 'student' })
  let zone: string | null | undefined
  let failed = false
  if (me?.kind === 'professor' || me?.kind === 'student') {
    if (fromMe) zone = fromMe
    else if (!me.active_org_id) zone = null
    else {
      const q = me.kind === 'professor' ? orgs : profile
      zone = me.kind === 'professor' ? orgs.data?.find((o) => o.id === me.active_org_id)?.timezone : profile.data?.timezone
      // Loaded without the zone (the org not listed) or not loaded at all.
      failed = !zone && (q.isError || q.isSuccess)
    }
  } else {
    // Signed out, or the platform admin's console.
    zone = DEFAULT_TIME_ZONE
  }
  const status = useMemo(
    () => ({
      failed,
      retry: () => {
        void qc.invalidateQueries({ queryKey: meQuery.queryKey, exact: true })
        void qc.invalidateQueries({ queryKey: myOrgsQuery.queryKey })
        void qc.invalidateQueries({ queryKey: profileQuery.queryKey })
      },
    }),
    [failed, qc],
  )
  return (
    <TimeZoneStatusContext.Provider value={status}>
      <TimeZoneProvider timeZone={zone}>{children}</TimeZoneProvider>
    </TimeZoneStatusContext.Provider>
  )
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
