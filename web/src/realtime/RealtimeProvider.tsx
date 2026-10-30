import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useState, useSyncExternalStore, type ReactNode } from 'react'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { SocketClient } from './socket'
import { SocketContext, useSocketState } from './socket-context'

/** How long the socket stays offline before the banner shows: a deploy's quick reconnect does not flash it. */
export const OFFLINE_BANNER_DELAY_MS = 1000

/** Runs the socket while someone is signed in (restarted for another account) and shows the offline banner. */
export function RealtimeProvider({ socket, children }: { socket: SocketClient; children: ReactNode }) {
  const queryClient = useQueryClient()
  // Read from the cache, not through useQuery: the route guards fetch /me,
  // and an observer would keep the old account after forgetSession clears
  // the cache (a removed query does not notify it).
  const subscribe = useCallback((onChange: () => void) => queryClient.getQueryCache().subscribe(onChange), [queryClient])
  const accountId = useSyncExternalStore(subscribe, () => queryClient.getQueryData(meQuery.queryKey)?.id)

  useEffect(() => {
    if (!accountId) return
    socket.start()
    return () => socket.stop()
  }, [socket, accountId])

  return (
    <SocketContext value={socket}>
      {children}
      <OfflineBannerSlot />
    </SocketContext>
  )
}

// The live region stays mounted and only the pill comes and goes: screen
// readers announce content inserted into an existing region, not a new one.
function OfflineBannerSlot() {
  const { status } = useSocketState()
  return (
    <div data-testid="offline-status" role="status" className="pointer-events-none fixed inset-x-0 top-2 z-50 flex justify-center px-4">
      {/* Remounted (timer restarted) every time the socket goes offline again. */}
      {status === 'offline' && <OfflineBanner />}
    </div>
  )
}

/** "Offline — reconnecting…": a thin pill at the top of the screen, after OFFLINE_BANNER_DELAY_MS. */
function OfflineBanner() {
  const { t } = useI18n()
  const [shown, setShown] = useState(false)

  useEffect(() => {
    const timer = setTimeout(() => setShown(true), OFFLINE_BANNER_DELAY_MS)
    return () => clearTimeout(timer)
  }, [])

  if (!shown) return null
  return (
    <p
      data-testid="offline-banner"
      className="flex animate-fade-in items-center gap-2 rounded-full border border-warning-fg/30 bg-warning-subtle px-3 py-1 text-xs font-medium text-warning-fg shadow-md motion-reduce:animate-none"
    >
      <span data-testid="offline-banner-dot" aria-hidden="true" className="size-2 rounded-full bg-warning-fg" />
      <span data-testid="offline-banner-text">{t('realtime.offline')}</span>
    </p>
  )
}
