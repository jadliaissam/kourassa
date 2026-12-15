// A class's attendance sessions (backend: internal/attendance): the open and
// planned ones, start now or plan, change the end, open, close, delete.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { intlZone } from '../i18n/format'
import type { MessageKey } from '../i18n/messages'
import { attendanceKeys } from '../attendance/session-event'
import { events } from '../realtime/registry'
import { SocketError, type SocketClient } from '../realtime/socket'
import type { GroupKind } from './class-members-api'

/** A cancelled session (H-T01s) is final: no action, and its records count nowhere. */
export type SessionStatus = 'planned' | 'open' | 'closed' | 'cancelled'

export interface AttendanceSession {
  id: string
  /** null: the whole class. */
  group_id: string | null
  group_name: string
  group_kind: GroupKind | ''
  status: SessionStatus
  planned_for: string | null
  opened_at: string | null
  ends_at: string
  late_after_minutes: number
  closed_at: string | null
  present: number
  late: number
  absent: number
  excused: number
  /** The timetable slot that generated it (M7-T06); null: planned or started by hand, or its slot is gone. */
  slot_id?: string | null
  /** The slot's room ('' without one, and on past sessions). */
  room?: string
  /** The sweeper opened it (UX5-T01s). */
  auto_opened?: boolean
  /** The system opened or closed it and the professor has not confirmed it (UX5-T01s). */
  to_verify?: boolean
  /** A cancelled session's date and reason: in the owner's answers only. */
  cancelled_at?: string | null
  cancel_reason?: string | null
}

/**
 * A start or an update: planned_for is a wall-clock `YYYY-MM-DDTHH:MM` in the org's zone.
 * held_at (a start only, same format): a session that already took place, recorded closed.
 */
export interface SessionInput {
  group_id?: string | null
  minutes?: number
  late_after_minutes?: number
  planned_for?: string
  held_at?: string
}

