// A student's check-in (M1-T13; backend: internal/attendance/checkin.go,
// mine.go; spec docs/specs/attendance.md). The class page lists the open
// sessions of the student's groups; a check-in goes over the socket when it
// is online and falls back to REST.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, ApiError, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { attendanceKeys, type CancelledSession } from '../attendance/session-event'
import { CHECKIN_DEVICE_KEY } from '../device-storage'
import { engagementKeys } from '../engagement/engagement-event'
import type { MessageKey } from '../i18n/messages'
import { isSocketError, type SocketClient } from '../realtime/socket'

export type RecordStatus = 'present' | 'late' | 'absent' | 'excused'

export interface MySession {
  id: string
  /** Empty: the whole class. */
  group_name: string
  group_kind: 'cours' | 'td' | 'tp' | ''
  opened_at: string | null
  ends_at: string
  late_after_minutes: number
  /** The student's record (their check-in, or the professor's mark); null before. */
  check_in: { status: RecordStatus; checked_in_at: string | null; source: string } | null
}

/** The student's unexcused absences against the class's limit (M7-T07); null when the class has none. */
export interface MyAbsence {
  count: number
  limit: number
}

export interface MyAttendance {
  sessions: MySession[]
  absence: MyAbsence | null
}

/**
 * The open sessions the student can check in to, and their absence count
 * against the class's limit; refetched on attendance.session (a close
 * changes the count too).
 */
export const myAttendanceQuery = (classId: string) =>
  queryOptions({
    queryKey: attendanceKeys.mine(classId),
    queryFn: async ({ signal }): Promise<MyAttendance> => {
      const body = await api.get<{ sessions: MySession[]; absence?: MyAbsence | null }>(`/app/me/classes/${encodeURIComponent(classId)}/attendance`, {
        signal,
      })
      return { sessions: body.sessions, absence: body.absence ?? null }
    },
  })

/** Sessions cancelled while the page was open: filled by the attendance.session event, never fetched. */
export const cancelledSessionsQuery = (classId: string) =>
  queryOptions({ queryKey: attendanceKeys.cancelled(classId), queryFn: (): CancelledSession[] => [], enabled: false })

/** The open sessions only. */
export const mySessionsQuery = (classId: string) => queryOptions({ ...myAttendanceQuery(classId), select: (d: MyAttendance) => d.sessions })

export interface CheckIn {
  session_id: string
  class_id: string
  class_title: string
  group_name: string
  status: RecordStatus
  checked_in_at: string | null
  source: string
}

/** One credential: the QR's token, the typed code, or the pre-login ticket. */
export type Credential = { token: string } | { code: string } | { ticket: string }

/** Socket failures after which REST is tried (the message may not have run; a check-in is idempotent). */
const FALLBACK = new Set(['timeout', 'not_started', 'stopped', 'session_ended', 'internal', 'in_progress', 'unknown_type'])

/**
 * Checks in over the socket when it is online, else (or when the socket
 * gives no answer) over REST. Errors are ApiErrors either way; the socket's
 * throttle (`too_many_attempts`, the wait in its message) carries retryAfter.
 */
/**
 * This browser's random id, kept in localStorage and sent with each check-in
 * (M1-T17): the professor's "same device" flag groups students who checked in
 * from one browser. Advisory only; the server stores its hash.
 */
