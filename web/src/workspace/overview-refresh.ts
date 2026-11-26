// The overview's key and its one coalesced re-read, apart from overview-api so
// that attendance/session-event.ts (loaded by the student side too) shares the
// mechanism without the read.
import type { QueryClient } from '@tanstack/react-query'

// Under the class: switching org drops it with the rest of 'classes'.
export const overviewKey = (classId: string) => ['classes', 'overview', classId] as const

/** How long the overview waits for more invalidations before it is read again (a burst is one read). */
export const OVERVIEW_COALESCE_MS = 300

const timers = new WeakMap<QueryClient, Map<string, ReturnType<typeof setTimeout>>>()

/** Marks the class's overview stale (read again at once when shown), once for a burst of calls. */
export function refreshOverview(qc: QueryClient, classId: string) {
  let byClass = timers.get(qc)
  if (!byClass) timers.set(qc, (byClass = new Map()))
  clearTimeout(byClass.get(classId))
  byClass.set(
    classId,
    setTimeout(() => void qc.invalidateQueries({ queryKey: overviewKey(classId) }), OVERVIEW_COALESCE_MS),
  )
}
