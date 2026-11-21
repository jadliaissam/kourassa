// The Students list's data (UX4-T02), in one place so that wiring the new
// roster read (UX4-T01s) is a change to this file only.
//
// THE CONTRACT THE SCREEN CODES AGAINST. `StudentRow`, `StudentCounts`,
// `StudentsRequest` and `StudentsList` are what the UI consumes. UX4-T01s is
// expected to serve, from one bounded aggregate read under the class:
//   - per student: `attendance_pct` (0-100 or null when nothing counts),
//     `average` (provisional, out of 20, or null), `participation` (the
//     participation total, may be negative), `muted`, `matched` (against the
//     official list; null when the class has none), `institutional_id`;
//   - filter counts for the whole class: all, no TP group, muted, attendance
//     under 70 %, average under 10, unmatched, flagged;
//   - server filtering (group, no-kind group, the four flags, the search `q` on
//     name, e-mail and institutional id), sorting (name, attendance, average,
//     participation) and keyset pagination with a `total`;
//   - bulk writes, each owner-only, audited and one request for the selection:
//     add to a group, participation marks +1 or -1, mute or unmute, remove,
//     message (a DM to each).
// Until it lands, `useStudentsList` builds the same shape from the reads that
// exist (members, class points, matches, roster, risk), filtering, sorting and
// paging in memory, with `attendance_pct` and `average` null; and the bulk
// helpers below call the existing per-student endpoints one by one.
// RE-VERIFY WHEN UX4-T01s MERGES: every `ADAPTER` comment in this file.
import { useInfiniteQuery, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useEffect, useMemo } from 'react'
import { openDm, sendChatMessage, setChatMute } from '../app/chat-api'
import type { SocketClient } from '../realtime/socket'
import { memberKeys, membersQuery, moveMembers, removeMember, type ClassGroup, type GroupKind, type Member } from './class-members-api'
import { classPointsQuery } from './engagement-api'
import { addMark } from './participation-api'
import { matchesQuery, reviewsQuery, rosterQuery } from './roster-api'

/** The drag payload: the JSON list of the member ids being moved. */
export const DRAG_TYPE = 'application/x-kourassa-students'
/** The rows per page ("1–10 sur 36", as the artboard draws it). */
export const STUDENTS_PAGE_SIZE = 10
/** A student is "low" in attendance under this percentage, and in average under this grade (the artboard's chips). */
export const ATTENDANCE_LOW = 70
export const AVERAGE_LOW = 10

export interface StudentRow {
  id: string
  display_name: string
  email: string
  /** The Apogée number, or null (the list then shows the e-mail). ADAPTER: always null (the members read has none). */
  institutional_id: string | null
  groups: Member['groups']
  muted: boolean
  /** Matched against the official list; null when the class has no official list. */
  matched: boolean | null
  /** 0-100, null when nothing counts. ADAPTER: always null. */
  attendance_pct: number | null
  /** The provisional average out of 20, null when none. ADAPTER: always null. */
  average: number | null
  /** The participation total (marks and points), null while unknown or when the class has none on. ADAPTER: the class points total while points are on. */
  participation: number | null
}

export type GroupFilter = 'all' | `no-kind:${GroupKind}` | (string & {})
export type StudentsSortKey = 'name' | 'attendance' | 'average' | 'points'
export interface StudentsSort {
  key: StudentsSortKey
  direction: 'asc' | 'desc'
}

export interface StudentsFilters {
  group: GroupFilter
  q: string
  attendanceLow: boolean
  averageLow: boolean
  muted: boolean
  unmatched: boolean
  /** "À suivre": the students with a flag (the risk read; its ids are given to the list). */
  atRisk: boolean
}

export const NO_FILTERS: StudentsFilters = { group: 'all', q: '', attendanceLow: false, averageLow: false, muted: false, unmatched: false, atRisk: false }

export interface StudentCounts {
  all: number
  /** Students with no group of a kind, for each kind. */
  noKind: Record<GroupKind, number>
  muted: number
  attendanceLow: number
  averageLow: number
  unmatched: number
  atRisk: number
}

export interface StudentsRequest {
  filters: StudentsFilters
  sort: StudentsSort
  /** 1-based; the hook keeps the keyset cursors behind it. */
  page: number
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
  /** The class's, whatever the filters. */
  counts: StudentCounts
  /** The page shown (clamped to the pages there are). */
  page: number
  /** Whether the official list has entries (Non rapprochés only means something then). */
  hasOfficialList: boolean
  /** Suggested matches and ID reviews waiting (the "Correspondances" tab). */
  matchesToCheck: number
}

