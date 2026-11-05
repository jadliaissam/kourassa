// Absence justifications (M1-T21; backend: internal/attendance/justifications.go).
// The student's side (their absent and late records, submit) and the
// professor's (list, approve, reject).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { uploadFile } from '../api/files'

export const JUSTIFICATION_NOTE_MAX = 1000
export const DECISION_NOTE_MAX = 500
export const JUSTIFICATION_TYPES = '.pdf,.png,.jpg,.jpeg,.webp'
export const JUSTIFICATION_MAX_BYTES = 5 << 20

export interface MyJustifiable {
  session_id: string
  opened_at: string
  group_name: string
  status: 'present' | 'late' | 'absent' | 'excused'
  justification: { id: string; status: 'pending' | 'approved' | 'rejected'; decision_note: string | null; created_at: string } | null
}

// Under the student's classes (membership.changed refetches it too).
export const myJustifiableKey = (classId: string) => ['me', 'classes', classId, 'justifications'] as const

export const myJustifiableQuery = (classId: string) =>
  queryOptions({
    queryKey: myJustifiableKey(classId),
    queryFn: async ({ signal }) =>
      (await api.get<{ records: MyJustifiable[] }>(`/app/me/classes/${encodeURIComponent(classId)}/justifications`, { signal })).records,
  })

/** Uploads the file (if any), then submits the justification. */
export async function submitJustification(qc: QueryClient, classId: string, sessionId: string, note: string, file: File | null) {
  const uploaded = file ? await uploadFile({ purpose: 'justification', file }) : null
  await api.post(`/app/me/classes/${encodeURIComponent(classId)}/justifications`, {
    session_id: sessionId,
    note: note.trim() || undefined,
    file_id: uploaded?.id,
  })
  await qc.invalidateQueries({ queryKey: myJustifiableKey(classId) })
}

export interface Justification {
  id: string
  member_id: string
  name: string
  session_id: string
  opened_at: string
  group_name: string
  record_status: 'present' | 'late' | 'absent' | 'excused'
  note: string | null
  file_name: string | null
  file_url: string | null
  status: 'pending' | 'approved' | 'rejected'
  decision_note: string | null
  created_at: string
  decided_at: string | null
}

/**
 * Which of the class's justifications: one student's (their page), one
 * session's (its page, decided ones included), or the pending ones (the
 * Présence tab: a decided one moves to its session's page).
 */
export interface JustificationFilter {
  memberId?: string
  sessionId?: string
  status?: 'pending'
}

// Under the class (an org switch drops them; a decision refetches them all).
export const justificationsKey = (classId: string, f: JustificationFilter) =>
  ['classes', 'justifications', classId, f.memberId ?? '', f.sessionId ?? '', f.status ?? ''] as const

export const justificationsQuery = (classId: string, f: JustificationFilter = {}) =>
  queryOptions({
    queryKey: justificationsKey(classId, f),
    queryFn: async ({ signal }) => {
      const q = new URLSearchParams()
      if (f.memberId) q.set('member_id', f.memberId)
      if (f.sessionId) q.set('session_id', f.sessionId)
      if (f.status) q.set('status', f.status)
      const qs = q.toString()
      return (await api.get<{ justifications: Justification[] }>(`/app/classes/${encodeURIComponent(classId)}/justifications${qs ? `?${qs}` : ''}`, { signal }))
        .justifications
    },
  })

/** Approves (the record becomes excused) or rejects; the student is emailed. */
export async function decideJustification(qc: QueryClient, classId: string, id: string, to: 'approve' | 'reject', note: string) {
  await api.post(`/app/classes/${encodeURIComponent(classId)}/justifications/${encodeURIComponent(id)}/${to}`, { note: note.trim() || undefined })
  // The lists, the grid, the stats and the student's page change.
  await Promise.all([
    qc.invalidateQueries({ queryKey: ['classes', 'justifications', classId] }),
    qc.invalidateQueries({ queryKey: ['classes', 'attendance', classId] }),
    qc.invalidateQueries({ queryKey: ['classes', 'member', classId] }),
  ])
}
