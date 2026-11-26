// The attendance.session stored event (class: topic) concerns three screens:
// the professor's sessions list, the projector and the student's class page
// (M1-T13). The registry takes one handler per event type, so it lives here,
// imported by both sides.
import { calendarKey } from '../app/calendar-api'
import { refreshEngagement } from '../engagement/engagement-event'
import { events } from '../realtime/registry'
import { refreshOverview } from '../workspace/overview-refresh'

export const attendanceKeys = {
  /** The professor's open and planned sessions of a class (under 'classes': an org switch drops them). */
  current: (classId: string) => ['classes', 'attendance', classId] as const,
  /** The projector's state (M1-T12). */
  projector: (sessionId: string) => ['attendance', 'projector', sessionId] as const,
  /** The live roster of a session (M1-T14). */
  roster: (sessionId: string) => ['attendance', 'roster', sessionId] as const,
  /** The student's open sessions in a class (under the student's classes: membership.changed refetches it too). */
  mine: (classId: string) => ['me', 'classes', classId, 'attendance'] as const,
  /** The class's sessions cancelled while this page was running: the server no longer lists them to a student. */
  cancelled: (classId: string) => ['attendance', 'cancelled', classId] as const,
}

export interface CancelledSession {
  id: string
  /** null: this browser never listed it as one of the student's open sessions. */
  group_name: string | null
}

// A session started, planned, changed, opened, closed, cancelled or deleted (by the
// professor on any screen, or the sweeper's auto-close): refetch what shows it.
// A session's close closes its live labs (M4-T03): the professor's labs of
// the class (labs-api's labsKey and labKey) are read again (M4-T04).
const off = events.on('attendance.session', (event, queryClient) => {
  const classId = event.topic.startsWith('class:') ? event.topic.slice('class:'.length) : ''
  const { session: sessionId, status } = (event.data as { session?: string; status?: string } | undefined) ?? {}
  if (classId && sessionId && status === 'cancelled') {
    // Noted before the refetch drops it from the student's open sessions.
    const listed = queryClient.getQueryData<{ sessions: { id: string; group_name: string }[] }>(attendanceKeys.mine(classId))?.sessions.find((s) => s.id === sessionId)
    queryClient.setQueryData<CancelledSession[]>(attendanceKeys.cancelled(classId), (prev) =>
      prev?.some((s) => s.id === sessionId) ? prev : [...(prev ?? []), { id: sessionId, group_name: listed?.group_name ?? null }],
    )
    // Its justifications leave both lists, and its records the member pages.
    void queryClient.invalidateQueries({ queryKey: ['me', 'classes', classId, 'justifications'] })
    void queryClient.invalidateQueries({ queryKey: ['classes', 'justifications', classId] })
    void queryClient.invalidateQueries({ queryKey: ['classes', 'member', classId] })
  }
  if (classId) {
    void queryClient.invalidateQueries({ queryKey: attendanceKeys.current(classId) })
    void queryClient.invalidateQueries({ queryKey: attendanceKeys.mine(classId) })
    // A student's class list ("TP en cours", M4-T09b) and labs: a session's
    // opening shows its live labs, its close closes them.
    void queryClient.invalidateQueries({ queryKey: ['me', 'classes'], exact: true })
    void queryClient.invalidateQueries({ queryKey: ['me', 'labs', classId] })
    void queryClient.invalidateQueries({ queryKey: ['classes', 'labs', classId] })
    void queryClient.invalidateQueries({ queryKey: ['classes', 'lab', classId] })
    // The class overview: next session, chart and hours done (H-T02s) follow
    // an open, close, cancel or confirmation. Once for a burst of events,
    // with the class's other changes (overview-api).
    refreshOverview(queryClient, classId)
    // Attendance records count for the class's points (M11-T01b): read again.
    refreshEngagement(queryClient, classId)
    // The calendars (M7-T05a): a session planned, moved, opened or closed.
    void queryClient.invalidateQueries({ queryKey: calendarKey('student') })
    void queryClient.invalidateQueries({ queryKey: calendarKey('professor') })
  }
  if (sessionId) {
    void queryClient.invalidateQueries({ queryKey: attendanceKeys.projector(sessionId) })
    void queryClient.invalidateQueries({ queryKey: attendanceKeys.roster(sessionId) })
  }
})
import.meta.hot?.dispose(off)