const normalize = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/** Whether `row` is in the group filter (a group's id, or the students with no group of a kind). */
export function inGroup(row: StudentRow, group: GroupFilter): boolean {
  if (group === 'all') return true
  if (group.startsWith('no-kind:')) return !row.groups.some((g) => g.kind === group.slice('no-kind:'.length))
  return row.groups.some((g) => g.id === group)
}

/** The flags that narrow the list (a student must pass every one that is on). */
export function matchesFilters(row: StudentRow, f: StudentsFilters, atRiskIds: ReadonlySet<string>): boolean {
  if (!inGroup(row, f.group)) return false
  if (f.attendanceLow && !(row.attendance_pct !== null && row.attendance_pct < ATTENDANCE_LOW)) return false
  if (f.averageLow && !(row.average !== null && row.average < AVERAGE_LOW)) return false
  if (f.muted && !row.muted) return false
  if (f.unmatched && row.matched !== false) return false
  if (f.atRisk && !atRiskIds.has(row.id)) return false
  const q = normalize(f.q.trim())
  if (q && ![row.display_name, row.email, row.institutional_id ?? ''].some((s) => normalize(s).includes(q))) return false
  return true
}

const collator = new Intl.Collator('fr', { sensitivity: 'base', numeric: true })

/** Orders rows; a missing figure goes last whichever the direction, ties fall back on the name. */
export function sortStudents(rows: StudentRow[], sort: StudentsSort): StudentRow[] {
  const dir = sort.direction === 'asc' ? 1 : -1
  const figure = (r: StudentRow) => (sort.key === 'attendance' ? r.attendance_pct : sort.key === 'average' ? r.average : r.participation)
  return [...rows].sort((a, b) => {
    if (sort.key !== 'name') {
      const x = figure(a)
      const y = figure(b)
      if (x === null && y !== null) return 1
      if (x !== null && y === null) return -1
      if (x !== null && y !== null && x !== y) return (x - y) * dir
    }
    const byName = collator.compare(a.display_name, b.display_name)
    return sort.key === 'name' ? byName * dir : byName
  })
}

export function countStudents(rows: StudentRow[], atRiskIds: ReadonlySet<string>): StudentCounts {
  const noKind = (k: GroupKind) => rows.filter((r) => !r.groups.some((g) => g.kind === k)).length
  return {
    all: rows.length,
    noKind: { cours: noKind('cours'), td: noKind('td'), tp: noKind('tp') },
    muted: rows.filter((r) => r.muted).length,
    attendanceLow: rows.filter((r) => r.attendance_pct !== null && r.attendance_pct < ATTENDANCE_LOW).length,
    averageLow: rows.filter((r) => r.average !== null && r.average < AVERAGE_LOW).length,
    unmatched: rows.filter((r) => r.matched === false).length,
    atRisk: rows.filter((r) => atRiskIds.has(r.id)).length,
  }
}

/** The most pages of members the adapter reads (a safety bound: 50 per page on the server). */
const MAX_MEMBER_PAGES = 40

/**
 * ADAPTER (replaced by the roster read of UX4-T01s): every active member from
 * the existing members read (all its pages), joined with the class points
 * (while on), the roster match state, and filtered, sorted and cut in memory.
 */
