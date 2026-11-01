// The professor's page for one student of a class (M1-T20; backend:
// internal/classes/details.go). Professor-only: the note and the marks.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'

export interface MemberDetails {
  member: {
    member_id: string
    name: string
    email: string
    status: 'pending' | 'active' | 'removed' | 'rejected'
    joined_at: string
    institutional_id: string | null
    institutional_id_confirmed: boolean
    institutional_email: string | null
    roster_matched: boolean
    groups: { id: string; kind: 'cours' | 'td' | 'tp'; name: string }[]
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

/** Saves the private note (empty deletes it). */
export async function saveNote(qc: QueryClient, classId: string, memberId: string, body: string) {
  const { note } = await api.put<{ note: MemberDetails['note'] }>(`${path(classId, memberId)}/note`, { body })
  qc.setQueryData<MemberDetails>(memberDetailsKey(classId, memberId), (d) => d && { ...d, note })
  return note
}
