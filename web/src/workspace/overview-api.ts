// The class overview read (UX2-T01s; docs/specs/class-overview.md): the tab
// counts and the room for the class header (UX2-T02), and the rest of the
// same answer for the dashboard (UX2-T03).
import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { api } from '../api/client'
import { overviewKey, refreshOverview } from './overview-refresh'

export { overviewKey }

export interface ClassOverviewCounts {
  /** The Discussion tab's count (the owner's unread messages, summed and capped at 100). */
  unread: number
  /** Active members (the Étudiants tab). */
  students: number
  pending_requests: number
  /** Copies waiting for a grade (the Devoirs tab's alert pill). */
  to_grade: number
  materials: number
  quizzes: number
  assignments: number
  labs: number
  drafts: number
}

/** The planned or open session the hero shows; `materials` is 0 until UX6 links materials to sessions. */
export interface OverviewNextSession {
  id: string
  status: 'open' | 'planned'
  /** The session's number among the class's held sessions ("Séance 9"); there is no session title. */
  number: number
  starts_at: string
  ends_at: string
  minutes: number
  room: string | null
  group: { id: string; name: string; kind: string } | null
  qr_step_seconds: number
  materials: number
}

export interface OverviewAttendanceSession {
  id: string
  number: number
  at: string
  /** Present rate in %, null when nothing counts (an empty class, only excused). */
  rate: number | null
  present: number
  late: number
  absent: number
  excused: number
}

export interface OverviewKpis {
  /** The pooled rate in % over the last closed sessions (at most 8), null without a counted record. */
  attendance: { rate: number | null; sessions: number }
  to_grade: { count: number; assessment: { id: string; title: string; kind: 'assignment' | 'quiz'; count: number } | null }
  last_quiz: { id: string; title: string; mean: number | null; submitted: number; enrolled: number; closes_at: string } | null
}

/** The "À traiter" queue, in the server's order; each item has the fields of its type only. */
export type OverviewTodo =
  | { type: 'join_requests'; count: number; requesters: { member_id: string; name: string }[]; code: string }
  | { type: 'assignment_closing'; id: string; title: string; closes_at: string; submitted: number; enrolled: number }
  | { type: 'discussion'; count: number; title?: string }
  | { type: 'draft_lab'; id: string; title: string; updated_at: string }

export interface OverviewJoin {
  code: string
  enabled: boolean
  auto_approve: boolean
  created_at: string
  /** How many joins the current code brought. */
  uses: number
}

/** The teaching time of one type of session, against the class's allocation (H-T02s). */
export interface OverviewHours {
  type: 'cours' | 'td' | 'tp'
  /** null: no allocation for this type; `remaining_minutes` and `over_minutes` are then null too. */
  allocated_minutes: number | null
  done_minutes: number
  remaining_minutes: number | null
  over_minutes: number | null
  /** The closed sessions counted in `done_minutes`. */
  sessions: number
  /** Sessions closed with nobody checked in, not yet confirmed: not counted. */
  to_verify: number
  to_verify_minutes: number
  cancelled: number
}

export interface ClassOverview {
  server_time: string
  /** Why the class is read-only: `class_archived`, `org_archived`, or empty. */
  read_only: string
  /** The class's usual room (the timetable's), or null. */
  room: string | null
  counts: ClassOverviewCounts
  next_session: OverviewNextSession | null
  kpis: OverviewKpis
  attendance: { sessions: OverviewAttendanceSession[]; late_last: number; under_rate: number; threshold: number }
  todo: OverviewTodo[]
  join: OverviewJoin
  /** In the order cours, td, tp; a type the class does not use is left out. */
  hours: OverviewHours[]
}

export const overviewQuery = (classId: string) =>
  queryOptions({
    queryKey: overviewKey(classId),
    queryFn: ({ signal }) => api.get<ClassOverview>(`/app/classes/${encodeURIComponent(classId)}/overview`, { signal }),
  })

/**
 * Keeps the overview's counts right: whenever another query of this class is
 * invalidated (a member approved, an assignment graded, a session closed…)
 * or the chat's totals are (a message arrives, a channel is read), the
 * overview is read again, once for a burst (shared with the attendance.session
 * event, overview-refresh). Every mutation and realtime event already
 * invalidates the lists it changes, so none of them needs to know about the
 * counts. A window focus refetches it too (the query default).
 */
export function useRefreshOverviewOnChange(classId: string) {
  const qc = useQueryClient()
  useEffect(
    () =>
      qc.getQueryCache().subscribe((event) => {
        if (event.type !== 'updated' || event.action.type !== 'invalidate') return
        const key = event.query.queryKey
        const ofClass = key[0] === 'classes' && key[1] !== 'overview' && key.includes(classId)
        const chatTotals = key[0] === 'chat' && key[1] === 'unread'
        if (ofClass || chatTotals) refreshOverview(qc, classId)
      }),
    [qc, classId],
  )
}