const base = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/attendance/sessions`

export { attendanceKeys }

export const currentSessionsQuery = (classId: string) =>
  queryOptions({
    queryKey: attendanceKeys.current(classId),
    queryFn: async ({ signal }) => (await api.get<{ sessions: AttendanceSession[] }>(base(classId), { signal })).sessions,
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

/** A planned or open session can be cancelled until it ends (H-T01s). */
export const cancellable = (status: SessionStatus, endsAt: string, now: number) => (status === 'planned' || status === 'open') && Date.parse(endsAt) > now

/** Cancels with a required reason. The lists, the live screen and the justifications are read again. */
export async function cancelSession(qc: QueryClient, classId: string, sessionId: string, reason: string) {
  await api.post(`${base(classId)}/${encodeURIComponent(sessionId)}/cancel`, { reason })
  // Not waited for: the roster is a socket ask.
  void qc.invalidateQueries({ queryKey: attendanceKeys.roster(sessionId) })
  void qc.invalidateQueries({ queryKey: ['classes', 'justifications', classId] })
  await refresh(qc, classId)
}

export type SessionField = 'group_id' | 'minutes' | 'late_after_minutes' | 'planned_for' | 'held_at'

const ERRORS: Record<string, { key: MessageKey; field: SessionField | null }> = {
  invalid_group: { key: 'attendance.error.group', field: 'group_id' },
  invalid_minutes: { key: 'attendance.error.minutes', field: 'minutes' },
  ends_in_past: { key: 'attendance.error.endsInPast', field: 'minutes' },
  invalid_late_after_minutes: { key: 'class.error.lateAfter', field: 'late_after_minutes' },
  invalid_planned_for: { key: 'attendance.error.plannedFor', field: 'planned_for' },
  planned_in_past: { key: 'attendance.error.plannedInPast', field: 'planned_for' },
  invalid_held_at: { key: 'attendance.error.heldAt', field: 'held_at' },
  held_not_ended: { key: 'attendance.error.heldNotEnded', field: 'held_at' },
  held_too_old: { key: 'attendance.error.heldTooOld', field: 'held_at' },
  session_open: { key: 'attendance.error.alreadyOpen', field: null },
  session_closed: { key: 'attendance.error.closed', field: null },
  session_cancelled: { key: 'attendance.error.cancelled', field: null },
  session_ended: { key: 'attendance.error.ended', field: null },
  invalid_reason: { key: 'attendance.cancel.error.reason', field: null },
  session_not_planned: { key: 'attendance.error.notPlanned', field: null },
  session_has_labs: { key: 'attendance.error.hasLabs', field: null },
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
    new Intl.DateTimeFormat('en-US', { timeZone: intlZone(timeZone, new Date(at).getTime()), hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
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
  /** The same for the Arabic name; null without one or when names are hidden. The room's screen picks. */
  name_ar?: string | null
}

export interface ProjectorState {
  session_id: string
  class_id: string
  class_title: string
  group_name: string
  status: SessionStatus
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

export const projectorKey = attendanceKeys.projector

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

// --- Live roster (M1-T14) ---
// The laptop and the phone remote ask for the roster over the socket, which
// attaches the connection to the session's staff channel: each new record
// (a check-in, a manual mark) is pushed there and patches the row.

export type RecordStatus = 'present' | 'late' | 'absent' | 'excused'

export interface RosterRow {
  member_id: string
  name: string
  status: RecordStatus | null
  checked_in_at: string | null
  source: string | null
}

export interface RosterState {
  session_id: string
  class_id: string
  class_title: string
  group_name: string
  status: SessionStatus
  opened_at: string | null
  ends_at: string
  late_after_minutes: number
  read_only?: string
  auto_opened?: boolean
  to_verify?: boolean
  members: RosterRow[]
  now: string
}

export const rosterKey = attendanceKeys.roster

// Pushes that arrive while a roster ask is in flight, by session: the
// server attaches before it reads, so a record committed after its read can
// be pushed ahead of the answer. They are merged into the answer (a record
// never changes once written, so a pushed one wins over an empty row).
const inflight = new Map<string, Partial<RosterRow>[]>()

function merge(state: RosterState, pushed: Partial<RosterRow>[]): RosterState {
  if (pushed.length === 0) return state
  const byId = new Map(pushed.map((p) => [p.member_id, p]))
  return { ...state, members: state.members.map((m) => (m.status === null && byId.has(m.member_id) ? { ...m, ...byId.get(m.member_id), name: m.name } : m)) }
}

/**
 * The roster, asked on every mount (refetchOnMount 'always'): an ask is what
 * attaches the connection, and a page shown again from the cache after a
 * leave (back from the projector, another session) would otherwise get no
 * pushes.
 */
export const rosterQuery = (socket: SocketClient, sessionId: string) =>
  queryOptions({
    queryKey: rosterKey(sessionId),
    queryFn: async () => {
      cancelLeave()
      const pushed: Partial<RosterRow>[] = []
      inflight.set(sessionId, pushed)
      try {
        return merge(await socket.send<RosterState>('attendance.roster', { session_id: sessionId }, { timeoutMs: 10_000 }), pushed)
      } finally {
        if (inflight.get(sessionId) === pushed) inflight.delete(sessionId)
      }
    },
    retry: (failures, err) => failures < 2 && !(err instanceof SocketError && err.code === 'not_found'),
    staleTime: Infinity,
    refetchOnMount: 'always',
  })

// The leave waits a tick and a remount cancels it: StrictMode's mount,
// cleanup, mount would otherwise detach the channel the first mount's ask
// attached (the hub runs one connection's messages in order).
let leaveTimer: ReturnType<typeof setTimeout> | undefined

export function cancelLeave() {
  clearTimeout(leaveTimer)
  leaveTimer = undefined
}

/** Tells the server the roster page is gone (unless it comes back at once): its staff channel detaches. */
export function leaveRoster(socket: SocketClient) {
  cancelLeave()
  leaveTimer = setTimeout(() => {
    leaveTimer = undefined
    socket.send('attendance.roster_leave', {}, { timeoutMs: 5_000 }).catch(() => undefined)
  }, 0)
}

function patchRow(queryClient: QueryClient, sessionId: string, row: Partial<RosterRow> & { member_id: string }) {
  queryClient.setQueryData<RosterState>(rosterKey(sessionId), (prev) =>
    prev && { ...prev, members: prev.members.map((m) => (m.member_id === row.member_id ? { ...m, ...row, name: m.name } : m)) },
  )
}

// A new record on the staff channel: that student's row, at once.
events.on('attendance.roster_update', (event, queryClient) => {
  const { session_id: sessionId, ...row } = event.data as RosterRow & { session_id: string }
  inflight.get(sessionId)?.push(row)
  patchRow(queryClient, sessionId, row)
})

/** Marks an expected student present (source manual); the answer is the record, even one the student had already. */
export async function markPresent(qc: QueryClient, classId: string, sessionId: string, memberId: string): Promise<RosterRow> {
  const { record } = await api.post<{ record: RosterRow }>(`${base(classId)}/${encodeURIComponent(sessionId)}/mark`, { member_id: memberId })
  patchRow(qc, sessionId, record)
  return record
}

// --- Corrections and advisory flags (M1-T17) ---

/** Sets a student's record (any status) with a reason; the answer is the record. */
export async function correctRecord(qc: QueryClient, classId: string, sessionId: string, memberId: string, status: RecordStatus, reason: string): Promise<RosterRow> {
  const { record } = await api.put<{ record: RosterRow }>(
    `${base(classId)}/${encodeURIComponent(sessionId)}/records/${encodeURIComponent(memberId)}`,
    { status, reason },
  )
  patchRow(qc, sessionId, record)
  return record
}

export interface Flag {
  kind: 'same_device' | 'other_network' | 'late_outlier'
  members: { member_id: string; name: string }[]
}

export const flagsKey = (sessionId: string) => ['attendance', 'flags', sessionId] as const

/**
 * Advisory flags on the session's check-ins (never block one). Polled every
 * 20 s while the session is open, not refetched on each pushed check-in (a
 * burst of 300 would ask 300 times).
 */
export const flagsQuery = (classId: string, sessionId: string, live: boolean) =>
  queryOptions({
    queryKey: flagsKey(sessionId),
    staleTime: 20_000,
    refetchInterval: live ? 20_000 : false,
    queryFn: async ({ signal }) =>
      (await api.get<{ flags: Flag[] }>(`${base(classId)}/${encodeURIComponent(sessionId)}/flags`, { signal })).flags,
  })

// --- History and grid (M1-T18) ---

/** A cursor that sorts after every id: the page starts from the sessions opened before `beforeMs` (`<opened_at unix µs>_<id>`, docs/specs/attendance.md). */
export const cursorBefore = (beforeMs: number) => `${Math.round(beforeMs) * 1000}_ffffffff-ffff-ffff-ffff-ffffffffffff`

/** One page of past (closed) sessions, newest first; `next` is the cursor; `toVerify` keeps the ones the professor has to confirm. */
export async function fetchPast(classId: string, groupId: string, before: string, signal?: AbortSignal, toVerify = false) {
  const q = new URLSearchParams()
  if (groupId) q.set('group_id', groupId)
  if (before) q.set('before', before)
  if (toVerify) q.set('to_verify', 'true')
  return api.get<{ sessions: AttendanceSession[]; next: string; to_verify_count?: number }>(`/app/classes/${encodeURIComponent(classId)}/attendance/past?${q}`, { signal })
}

/** `month` is the filter's `YYYY-MM` ('' for all): a different list, so a different key. */
export const pastKey = (classId: string, groupId: string, toVerify = false, month = '') =>
  [...attendanceKeys.current(classId), 'past', groupId, toVerify, month] as const

/** The professor confirms a session the sweeper closed with nobody checked in (idempotent); the lists are read again. */
export async function verifySession(qc: QueryClient, classId: string, sessionId: string) {
  const { session } = await api.post<{ session: AttendanceSession }>(`${base(classId)}/${encodeURIComponent(sessionId)}/verify`)
  await qc.invalidateQueries({ queryKey: attendanceKeys.current(classId) })
  return session
}

export interface GridSession {
  id: string
  group_id: string | null
  group_name: string
  group_kind: string
  status: 'open' | 'closed'
  opened_at: string
  auto_opened?: boolean
  to_verify?: boolean
}

/** cells: one character per session: P present, L late, A absent, E excused, - expected (no record yet), . not in that session. */
export interface GridRow {
  member_id: string
  name: string
  cells: string
}

export interface Grid {
  sessions: GridSession[]
  students: GridRow[]
  truncated: { sessions: boolean; students: boolean }
}

export const gridKey = (classId: string, groupId: string) => [...attendanceKeys.current(classId), 'grid', groupId] as const

// Under the sessions list's key: a session event (start, close…) refetches them too.
export const gridQuery = (classId: string, groupId: string) =>
  queryOptions({
    queryKey: gridKey(classId, groupId),
    // Up to 2000 × 60 cells: not refetched on every tab focus.
    staleTime: 30_000,
    queryFn: ({ signal }) =>
      api.get<Grid>(`/app/classes/${encodeURIComponent(classId)}/attendance/grid${groupId ? `?group_id=${encodeURIComponent(groupId)}` : ''}`, { signal }),
  })

export const CELL: Record<string, RecordStatus | null> = { P: 'present', L: 'late', A: 'absent', E: 'excused', '-': null }
const LETTER: Record<RecordStatus, string> = { present: 'P', late: 'L', absent: 'A', excused: 'E' }

/** Patches one cell in every cached grid of the class (a correction), then refetches the lists' counts. */
export function patchGridCell(qc: QueryClient, classId: string, sessionId: string, memberId: string, status: RecordStatus) {
  // A refetch in flight would bring the cell back as it was.
  void qc.cancelQueries({ queryKey: [...attendanceKeys.current(classId), 'grid'] })
  qc.setQueriesData<Grid>({ queryKey: [...attendanceKeys.current(classId), 'grid'] }, (g) => {
    if (!g) return g
    const col = g.sessions.findIndex((s) => s.id === sessionId)
    if (col < 0) return g
    return {
      ...g,
      students: g.students.map((r) => (r.member_id === memberId ? { ...r, cells: r.cells.slice(0, col) + LETTER[status] + r.cells.slice(col + 1) } : r)),
    }
  })
  void qc.invalidateQueries({ queryKey: [...attendanceKeys.current(classId), 'past'] })
  void qc.invalidateQueries({ queryKey: [...attendanceKeys.current(classId), 'stats'] })
}

// --- Stats and exports (M1-T19) ---

export interface StudentStats {
  member_id: string
  name: string
  present: number
  late: number
  absent: number
  excused: number
  /** (present + late) / (present + late + absent); null without any. */
  rate: number | null
}

export interface Stats {
  students: StudentStats[]
  groups: { group_id: string; kind: string; name: string; rate: number | null }[]
  class: { rate: number | null }
  /** The latest closed sessions, oldest first. */
  trend: { session_id: string; opened_at: string; group_name: string; absent: number; counted: number }[]
}

export const statsQuery = (classId: string, groupId: string) =>
  queryOptions({
    queryKey: [...attendanceKeys.current(classId), 'stats', groupId] as const,
    staleTime: 30_000,
    queryFn: ({ signal }) =>
      api.get<Stats>(`/app/classes/${encodeURIComponent(classId)}/attendance/stats${groupId ? `?group_id=${encodeURIComponent(groupId)}` : ''}`, { signal }),
  })

/** The grid as a file (CSV or XLSX), in the page's language; a plain link (the cookie goes with it). */
export function exportUrl(classId: string, format: 'csv' | 'xlsx', groupId: string, lang: string): string {
  const q = new URLSearchParams({ format, lang })
  if (groupId) q.set('group_id', groupId)
  return `/app/classes/${encodeURIComponent(classId)}/attendance/export?${q}`
}
