// A class's groups (cours/TD/TP) and members, for the Students tab (backend:
// internal/classes/members.go).
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { events } from '../realtime/registry'
import { progressKey } from './materials-api'

export const GROUP_KINDS = ['cours', 'td', 'tp'] as const
export type GroupKind = (typeof GROUP_KINDS)[number]

export interface ClassGroup {
  id: string
  kind: GroupKind
  name: string
  members: number
}

export interface Member {
  id: string
  account_id: string
  display_name: string
  email: string
  status: 'active' | 'pending' | 'removed'
  joined_at: string
  groups: { id: string; kind: GroupKind; name: string }[]
  /** Muted in the class channel since then (M8-T04a), or null; kept through a removal. */
  chat_muted_at?: string | null
  chat_muted_until?: string | null
}

/** The list's filter: every member, those in no group, or one group's id. */
export type MemberFilter = 'all' | 'unassigned' | string

const base = (classId: string) => `/app/classes/${encodeURIComponent(classId)}`

// Under the class: switching org drops them with the rest of 'classes'.
export const memberKeys = {
  groups: (classId: string) => ['classes', 'groups', classId] as const,
  members: (classId: string) => ['classes', 'members', classId] as const,
  list: (classId: string, filter: MemberFilter) => ['classes', 'members', classId, filter] as const,
  pending: (classId: string) => ['classes', 'members', classId, 'pending'] as const,
}

export const groupsQuery = (classId: string) =>
  queryOptions({
    queryKey: memberKeys.groups(classId),
    queryFn: async ({ signal }) =>
      (
        await api.get<{ groups: ClassGroup[] }>(`${base(classId)}/groups`, {
          signal,
        })
      ).groups,
  })

export const membersQuery = (classId: string, filter: MemberFilter) =>
  infiniteQueryOptions({
    queryKey: memberKeys.list(classId, filter),
    queryFn: ({ pageParam, signal }) => {
      const q = new URLSearchParams()
      if (filter !== 'all') q.set('group', filter)
      if (pageParam) q.set('cursor', pageParam)
      const qs = q.toString()
      return api.get<{ members: Member[]; next: string }>(`${base(classId)}/members${qs ? `?${qs}` : ''}`, { signal })
    },
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

/** The join requests awaiting a decision (M1-T05), oldest first; the queue shows the first page. */
export const pendingQuery = (classId: string) =>
  queryOptions({
    queryKey: memberKeys.pending(classId),
    queryFn: async ({ signal }) => await api.get<{ members: Member[]; next: string }>(`${base(classId)}/members?status=pending`, { signal }),
  })

// Live: a student asked to join one of the professor's classes (join.requested
// on the professor's user: topic, data {class}).
// A burst of requests is one read (the students list is a heavy one).
export const JOIN_COALESCE_MS = 300
const joinTimers = new Map<string, ReturnType<typeof setTimeout>>()
const off = events.on('join.requested', (event, queryClient) => {
  const classId = (event.data as { class?: string } | undefined)?.class
  if (!classId || joinTimers.has(classId)) return
  joinTimers.set(
    classId,
    setTimeout(() => {
      joinTimers.delete(classId)
      void queryClient.invalidateQueries({ queryKey: memberKeys.members(classId) })
    }, JOIN_COALESCE_MS),
  )
})
import.meta.hot?.dispose(off)

/** After any change: group counts and every filtered list. */
const refresh = (qc: QueryClient, classId: string) =>
  Promise.all([qc.invalidateQueries({ queryKey: memberKeys.groups(classId) }), qc.invalidateQueries({ queryKey: memberKeys.members(classId) })])

export async function createGroup(qc: QueryClient, classId: string, kind: GroupKind, name: string) {
  const { group } = await api.post<{ group: ClassGroup }>(`${base(classId)}/groups`, { kind, name })
  await refresh(qc, classId)
  return group
}

export async function renameGroup(qc: QueryClient, classId: string, groupId: string, name: string) {
  await api.put(`${base(classId)}/groups/${encodeURIComponent(groupId)}`, {
    name,
  })
  await refresh(qc, classId)
}

export async function deleteGroup(qc: QueryClient, classId: string, groupId: string) {
  await api.delete(`${base(classId)}/groups/${encodeURIComponent(groupId)}`)
  await refresh(qc, classId)
}

/** One request for the whole selection: into group (leaving its kind's other group), or out of kind's group. */
export async function moveMembers(qc: QueryClient, classId: string, memberIds: string[], to: { group: ClassGroup } | { leave: GroupKind }) {
  const body = 'group' in to ? { member_ids: memberIds, group_id: to.group.id } : { member_ids: memberIds, kind: to.leave }
  await api.post(`${base(classId)}/members/move`, body)
  await refresh(qc, classId)
}

export async function removeMember(qc: QueryClient, classId: string, memberId: string) {
  await api.post(`${base(classId)}/members/${encodeURIComponent(memberId)}/remove`)
  void qc.invalidateQueries({ queryKey: progressKey(classId) }) // the done counts count active students only
  await refresh(qc, classId)
}

/** Approves or rejects pending join requests at once; resolves to how many were still pending. */
export async function decideJoins(qc: QueryClient, classId: string, memberIds: string[], decision: 'approve' | 'reject') {
  const { decided } = await api.post<{ decided: number }>(`${base(classId)}/members/${decision}`, { member_ids: memberIds })
  await refresh(qc, classId)
  return decided
}

// The students list (UX4-T01s, backend: internal/students). Types and request
// helpers only; the screen is UX4-T02.
export interface StudentRow {
  id: string
  display_name: string
  email: string
  status: 'active'
  joined_at: string
  groups: { id: string; kind: GroupKind; name: string }[]
  muted: boolean
  muted_at: string | null
  muted_until: string | null
  /** Matched with the official list; null when the class has none. */
  matched: boolean | null
  attendance: { rate: number | null; attended: number; counted: number }
  /** The provisional average on 20 (the gradebook's rounded final), null without a grade. */
  average: number | null
  participation: { plus: number; minus: number; net: number }
  /** At-risk rule kinds flagging the student now. */
  flags: string[]
  account_active: boolean
}

export interface StudentList {
  students: StudentRow[]
  next: string
  total: number
  /** 1-based position of the page's first student, 0 when empty. */
  from: number
  counts: {
    all: number
    pending: number
    no_group: { cours: number; td: number; tp: number }
    low_attendance: number
    low_average: number
    muted: number
    unmatched: number
    flagged: number
  }
  groups: ClassGroup[]
  has_roster: boolean
  risk_enabled: boolean
  capped: boolean
  low_attendance_threshold: number
  low_average_threshold: number
  server_time: string
}

export type StudentSort = 'name' | 'attendance' | 'average' | 'participation' | 'joined'

export interface StudentListParams {
  sort?: StudentSort
  dir?: 'asc' | 'desc'
  limit?: number
  cursor?: string
  group?: string
  no_group?: GroupKind
  low_attendance?: boolean
  low_average?: boolean
  muted?: boolean
  unmatched?: boolean
  flagged?: boolean
  q?: string
}

// Under the members' key, so every change that refreshes the members (a join decision, a move, a removal, a confirmed roster match) refreshes the list too.
export const studentsKey = (classId: string, params: StudentListParams = {}) => [...memberKeys.members(classId), 'students', params] as const

/** The read's URL (the server's keyset cursor and filters as query parameters). */
export function studentsPath(classId: string, params: StudentListParams = {}): string {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === false || v === '') continue
    q.set(k, v === true ? '1' : String(v))
  }
  const qs = q.toString()
  return `${base(classId)}/students${qs ? `?${qs}` : ''}`
}

