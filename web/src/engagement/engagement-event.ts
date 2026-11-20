// The engagement.changed stored event (class: topic, no payload; M11-T01a,
// docs/specs/engagement.md "Realtime"): the class's points settings changed.
// It concerns the professor's screens (the card, the Students tab, the
// student's page) and the student's "Mes points" strip. The registry takes one
// handler per event type, so it lives here with the keys, imported by both
// sides. Points are derived on each read: a record that changes sends no
// event of its own; the screens that change records refetch through their own
// events (attendance.session, membership.changed, …).
import type { QueryClient } from '@tanstack/react-query'
import { events } from '../realtime/registry'

export const engagementKeys = {
  /** The professor's settings of a class and, under it, everyone's points (under 'classes': an org switch drops them). */
  all: (classId: string) => ['classes', 'engagement', classId] as const,
  settings: (classId: string) => ['classes', 'engagement', classId, 'settings'] as const,
  points: (classId: string) => ['classes', 'engagement', classId, 'points'] as const,
  /** The student's own points (under the student's classes: membership.changed refetches it too). */
  mine: (classId: string) => ['me', 'classes', classId, 'engagement'] as const,
  /** The student's leaderboard card, under `mine`: whatever refreshes the points refreshes it. */
  leaderboard: (classId: string) => ['me', 'classes', classId, 'engagement', 'leaderboard'] as const,
}

/** Reads a class's points again, on both sides (a settings change, a session's close). */
export function refreshEngagement(queryClient: QueryClient, classId: string) {
  void queryClient.invalidateQueries({ queryKey: engagementKeys.all(classId) })
  void queryClient.invalidateQueries({ queryKey: engagementKeys.mine(classId) })
}

const off = events.on('engagement.changed', (event, queryClient) => {
  const classId = event.topic.startsWith('class:') ? event.topic.slice('class:'.length) : ''
  if (classId) refreshEngagement(queryClient, classId)
})
import.meta.hot?.dispose(off)

// A badge earned or removed (M11-T02, user: topic, payload {class_id, badge}):
// the student's shelf is read again. No event goes out for a leaderboard
// opt-in (the spec: it would tell classmates who joined).
for (const type of ['badge.earned', 'badge.removed']) {
  const offBadge = events.on(type, (event, queryClient) => {
    const classId = (event.data as { class_id?: unknown } | undefined)?.class_id
    if (typeof classId === 'string' && classId) void queryClient.invalidateQueries({ queryKey: engagementKeys.mine(classId) })
    else void queryClient.invalidateQueries({ predicate: (q) => q.queryKey[0] === 'me' && q.queryKey[1] === 'classes' && q.queryKey[3] === 'engagement' })
  })
  import.meta.hot?.dispose(offBadge)
}
