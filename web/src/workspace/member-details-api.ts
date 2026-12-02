// The professor's page for one student of a class (M1-T20; backend:
// internal/classes/details.go). Professor-only: the note and the marks.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'

export interface MemberDetails {
  member: {
    member_id: string
    name: string
    /** The name version not shown, or null (NAMES.md decision 9). */
    alt_name?: string | null
    email: string
    status: 'pending' | 'active' | 'removed' | 'rejected'
    joined_at: string
    institutional_id: string | null
    institutional_id_confirmed: boolean
    institutional_email: string | null
    roster_matched: boolean
    groups: { id: string; kind: 'cours' | 'td' | 'tp'; name: string }[]
    /** Muted in the class channel since then (M8-T04a), or null; kept through a removal. */
    chat_muted_at?: string | null
    chat_muted_until?: string | null
  }
  attendance: {
    rate: number | null
    /** Each group's rate over its closed sessions and the whole class's (as M1-T19). */
    groups: { group_id: string; group_name: string; group_kind: string; rate: number | null }[]
    records: {
      session_id: string
      opened_at: string
      session_status: string
      group_name: string
      group_kind: string
      status: 'present' | 'late' | 'absent' | 'excused'
      source: string
      checked_in_at: string | null
      correction_reason: string | null
    }[]
  }
  participation: { plus: number; minus: number; net: number }
  note: { body: string; updated_at: string } | null
}

export const NOTE_MAX = 2000

const path = (classId: string, memberId: string) => `/app/classes/${encodeURIComponent(classId)}/members/${encodeURIComponent(memberId)}`

// Under 'classes': an org switch drops it; a mark refreshes it (MarksSection).
export const memberDetailsKey = (classId: string, memberId: string) => ['classes', 'member', classId, memberId] as const

export const memberDetailsQuery = (classId: string, memberId: string) =>
  queryOptions({
    queryKey: memberDetailsKey(classId, memberId),
    queryFn: ({ signal }) => api.get<MemberDetails>(path(classId, memberId), { signal }),
  })

/**
 * A member's name for the bell (absence.limit_reached, M7-T07), read from
 * the details route; null when the class has no such member (404), cached
 * like a name so a missing member is not asked again at each opening. Its
 * own key: the details page needs the 404 as an error.
 */
export const memberNameQuery = (classId: string, memberId: string) =>
  queryOptions({
    queryKey: ['classes', 'member-name', classId, memberId] as const,
    queryFn: async ({ signal }) => {
      try {
        return (await api.get<MemberDetails>(path(classId, memberId), { signal })).member.name
      } catch (err) {
        if (isApiError(err) && err.status === 404) return null
        throw err
      }
    },
    staleTime: 5 * 60_000,
    retry: false,
  })

/** Saves the private note (empty deletes it). */
export async function saveNote(qc: QueryClient, classId: string, memberId: string, body: string) {
  const { note } = await api.put<{ note: MemberDetails['note'] }>(`${path(classId, memberId)}/note`, { body })
  qc.setQueryData<MemberDetails>(memberDetailsKey(classId, memberId), (d) => d && { ...d, note })
  return note
}

/** A cell of the gradebook, as the class's owner reads it (docs/specs/gradebook.md). */
export interface MemberGradeCell {
  status: 'graded' | 'missing' | 'excused' | 'pending'
  value: number | null
  points?: number
  overridden?: boolean
  raw?: number
  reason?: string
  counts?: number
  /** Left out of the category's average by its drop-lowest. */
  dropped?: boolean
}

export interface MemberAttempt {
  id: string
  attempt_no: number
  state: 'in_progress' | 'submitted' | 'grading' | 'scored'
  started_at: string
  submitted_at: string | null
  /** In points over `total`; null until scored. */
  score: number | null
  total: number
  /** The device log: when a device took the attempt up; devices are numbered per student. */
  devices: { at: string; device: number }[]
  device_switch: boolean
}

/** One student's line of the gradebook and their attempts at the quizzes (M3-T17). */
export interface MemberGrades {
  /** False for a member the gradebook does not list (pending, removed): the attempts only. */
  listed: boolean
  rules: { scale: number; pass_mark: number }
  categories: { id: string; name: string; weight: number; average: number | null }[]
  columns: {
    id: string
    kind: 'quiz' | 'manual'
    title: string
    category_id: string | null
    replaces_id: string | null
    max_points: number
    published_at: string | null
    cell: MemberGradeCell
  }[]
  final: number | null
  final_rounded: number | null
  passed: boolean | null
  quizzes: { quiz_id: string; title: string; attempts: MemberAttempt[] }[]
}

export const memberGradesQuery = (classId: string, memberId: string) =>
  queryOptions({
    queryKey: [...memberDetailsKey(classId, memberId), 'grades'] as const,
    queryFn: ({ signal }) => api.get<MemberGrades>(`${path(classId, memberId)}/grades`, { signal }),
  })