export const studentsQuery = (classId: string, params: StudentListParams = {}) =>
  queryOptions({
    queryKey: studentsKey(classId, params),
    queryFn: ({ signal }) => api.get<StudentList>(studentsPath(classId, params), { signal }),
  })

/** At most 200 ids per request (100 for a message); each action is all or nothing. */
export const BULK_MAX = 200
export const BULK_MESSAGE_MAX = 100

export interface BulkMessageResult {
  sent: number
  already: number
  skipped: { member_id: string; reason: 'not_active' | 'account_disabled' | 'unavailable' }[]
}

const bulk = <T>(classId: string, action: string, body: object) => api.post<T>(`${base(classId)}/students/bulk/${action}`, body)

export const bulkGroup = (classId: string, memberIds: string[], groupId: string) =>
  bulk<{ moved: number }>(classId, 'group', { member_ids: memberIds, group_id: groupId })
/** clientId is the idempotency key: a retry or double click stores no mark twice (`already`). */
export const bulkPoints = (classId: string, memberIds: string[], value: 1 | -1, clientId: string, extra: { tag?: string; note?: string } = {}) =>
  bulk<{ awarded: number; already: number }>(classId, 'points', { member_ids: memberIds, value, client_id: clientId, ...extra })
export const bulkMute = (classId: string, memberIds: string[], muted: boolean, until?: string) =>
  bulk<{ changed: number; unchanged: number }>(classId, 'mute', { member_ids: memberIds, muted, ...(until ? { until } : {}) })
export const bulkRemove = (classId: string, memberIds: string[]) =>
  bulk<{ removed: number; unchanged: number }>(classId, 'remove', { member_ids: memberIds })
/** clientId is the idempotency key: resending the same request stores nothing twice. */
export const bulkMessage = (classId: string, memberIds: string[], body: string, clientId: string) =>
  bulk<BulkMessageResult>(classId, 'message', { member_ids: memberIds, body, client_id: clientId })