export function deviceId(): string | undefined {
  try {
    let id = localStorage.getItem(DEVICE_KEY)
    if (!id || !/^[A-Za-z0-9_-]{16,64}$/.test(id)) {
      const b = new Uint8Array(16)
      crypto.getRandomValues(b)
      id = btoa(String.fromCharCode(...b)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
      localStorage.setItem(DEVICE_KEY, id)
    }
    return id
  } catch {
    return undefined // storage blocked: no id, no flag
  }
}

const DEVICE_KEY = CHECKIN_DEVICE_KEY

export async function checkIn(socket: SocketClient, qc: QueryClient, sessionId: string, credential: Credential): Promise<CheckIn> {
  const body = { session_id: sessionId, ...credential, device: deviceId() }
  let result: CheckIn | undefined
  if (socket.getState().status === 'online') {
    try {
      result = (await socket.send<{ check_in: CheckIn }>('attendance.check_in', body, { timeoutMs: 8_000 })).check_in
    } catch (err) {
      if (!isSocketError(err)) throw err
      if (!FALLBACK.has(err.code)) {
        const wait = err.code === 'too_many_attempts' ? Number(err.message) || 60 : undefined
        throw new ApiError(err.code === 'too_many_attempts' ? 429 : 400, err.code, err.message, wait)
      }
    }
  }
  result ??= (await api.post<{ check_in: CheckIn }>('/app/attendance/check-in', body)).check_in
  // The record at once, then a refetch in the background: the confirmation
  // waits for no second round trip.
  const done = result
  qc.setQueryData<MyAttendance>(attendanceKeys.mine(done.class_id), (prev) =>
    prev && {
      ...prev,
      sessions: prev.sessions.map((s) =>
        s.id === done.session_id ? { ...s, check_in: { status: done.status, checked_in_at: done.checked_in_at, source: done.source } } : s,
      ),
    },
  )
  void qc.invalidateQueries({ queryKey: attendanceKeys.mine(done.class_id) })
  // The present record counts for the class's points at once (M11-T01b).
  void qc.invalidateQueries({ queryKey: engagementKeys.mine(done.class_id) })
  return done
}

// --- Pre-login ticket (the QR deep link opened while signed out) ---

interface StoredTicket {
  ticket: string
  expires_at: string
}

const ticketKey = (sessionId: string) => `kourassa.checkin.${sessionId}`

/** Trades the scanned token for a 3-minute ticket and keeps it for after the login (this tab only). */
export async function requestTicket(sessionId: string, token: string): Promise<void> {
  const t = await api.post<StoredTicket>('/public/attendance/tickets', { session_id: sessionId, token })
  try {
    sessionStorage.setItem(ticketKey(sessionId), JSON.stringify({ ticket: t.ticket, expires_at: t.expires_at }))
  } catch {
    // Private mode without storage: the student scans again after the login.
  }
}

/** The kept ticket of a session, if any (read only: dropTicket once used). Its expiry is the server's to judge (ticket_expired): a phone's clock may be off. */
export function peekTicket(sessionId: string): string | null {
  try {
    const raw = sessionStorage.getItem(ticketKey(sessionId))
    const t = raw ? (JSON.parse(raw) as Partial<StoredTicket>) : null
    if (!t || typeof t.ticket !== 'string' || typeof t.expires_at !== 'string') return null
    return t.ticket
  } catch {
    return null
  }
}

export function dropTicket(sessionId: string) {
  try {
    sessionStorage.removeItem(ticketKey(sessionId))
  } catch {
    // Nothing kept.
  }
}

// --- Errors ---

const ERRORS: Record<string, MessageKey> = {
  wrong_code: 'checkIn.error.wrongCode',
  code_expired: 'checkIn.error.codeExpired',
  ticket_expired: 'checkIn.error.ticketExpired',
  invalid_ticket: 'checkIn.error.ticketExpired',
  not_on_roster: 'checkIn.error.notOnRoster',
  membership_pending: 'checkIn.error.pending',
  not_in_group: 'checkIn.error.notInGroup',
  session_closed: 'checkIn.error.closed',
  session_cancelled: 'checkIn.error.cancelled',
  session_not_open: 'checkIn.error.notOpen',
  class_read_only: 'checkIn.error.readOnly',
  not_found: 'checkIn.error.notFound',
  invalid_check_in: 'checkIn.error.wrongCode',
  network: 'checkIn.error.offline',
}

/** What a failed check-in shows: a message key, and the seconds to wait when throttled. */
export function checkInError(err: unknown): { key: MessageKey; wait?: number; offline?: boolean } {
  if (isApiError(err)) {
    if (err.status === 429) return { key: 'checkIn.error.tooMany', wait: err.retryAfter ?? 60 }
    if (err.code === 'network') return { key: 'checkIn.error.offline', offline: true }
    const known = ERRORS[err.code]
    if (known) return { key: known }
  }
  return { key: errorMessageKey(err) }
}

/** A scanned check-in link: `…/c/<session>#t=<token>`; null for anything else. */
export function parseCheckInUrl(text: string): { sessionId: string; token: string } | null {
  const m = /\/c\/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\/?#t=([A-Za-z0-9_-]{16})$/i.exec(text.trim())
  return m?.[1] && m[2] ? { sessionId: m[1].toLowerCase(), token: m[2] } : null
}

/** A typed code as the server reads it: upper case, without spaces or dashes. */
export function normalizeCode(value: string): string {
  return value.replace(/[\s-]/g, '').toUpperCase()
}

export const CODE_PATTERN = /^[A-HJ-KM-NP-Z2-9]{6}$/
