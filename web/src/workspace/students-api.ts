// The Students list's data (UX4-T02) on the server read and the bulk actions
// of UX4-T01s (docs/specs/class-members.md "The students list"): filtering,
// sorting, keyset paging and the figures are the server's; the screen only
// keeps the cursor stack behind its page numbers.
import { keepPreviousData, useQuery, type QueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { classChatKey, dmListKey } from '../app/chat-api'
import {
  bulkGroup,
  bulkMessage as sendBulkMessage,
  bulkMute as sendBulkMute,
  bulkPoints as sendBulkPoints,
  bulkRemove as sendBulkRemove,
  memberKeys,
  moveMembers,
  studentsQuery,
  type BulkMessageResult,
  type ClassGroup,
  type GroupKind,
  type StudentList,
  type StudentListParams,
  type StudentRow,
  type StudentSort,
} from './class-members-api'
import { overviewKey } from './overview-api'
import { engagementKeys } from '../engagement/engagement-event'
import { participationKeys } from './participation-api'
import { progressKey } from './materials-api'
import { rememberStudentsOrder } from './students-order'

export type { StudentRow }
export { BULK_MAX, BULK_MESSAGE_MAX } from './class-members-api'

/** The drag payload: the JSON list of the member ids being moved. */
export const DRAG_TYPE = 'application/x-kourassa-students'
/** The rows per page ("1–10 sur 36", as the artboard draws it). */
export const STUDENTS_PAGE_SIZE = 10

export type GroupFilter = 'all' | `no-kind:${GroupKind}` | (string & {})
export interface StudentsSort {
  key: StudentSort
  direction: 'asc' | 'desc'
}

export interface StudentsFilters {
  group: GroupFilter
  q: string
  attendanceLow: boolean
  averageLow: boolean
  muted: boolean
  unmatched: boolean
  /** "À suivre": the students with an at-risk flag. */
  atRisk: boolean
}

export const NO_FILTERS: StudentsFilters = { group: 'all', q: '', attendanceLow: false, averageLow: false, muted: false, unmatched: false, atRisk: false }

export interface StudentsRequest {
  filters: StudentsFilters
  sort: StudentsSort
}

/** The request's query parameters (the cursor aside). */
export function listParams({ filters: f, sort }: Pick<StudentsRequest, 'filters' | 'sort'>): StudentListParams {
  return {
    sort: sort.key,
    dir: sort.direction,
    limit: STUDENTS_PAGE_SIZE,
    ...(f.group.startsWith('no-kind:') ? { no_group: f.group.slice('no-kind:'.length) as GroupKind } : f.group !== 'all' ? { group: f.group } : {}),
    ...(f.q.trim() ? { q: f.q.trim() } : {}),
    low_attendance: f.attendanceLow,
    low_average: f.averageLow,
    muted: f.muted,
    unmatched: f.unmatched,
    flagged: f.atRisk,
  }
}

export interface StudentsList {
  isPending: boolean
  isError: boolean
  error: unknown
  refetch: () => void
  /** The page's rows. */
  rows: StudentRow[]
  /** Matching the filters, all pages. */
  total: number
  /** The class's figures, whatever the filters (the sidebar's and chips' counts). */
  counts: StudentList['counts'] | undefined
  page: number
  /** Shows page `p` (1-based): the next one by the server's cursor, an earlier one by the cursors kept; anything else is ignored. */
  goTo: (p: number) => void
  /** The class has an official list (Non rapprochés only means something then). */
  hasOfficialList: boolean
  riskEnabled: boolean
  /** The class holds more students than the server lists (the first 2 000 by name). */
  capped: boolean
}

/**
 * One page of the list. The server's cursor is opaque and forward only, so the
 * hook remembers the cursor of each page reached: going back reuses them, and
 * a change of filter or sort starts again from page 1.
 */
export function useStudentsList(classId: string, request: StudentsRequest): StudentsList {
  const base = useMemo(() => listParams(request), [request])
  const shape = JSON.stringify(base)
  const [state, setState] = useState<{ shape: string; cursors: string[]; page: number }>({ shape, cursors: [''], page: 1 })
  // A new filter or sort starts at page 1, and forgets the cursors of the old one (going back to it later starts at page 1 too).
  let current = state
  if (state.shape !== shape) {
    current = { shape, cursors: [''], page: 1 }
    setState(current)
  }
  const { cursors, page } = current
  const query = useQuery({ ...studentsQuery(classId, { ...base, cursor: cursors[page - 1] || undefined }), placeholderData: keepPreviousData })
  const data = query.data
  // The page emptied under us (its students left): back one page, never "no students" while others match.
  if (data && !query.isPlaceholderData && data.students.length === 0 && data.total > 0 && page > 1) setState({ shape, cursors, page: page - 1 })
  const next = data?.next
  // The profile's previous / next arrows follow this order (the page on show, with the request that made it).
  const shown = query.isPlaceholderData ? undefined : data
  useEffect(() => {
    if (!shown || shown.students.length === 0) return
    rememberStudentsOrder(classId, { params: base, cursors, page, ids: shown.students.map((s) => s.id), from: shown.from, total: shown.total, next: shown.next })
  }, [classId, base, cursors, page, shown])
  const goTo = (p: number) => {
    if (p === page + 1 && next && !query.isPlaceholderData) setState({ shape, cursors: [...cursors.slice(0, page), next], page: p })
    else if (p >= 1 && p <= page) setState({ shape, cursors, page: p })
  }
  return {
    isPending: query.isPending,
    isError: query.isError,
    error: query.error,
    refetch: () => void query.refetch(),
    rows: data?.students ?? [],
    total: data?.total ?? 0,
    counts: data?.counts,
    // The page of the rows on show: while the next one loads the old rows stay, and so does their range.
    page: data && data.from > 0 ? Math.floor((data.from - 1) / STUDENTS_PAGE_SIZE) + 1 : page,
    goTo,
    hasOfficialList: data?.has_roster ?? false,
    riskEnabled: data?.risk_enabled ?? false,
    capped: data?.capped ?? false,
  }
}

/** After a bulk write: what the list, the sidebar, the tabs and the discussion read. */
function refresh(qc: QueryClient, classId: string, also: 'points' | 'chat' | 'remove' | 'group') {
  // Fire and forget: a bulk action settles on its own response, the heavy list is read again in the background.
  const keys: (readonly unknown[])[] = [memberKeys.members(classId), memberKeys.groups(classId), overviewKey(classId)]
  if (also === 'points') keys.push(participationKeys.all(classId), engagementKeys.points(classId))
  if (also === 'chat') keys.push(classChatKey(classId), dmListKey(classId))
  if (also === 'remove') keys.push(progressKey(classId), classChatKey(classId))
  for (const queryKey of keys) void qc.invalidateQueries({ queryKey })
}

/** Into a group (one audited request), or out of a kind's group (the move route). Resolves to how many changed. */
export async function moveStudents(qc: QueryClient, classId: string, ids: string[], to: { group: ClassGroup } | { leave: GroupKind }): Promise<number> {
  if ('group' in to) {
    const { moved } = await bulkGroup(classId, ids, to.group.id)
    refresh(qc, classId, 'group')
    return moved
  }
  await moveMembers(qc, classId, ids, to)
  // The members and groups were read again by moveMembers; the overview's counts remain.
  void qc.invalidateQueries({ queryKey: overviewKey(classId) })
  return ids.length
}

/** `clientId` is made per user action (a double click or a retry stores nothing twice). */
export async function awardPoints(qc: QueryClient, classId: string, ids: string[], value: 1 | -1, note: string, clientId: string): Promise<number> {
  const r = await sendBulkPoints(classId, ids, value, clientId, note.trim() ? { note: note.trim() } : {})
  refresh(qc, classId, 'points')
  return r.awarded + r.already
}

export async function muteStudents(qc: QueryClient, classId: string, ids: string[], muted: boolean): Promise<number> {
  const r = await sendBulkMute(classId, ids, muted)
  refresh(qc, classId, 'chat')
  return r.changed
}

export async function removeStudents(qc: QueryClient, classId: string, ids: string[]): Promise<number> {
  const r = await sendBulkRemove(classId, ids)
  refresh(qc, classId, 'remove')
  return r.removed
}

export async function messageStudents(qc: QueryClient, classId: string, ids: string[], body: string, clientId: string): Promise<BulkMessageResult> {
  const r = await sendBulkMessage(classId, ids, body, clientId)
  refresh(qc, classId, 'chat')
  return r
}