export function useStudentsList(
  classId: string,
  request: StudentsRequest,
  options: { pointsOn: boolean; atRiskIds: ReadonlySet<string> },
): StudentsList {
  const members = useInfiniteQuery(membersQuery(classId, 'all'))
  const { hasNextPage, isFetchingNextPage, fetchNextPage, isError: membersFailed } = members
  const pagesRead = members.data?.pages.length ?? 0
  // The whole list is wanted: the next pages are fetched as they come.
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage && !membersFailed && pagesRead < MAX_MEMBER_PAGES) void fetchNextPage()
  }, [hasNextPage, isFetchingNextPage, membersFailed, pagesRead, fetchNextPage])
  const points = useQuery(classPointsQuery(classId, options.pointsOn))
  const roster = useInfiniteQuery({ ...rosterQuery(classId), enabled: true })
  const matches = useQuery(matchesQuery(classId))
  const reviews = useQuery(reviewsQuery(classId))

  const hasOfficialList = (roster.data?.pages[0]?.total ?? 0) > 0
  const unmatchedIds = useMemo(() => new Set((matches.data?.unmatched ?? []).map((m) => m.id)), [matches.data])
  const totals = useMemo(() => new Map((points.data ?? []).map((p) => [p.member_id, p.total])), [points.data])
  const all = useMemo<StudentRow[]>(
    () =>
      (members.data?.pages.flatMap((p) => p.members) ?? [])
        .filter((m) => m.status === 'active')
        .map((m) => ({
          id: m.id,
          display_name: m.display_name,
          email: m.email,
          institutional_id: null,
          groups: m.groups,
          muted: Boolean(m.chat_muted_at),
          matched: hasOfficialList && matches.data ? !unmatchedIds.has(m.id) : null,
          attendance_pct: null,
          average: null,
          participation: options.pointsOn && points.data ? (totals.get(m.id) ?? 0) : null,
        })),
    [members.data, hasOfficialList, matches.data, unmatchedIds, options.pointsOn, points.data, totals],
  )

  const { atRiskIds } = options
  const counts = useMemo(() => countStudents(all, atRiskIds), [all, atRiskIds])
  const filtered = useMemo(
    () => sortStudents(all.filter((r) => matchesFilters(r, request.filters, atRiskIds)), request.sort),
    [all, request.filters, request.sort, atRiskIds],
  )
  const pages = Math.max(1, Math.ceil(filtered.length / STUDENTS_PAGE_SIZE))
  const page = Math.min(Math.max(1, request.page), pages)
  const rows = filtered.slice((page - 1) * STUDENTS_PAGE_SIZE, page * STUDENTS_PAGE_SIZE)

  // Pending while the first page is not here, or while the rest is still being read and the answer would shift.
  const pending = members.isPending || (hasNextPage === true && !membersFailed)
  return {
    isPending: pending,
    isError: members.isError,
    error: members.error,
    refetch: () => void members.refetch(),
    rows,
    total: filtered.length,
    counts,
    page,
    hasOfficialList,
    matchesToCheck: (matches.data?.matches.length ?? 0) + (reviews.data?.length ?? 0),
  }
}

/** What a bulk write did: how many students it reached, and which it did not. */
export interface BulkResult {
  done: number
  failed: string[]
}

/** ADAPTER: runs `one` for each id, a few at a time; a refusal is counted, not thrown. */
async function eachStudent(ids: string[], one: (id: string) => Promise<unknown>): Promise<BulkResult> {
  const failed: string[] = []
  const queue = [...ids]
  const worker = async () => {
    for (let id = queue.shift(); id !== undefined; id = queue.shift()) {
      try {
        await one(id)
      } catch {
        failed.push(id)
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(4, ids.length) }, worker))
  return { done: ids.length - failed.length, failed }
}

/** Into a group (leaving the kind's other group), or out of a kind's group: one request already. */
export async function bulkMove(qc: QueryClient, classId: string, ids: string[], to: { group: ClassGroup } | { leave: GroupKind }): Promise<BulkResult> {
  await moveMembers(qc, classId, ids, to)
  return { done: ids.length, failed: [] }
}

/** ADAPTER: one participation mark (+1 or -1, with an optional note) per student. */
export const bulkPoints = (qc: QueryClient, classId: string, ids: string[], value: 1 | -1, note: string): Promise<BulkResult> =>
  eachStudent(ids, (id) => addMark(qc, classId, { member_id: id, value, ...(note.trim() ? { note: note.trim() } : {}) }))

/** ADAPTER: mutes or unmutes each in the class's discussion. */
export const bulkMute = (qc: QueryClient, classId: string, ids: string[], muted: boolean): Promise<BulkResult> =>
  eachStudent(ids, (id) => setChatMute(qc, classId, id, muted))

/** ADAPTER: removes each from the class (their history is kept). */
export const bulkRemove = (qc: QueryClient, classId: string, ids: string[]): Promise<BulkResult> => eachStudent(ids, (id) => removeMember(qc, classId, id))

/** ADAPTER: opens each student's DM and sends the same message. */
export const bulkMessage = (socket: SocketClient, qc: QueryClient, classId: string, ids: string[], body: string): Promise<BulkResult> =>
  eachStudent(ids, async (id) => {
    const channel = await openDm(qc, classId, id)
    const refusal = await sendChatMessage(socket, qc, channel.id, crypto.randomUUID(), body)
    if (refusal) throw refusal
  })

/** After a bulk write: the lists read again (the single writes already do for their own part). */
export function useRefreshStudents(classId: string) {
  const qc = useQueryClient()
  return () => qc.invalidateQueries({ queryKey: memberKeys.members(classId) })
}
