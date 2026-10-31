// A class's attendance sessions (backend: internal/attendance): the open and
// planned ones, start now or plan, change the end, open, close, delete.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'
import { events } from '../realtime/registry'
import { SocketError, type SocketClient } from '../realtime/socket'
import type { GroupKind } from './class-members-api'

export interface AttendanceSession {
  id: string
  /** null: the whole class. */
  group_id: string | null
  group_name: string
  group_kind: GroupKind | ''
  status: 'planned' | 'open' | 'closed'
  planned_for: string | null
  opened_at: string | null
  ends_at: string
  late_after_minutes: number
  closed_at: string | null
  present: number
  late: number
  absent: number
  excused: number
}

/** A start or an update: planned_for is a wall-clock `YYYY-MM-DDTHH:MM` in the org's zone. */
export interface SessionInput {
  group_id?: string | null
  minutes?: number
  late_after_minutes?: number
  planned_for?: string
}

const base = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/attendance/sessions`

// Under the class: switching org drops them with the rest of 'classes'.
export const attendanceKeys = {
  current: (classId: string) => ['classes', 'attendance', classId] as const,
}

export const currentSessionsQuery = (classId: string) =>
  queryOptions({
    queryKey: attendanceKeys.current(classId),
    queryFn: async ({ signal }) => (await api.get<{ sessions: AttendanceSession[] }>(base(classId), { signal })).sessions,
  })

// A session started, planned, changed, opened, closed or deleted on another
// screen (the professor's phone, the sweeper's auto-close): refetch the list.
events.on('attendance.session', (event, queryClient) => {
  const classId = event.topic.startsWith('class:') ? event.topic.slice('class:'.length) : ''
  if (classId) void queryClient.invalidateQueries({ queryKey: attendanceKeys.current(classId) })
  // The projector shows the session's status (closed by hand or at its end).
  const sessionId = (event.data as { session?: string } | undefined)?.session
  if (sessionId) void queryClient.invalidateQueries({ queryKey: projectorKey(sessionId) })
})

const refresh = (qc: QueryClient, classId: string) => qc.invalidateQueries({ queryKey: attendanceKeys.current(classId) })

export async function startSession(qc: QueryClient, classId: string, input: SessionInput) {
  const { session } = await api.post<{ session: AttendanceSession }>(base(classId), input)
  await refresh(qc, classId)
  return session
}

export async function updateSession(qc: QueryClient, classId: string, sessionId: string, input: SessionInput) {
  const { session } = await api.put<{ session: AttendanceSession }>(`${base(classId)}/${encodeURIComponent(sessionId)}`, input)
  await refresh(qc, classId)
  return session
}

export async function openSession(qc: QueryClient, classId: string, sessionId: string) {
  await api.post(`${base(classId)}/${encodeURIComponent(sessionId)}/open`)
  await refresh(qc, classId)
}

export async function closeSession(qc: QueryClient, classId: string, sessionId: string) {
  await api.post(`${base(classId)}/${encodeURIComponent(sessionId)}/close`)
  await refresh(qc, classId)
}

export async function deleteSession(qc: QueryClient, classId: string, sessionId: string) {
  await api.delete(`${base(classId)}/${encodeURIComponent(sessionId)}`)
  await refresh(qc, classId)
}

export type SessionField = 'group_id' | 'minutes' | 'late_after_minutes' | 'planned_for'

const ERRORS: Record<string, { key: MessageKey; field: SessionField | null }> = {
  invalid_group: { key: 'attendance.error.group', field: 'group_id' },
  invalid_minutes: { key: 'attendance.error.minutes', field: 'minutes' },
  ends_in_past: { key: 'attendance.error.endsInPast', field: 'minutes' },
  invalid_late_after_minutes: { key: 'class.error.lateAfter', field: 'late_after_minutes' },
  invalid_planned_for: { key: 'attendance.error.plannedFor', field: 'planned_for' },
  planned_in_past: { key: 'attendance.error.plannedInPast', field: 'planned_for' },
  session_open: { key: 'attendance.error.alreadyOpen', field: null },
  session_closed: { key: 'attendance.error.closed', field: null },
  session_not_planned: { key: 'attendance.error.notPlanned', field: null },
  session_not_open: { key: 'attendance.error.notOpen', field: null },
  class_read_only: { key: 'class.error.readOnly', field: null },
}

export function sessionError(err: unknown): { key: MessageKey; field: SessionField | null } | null {
  if (!err) return null
  const known = isApiError(err) ? ERRORS[err.code] : undefined
  return known ?? { key: errorMessageKey(err), field: null }
}

/** An instant as the wall-clock `YYYY-MM-DDTHH:MM` of timeZone (a datetime-local value). */
export function wallClock(at: string | Date, timeZone: string): string {
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', { timeZone, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
      .formatToParts(new Date(at))
      .map((p) => [p.type, p.value]),
  )
  return `${parts.year}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}`
}

/** A session's length in whole minutes (from its start, opened or planned, to its end). */
export function sessionMinutes(s: AttendanceSession): number {
  const start = s.opened_at ?? s.planned_for
  return start ? Math.round((Date.parse(s.ends_at) - Date.parse(start)) / 60_000) : 0
}

// --- Projector (M1-T12) ---
// The projector asks for its session over the socket every step: the answer
// (to this connection only) carries the token, code and counts, and attaches
// the connection to the session's projector channel, where each new check-in
// is pushed. The token never goes through the cache of any other screen.

export interface ProjectorTick {
  status: 'present' | 'late'
  at: string
  /** First name and last initial; absent when the class hides names. */
  name?: string
}

export interface ProjectorState {
  session_id: string
  class_id: string
  class_title: string
  group_name: string
  status: 'planned' | 'open' | 'closed'
  opened_at: string | null
  ends_at: string
  late_after_minutes: number
  show_names: boolean
  /** Why the class refuses check-ins (no code then): `class_archived`, `org_archived`. */
  read_only?: string
  present: number
  late: number
  /** Newest first. */
  ticker: ProjectorTick[]
  code?: { token: string; code: string; valid_until: string; step_seconds: number }
  url?: string
  /** The server's clock when it answered. */
  now: string
  /** Client only: Date.now() when the answer arrived (with `now`, the clock skew). */
  fetched_at: number
}

const TICKER_LEN = 30

export const projectorKey = (sessionId: string) => ['attendance', 'projector', sessionId] as const

/**
 * The projector's state. The page refreshes it when its code's step ends
 * (`nextRefreshMs`): not a refetchInterval, which every pushed check-in
 * (a cache update) would restart.
 */
export const projectorQuery = (socket: SocketClient, sessionId: string) =>
  queryOptions({
    queryKey: projectorKey(sessionId),
    queryFn: async () => ({
      ...(await socket.send<Omit<ProjectorState, 'fetched_at'>>('attendance.projector', { session_id: sessionId }, { timeoutMs: 10_000 })),
      fetched_at: Date.now(),
    }),
    // Not found is final; a timeout or a dropped socket is asked again.
    retry: (failures, err) => failures < 2 && !(err instanceof SocketError && err.code === 'not_found'),
    staleTime: Infinity,
  })

/** Milliseconds from now until a little after the code's step ends, on the server's clock. */
export function nextRefreshMs(p: ProjectorState, now = Date.now()): number | null {
  if (!p.code) return null
  const serverNow = Date.parse(p.now) + (now - p.fetched_at)
  return Math.max(1_000, Date.parse(p.code.valid_until) - serverNow + 250)
}

/** Tells the server the projector page is gone: its channel detaches. */
export function leaveProjector(socket: SocketClient) {
  socket.send('attendance.projector_leave', {}, { timeoutMs: 5_000 }).catch(() => undefined)
}

// A new check-in on a projector channel: count it and put it at the head of
// the ticker, at once (the projector's "within one frame").
events.on('attendance.checked_in', (event, queryClient) => {
  const { session_id: sessionId, tick } = event.data as { session_id: string; tick: ProjectorTick }
  queryClient.setQueryData<ProjectorState>(projectorKey(sessionId), (prev) =>
    prev && {
      ...prev,
      present: prev.present + (tick.status === 'present' ? 1 : 0),
      late: prev.late + (tick.status === 'late' ? 1 : 0),
      ticker: [tick, ...prev.ticker].slice(0, TICKER_LEN),
    },
  )
})
