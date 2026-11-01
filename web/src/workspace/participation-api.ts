// Participation marks (M1-T16; backend: internal/participation): a +1 or −1
// with a quick tag and a note, given from the live roster; the class's
// totals per student and one student's history. Professor-only.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'

export const PLUS_TAGS = ['answer', 'question', 'help', 'board'] as const
export const MINUS_TAGS = ['chatter', 'phone', 'unprepared', 'disruption'] as const
export type Tag = (typeof PLUS_TAGS)[number] | (typeof MINUS_TAGS)[number]
export const NOTE_MAX = 200

export interface Mark {
  id: string
  member_id: string
  session_id: string | null
  value: 1 | -1
  tag: Tag | null
  note: string | null
  created_at: string
}

export interface Total {
  member_id: string
  plus: number
  minus: number
}

const base = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/participation`

// Under 'classes': switching org drops them with the rest.
export const participationKeys = {
  all: (classId: string) => ['classes', 'participation', classId] as const,
  totals: (classId: string) => ['classes', 'participation', classId, 'totals'] as const,
  marks: (classId: string, memberId: string) => ['classes', 'participation', classId, 'member', memberId] as const,
}

export const totalsQuery = (classId: string) =>
  queryOptions({
    queryKey: participationKeys.totals(classId),
    queryFn: async ({ signal }) => (await api.get<{ totals: Total[] }>(`${base(classId)}/totals`, { signal })).totals,
  })

/** One student's latest marks (the first page: 50). */
export const marksQuery = (classId: string, memberId: string) =>
  queryOptions({
    queryKey: participationKeys.marks(classId, memberId),
    queryFn: async ({ signal }) =>
      (await api.get<{ marks: Mark[]; next: string }>(`${base(classId)}?member_id=${encodeURIComponent(memberId)}`, { signal })).marks,
  })

// The marks, and the student page's totals (M1-T20).
const refresh = (qc: QueryClient, classId: string) =>
  Promise.all([
    qc.invalidateQueries({ queryKey: participationKeys.all(classId) }),
    qc.invalidateQueries({ queryKey: ['classes', 'member', classId] }),
  ])

export async function addMark(
  qc: QueryClient,
  classId: string,
  input: { member_id: string; value: 1 | -1; tag?: Tag; note?: string; session_id?: string },
): Promise<Mark> {
  const { mark } = await api.post<{ mark: Mark }>(base(classId), input)
  void refresh(qc, classId)
  return mark
}

/** The undo in the toast and the delete from the history. */
export async function deleteMark(qc: QueryClient, classId: string, markId: string) {
  await api.delete(`${base(classId)}/${encodeURIComponent(markId)}`)
  void refresh(qc, classId)
}
