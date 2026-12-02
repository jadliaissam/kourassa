// The professor's student profile (UX4-T05s; docs/specs/student-profile.md,
// backend: internal/students/profile.go): the extra read next to the member
// page, and the reminder. The screen writes the alert's sentence itself.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { memberDetailsKey } from './member-details-api'
import type { GroupKind } from './class-members-api'
import type { MemberGradeCell } from './member-details-api'
import type { RiskFlag, RiskSnooze } from './risk-api'

export type ActivityKind = 'attendance' | 'material' | 'lab' | 'assignment' | 'quiz' | 'message'

export interface ProfileGroupRate {
  group_id: string
  kind: GroupKind
  name: string
  rate: number | null
}

export interface ProfileCount {
  done: number
  total: number
}

export interface StudentProfile {
  member: {
    id: string
    display_name: string
    /** The name version not shown, or null (NAMES.md decision 9). */
    alt_name?: string | null
    email: string
    joined_at: string
    groups: { id: string; kind: GroupKind; name: string }[]
    /** Matched with the official list; null when the class has none. */
    matched: boolean | null
    muted: boolean
    account_active: boolean
  }
  alert: {
    risk_enabled: boolean
    flags: RiskFlag[]
    snoozed: RiskSnooze[]
    consecutive_absences: { count: number; since: string | null }
    /** The absences rule's rate line in %, 0: none. */
    rate_threshold: number
    rate: number | null
    average: number | null
    pass_mark: number
  }
  attendance: {
    /** In % to one decimal, null with no session counted. */
    rate: number | null
    attended: number
    counted: number
    sessions: number
    present: number
    late: number
    absent: number
    excused: number
    groups: ProfileGroupRate[]
  }
  grades: {
    final: number | null
    final_rounded: number | null
    passed: boolean | null
    categories: { id: string; name: string; weight: number; average: number | null }[]
    columns: { id: string; kind: string; title: string; category_id: string | null; state: string; published_at: string | null; cell: MemberGradeCell | null }[]
  }
  progress: {
    materials: ProfileCount
    assignments: ProfileCount
    labs: ProfileCount
    quizzes: ProfileCount
    percent: number | null
  }
  activity: { kind: ActivityKind; title: string; at: string; detail: string; ref_id: string }[]
  last_activity_at: string | null
  discussion: { semester: string; messages: number; reports: number; last_message_at: string | null; muted: boolean }
  reminder: { last_sent_at: string | null; next_at: string | null; can_send: boolean }
  server_time: string
}

const path = (classId: string, memberId: string) => `/app/classes/${encodeURIComponent(classId)}/students/${encodeURIComponent(memberId)}`

// Under the member page's key: whatever refreshes the page (a mute, a point, a note) reads the profile again.
export const studentProfileKey = (classId: string, memberId: string) => [...memberDetailsKey(classId, memberId), 'profile'] as const

export const studentProfileQuery = (classId: string, memberId: string) =>
  queryOptions({
    queryKey: studentProfileKey(classId, memberId),
    queryFn: ({ signal }) => api.get<StudentProfile>(`${path(classId, memberId)}/profile`, { signal }),
    // A member who is not active is a 404 and stays one: the page falls back to the member read.
    retry: (count, err) => !(isApiError(err) && err.status === 404) && count < 2,
  })

/** One reminder to the student (bell only): 201 {sent_at, next_at}; 429 reminder_too_soon carries Retry-After. */
export async function sendReminder(qc: QueryClient, classId: string, memberId: string) {
  const sent = await api.post<{ sent_at: string; next_at: string }>(`${path(classId, memberId)}/reminder`)
  await qc.invalidateQueries({ queryKey: studentProfileKey(classId, memberId), exact: true })
  return sent
}
